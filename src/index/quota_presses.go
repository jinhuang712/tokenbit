package index

import (
	"context"
	"database/sql"
	"slices"
	"sync"
	"time"
)

// Every press on the switch of a quota waits here until the loop of the quotas
// takes it. None gets lost, and what one press asks for happens as a whole.

// pressGrace is how long a press may still take once the app ends.
const pressGrace = 2 * time.Second

type quotaPresses struct {
	mu      sync.Mutex
	waiting [][]QuotaAction
	news    chan struct{} // there is one to take
}

func (p *quotaPresses) add(press []QuotaAction) {
	p.mu.Lock()
	p.waiting = append(p.waiting, press)
	p.mu.Unlock()
	select {
	case p.news <- struct{}{}:
	default: // the loop has yet to look
	}
}

func (p *quotaPresses) next() []QuotaAction {
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(p.waiting) == 0 {
		return nil
	}
	press := p.waiting[0]
	p.waiting = p.waiting[1:]
	return press
}

// SwitchQuota does what one press on the switch of a subscription asks for, all of
// it at once and after every press before it. Turning a source off turns off
// everything that is asked for its subscription, also what the owner has not been
// shown yet. It never waits.
func (s *Store) SwitchQuota(press ...QuotaAction) {
	if len(press) > 0 {
		s.presses.add(slices.Clone(press))
	}
}

// takePresses takes every press that waits. An app that ends still writes down
// what its owner has just turned off.
func (r *quotaRunner) takePresses(ctx context.Context) error {
	for {
		press := r.store.presses.next()
		if press == nil {
			return nil
		}
		work, cancel := outlasting(ctx, pressGrace)
		err := r.takePress(work, press)
		cancel()
		if err != nil {
			return err
		}
	}
}

// outlasting goes on for a moment after ctx has ended.
func outlasting(ctx context.Context, grace time.Duration) (context.Context, context.CancelFunc) {
	work, cancel := context.WithCancel(context.WithoutCancel(ctx))
	stop := context.AfterFunc(ctx, func() {
		select {
		case <-work.Done():
		case <-time.After(grace):
			cancel()
		}
	})
	return work, func() { stop(); cancel() }
}

func (r *quotaRunner) takePress(ctx context.Context, press []QuotaAction) error {
	now := r.store.consents()
	if len(press) == 1 && press[0].ReplaceID != "" {
		return r.keep(ctx, r.replaceCheck(press[0], now)...)
	}
	changed := r.acknowledge(press)
	for _, action := range press {
		switch {
		case action.ReplaceID != "" || !action.Source.Valid():
		case action.Enable:
			changed = append(changed, r.turnOn(action, now)...)
		default:
			changed = append(changed, r.turnOffAll(action.Source.Subscription)...)
		}
	}
	return r.keep(ctx, changed...)
}

// replaceCheck is a single explicit approval in Settings. If a refresh,
// a login change or a later press invalidated the offer, leave every binding
// alone. In particular, do not renew credentials on any neighbouring check.
func (r *quotaRunner) replaceCheck(action QuotaAction, now consents) []*quotaSlot {
	old, src := r.slots[action.ReplaceID], action.Source
	if !now.canReplace(action, old) {
		return nil
	}
	for _, other := range r.slots {
		if other != old && other.Enabled && src.Conflicts(other.Source) {
			return nil
		}
	}
	r.end(old, codeDisabled)
	enabled := r.turnOn(action, now)
	if src == old.Source {
		return enabled
	}
	return append(enabled, old)
}

// Check the grant before cancelling a job or clearing the old inventory.
// turnOn consumes the same snapshot and its cached adapter digest.
func (c consents) canReplace(action QuotaAction, old *quotaSlot) bool {
	if old == nil || !old.Enabled || !old.OwnerMends() || !action.Enable || !action.Source.Valid() {
		return false
	}
	same := action.Source
	same.Account = old.Account
	if same != old.Source {
		return false
	}
	if same.Adapter == "" {
		return true
	}
	grant, code := c.to(action)
	return code == "" && grant == old.Grant
}

// acknowledge drops why a check has stopped, once the owner has answered to that
// with a press. It is not said again about a login that is gone.
func (r *quotaRunner) acknowledge(press []QuotaAction) []*quotaSlot {
	var changed []*quotaSlot
	for _, slot := range r.slots {
		pressed := slices.ContainsFunc(press, func(a QuotaAction) bool { return a.Source.Subscription == slot.Subscription })
		if pressed && slot.Stopped() {
			slot.Code = codeDisabled
			changed = append(changed, slot)
		}
	}
	return changed
}

// turnOn enables what an action asks for, and gives what has changed. An owner who
// saw another adapter has not agreed to this one.
func (r *quotaRunner) turnOn(action QuotaAction, now consents) []*quotaSlot {
	src := action.Source
	id := src.ID()
	slot := r.slots[id]
	if slot == nil {
		slot = &quotaSlot{Source: src}
		r.slots[id] = slot
	}
	if slot.Enabled || r.slots.hasConflict(src) {
		return nil
	}
	slot.enable(src)
	if src.Adapter != "" {
		var code string
		if slot.Grant, code = now.to(action); code != "" {
			r.end(slot, code)
		}
	}
	return []*quotaSlot{slot}
}

func (r *quotaRunner) turnOffAll(subscription string) []*quotaSlot {
	var changed []*quotaSlot
	for _, slot := range r.slots {
		if slot.Enabled && slot.Subscription == subscription {
			r.end(slot, codeDisabled)
			changed = append(changed, slot)
		}
	}
	return changed
}

// end stops a check, whose answer nobody waits for any more, and says why.
func (r *quotaRunner) end(slot *quotaSlot, code string) {
	slot.disable()
	slot.Code = code
	r.refresh.answered(slot)
}

// keep writes down how these checks are now, all of them or none.
func (r *quotaRunner) keep(ctx context.Context, changed ...*quotaSlot) error {
	if len(changed) == 0 {
		return nil
	}
	err := r.store.withWriteTx(ctx, func(tx *sql.Tx) error {
		for _, slot := range changed {
			if err := writeBinding(ctx, tx, slot.quotaBinding); err != nil {
				return err
			}
		}
		return bumpRevision(ctx, tx)
	})
	if err != nil {
		return err
	}
	r.notify()
	return nil
}
