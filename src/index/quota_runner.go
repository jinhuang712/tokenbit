package index

import (
	"context"
	"database/sql"
	"time"

	"github.com/jinhuang712/tokenbit/src/quota"
)

const (
	quotaMaxConcurrent = 4
	quotaJobTimeout    = 20 * time.Second
)

type quotaJob struct {
	slot   *quotaSlot
	work   context.Context
	cancel context.CancelFunc
	goPath string // Set by Go credential preflight, consumed before fetching usage.
	result quota.Result
}

type quotaFetch func(quota.Source, context.Context, string, string, string) quota.Result

type quotaOptions struct {
	roots   []Root
	actions <-chan QuotaAction
	ready   <-chan struct{}
	notify  func()
	fetch   quotaFetch
	adapter extQuotaFetch // askAdapter without one
}

type quotaRunner struct {
	store   *Store
	roots   []Root
	actions <-chan QuotaAction
	ready   <-chan struct{}
	notify  func()
	fetch   quotaFetch
	adapter extQuotaFetch
	slots   quotaSlots
	done    chan *quotaJob
	running int
	refresh refreshWait
}

// refreshWait tells whoever asked for a refresh once every check has answered.
type refreshWait struct {
	pending map[*quotaSlot]struct{}
	waiters []chan struct{}
}

func (w *refreshWait) add(slots []*quotaSlot, complete chan struct{}) {
	if complete == nil {
		return
	}
	w.waiters = append(w.waiters, complete)
	if w.pending == nil {
		w.pending = make(map[*quotaSlot]struct{})
	}
	for _, slot := range slots {
		w.pending[slot] = struct{}{}
	}
}

func (w *refreshWait) answered(slot *quotaSlot) { delete(w.pending, slot) }

func (w *refreshWait) settle() {
	if len(w.pending) != 0 {
		return
	}
	for _, complete := range w.waiters {
		close(complete)
	}
	w.waiters = nil
}

// ObserveQuota runs enabled read-only quota providers until ctx is canceled. It
// takes the presses of SwitchQuota, and actions for one source each.
func (s *Store) ObserveQuota(ctx context.Context, roots []Root, actions <-chan QuotaAction, ready <-chan struct{}, notify func()) error {
	return s.observeQuota(ctx, quotaOptions{
		roots:   roots,
		actions: actions,
		ready:   ready,
		notify:  notify,
		fetch:   quota.Source.Read,
	})
}

func (s *Store) observeQuota(ctx context.Context, opts quotaOptions) error {
	notify := opts.notify
	if notify == nil {
		notify = func() {}
	}
	r := &quotaRunner{
		store:   s,
		roots:   opts.roots,
		actions: opts.actions,
		ready:   opts.ready,
		notify:  notify,
		fetch:   opts.fetch,
		adapter: opts.adapter,
	}
	if r.adapter == nil {
		r.adapter = s.askAdapter
	}
	return r.start(ctx)
}

func (r *quotaRunner) start(ctx context.Context) error {
	if r.store == nil || r.store.lock == nil {
		return sql.ErrTxDone
	}
	bindings, err := r.store.bindings(ctx)
	if err != nil {
		return err
	}
	r.slots = make(quotaSlots, len(bindings))
	r.done = make(chan *quotaJob, quotaMaxConcurrent)
	for _, b := range bindings {
		r.slots[b.ID()] = &quotaSlot{quotaBinding: b}
	}
	defer r.drainJobs()
	defer func() { _ = r.takePresses(ctx) }() // the last ones before the app ends
	if err := r.recheckGrants(ctx); err != nil {
		return err
	}
	return r.loop(ctx)
}

func (r *quotaRunner) drainJobs() {
	r.slots.cancelAll()
	for r.running > 0 {
		job := <-r.done
		r.running--
		r.finishDrained(job)
	}
}

// finishDrained persists a revocation or login-change suspension that arrived
// just as the app shut down, skipping jobs already superseded by a later press.
func (r *quotaRunner) finishDrained(job *quotaJob) {
	slot := job.slot
	if slot == nil || slot.job != job || slot.Adapter == "" || !slot.Enabled {
		return
	}
	slot.job = nil
	work, cancel := context.WithTimeout(context.Background(), pressGrace)
	defer cancel()
	if code := r.store.ended(slot.quotaBinding, job.result.Code); code != "" {
		_ = r.revoke(work, slot, code)
		return
	}
	if res, _ := slot.sameSubject(job.result); res.Code == codeChanged {
		_ = r.suspend(work, slot)
	}
}

func (r *quotaRunner) loop(ctx context.Context) error {
	timer := time.NewTimer(time.Hour)
	timer.Stop()
	defer timer.Stop()
	for {
		if err := r.takePresses(ctx); err != nil {
			return err
		}
		r.refresh.settle()
		if err := ctx.Err(); err != nil {
			return err
		}
		wake, err := r.dispatchDue(ctx, time.Now().UTC())
		if err != nil {
			return err
		}
		if err := r.waitNext(ctx, resetAlarm(timer, wake)); err != nil {
			return err
		}
	}
}

func resetAlarm(timer *time.Timer, wake time.Time) <-chan time.Time {
	timer.Stop()
	if wake.IsZero() {
		return nil
	}
	timer.Reset(max(time.Until(wake), 0))
	return timer.C
}

func (r *quotaRunner) waitNext(ctx context.Context, alarm <-chan time.Time) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-r.ready:
		r.ready = nil
		return nil
	case <-alarm:
		return nil
	case <-r.store.presses.news:
		return nil
	case <-r.store.adapterNews:
		return r.recheckGrants(ctx)
	case action, ok := <-r.actions:
		if !ok {
			r.actions = nil
			return nil
		}
		return r.handleAction(ctx, action)
	case job := <-r.done:
		return r.handleJobDone(ctx, job)
	}
}

func (r *quotaRunner) dispatchDue(ctx context.Context, now time.Time) (time.Time, error) {
	var wake time.Time
	for _, slot := range r.slots {
		next, err := r.considerSlot(ctx, slot, now)
		if err != nil {
			return time.Time{}, err
		}
		if !next.IsZero() && (wake.IsZero() || next.Before(wake)) {
			wake = next
		}
	}
	return wake, nil
}

func (r *quotaRunner) considerSlot(ctx context.Context, slot *quotaSlot, now time.Time) (time.Time, error) {
	if !slot.Enabled || slot.job != nil || (slot.Asks("codex") && r.ready != nil && !slot.manual) {
		return time.Time{}, nil
	}
	if !slot.Due(now, slot.manual) {
		return slot.nextWake(now), nil
	}
	if r.running == cap(r.done) {
		return time.Time{}, nil
	}
	if slot.Asks("codex") && !slot.manual {
		until, deferred, err := r.deferLocalCodex(ctx, slot, now)
		if err != nil || deferred {
			return until, err
		}
	}
	r.startSlotJob(ctx, slot)
	return time.Time{}, nil
}

func (r *quotaRunner) deferLocalCodex(ctx context.Context, slot *quotaSlot, now time.Time) (time.Time, bool, error) {
	observed, until, err := r.store.localCodex(ctx, slot.State, now)
	if err != nil || until.IsZero() {
		return time.Time{}, false, err
	}
	slot.LocalAsOf = observed
	slot.Next = until
	if slot.Code == "pending" {
		slot.Code = "local"
	}
	if err := r.store.saveQuota(ctx, slot.quotaBinding, nil); err != nil {
		return time.Time{}, false, err
	}
	r.notify()
	return until, true, nil
}

type quotaWorker struct {
	store   *Store
	roots   []Root
	fetch   quotaFetch
	adapter extQuotaFetch
}

func (r *quotaRunner) worker() quotaWorker {
	return quotaWorker{store: r.store, roots: r.roots, fetch: r.fetch, adapter: r.adapter}
}

func (w quotaWorker) read(work context.Context, src quota.Source, path, pin string) quota.Result {
	if work.Err() != nil {
		return quota.Result{Code: "network_error"}
	}
	res := w.fetch(src, work, w.store.dir, path, pin)
	if w.store.quotaPath(src, w.roots) != path {
		return quota.Result{Code: "profile_inactive"}
	}
	return res
}

func (w quotaWorker) runInitialPhase(work context.Context, b quotaBinding) (quota.Result, string) {
	src := b.Source
	if src.Adapter != "" {
		return w.adapter(work, src, b.Grant), ""
	}
	path := w.store.quotaPath(src, w.roots)
	switch {
	case path == "":
		return quota.Result{Code: "profile_inactive"}, ""
	case work.Err() != nil:
		return quota.Result{Code: "network_error"}, ""
	case src.Client == "opencode":
		subject, code := quota.GoKeyFingerprint(work, src, path)
		if code == "" {
			return quota.Result{Subject: subject}, path
		}
		return quota.Result{Subject: subject, Code: code}, ""
	default:
		return w.read(work, src, path, b.Pin), ""
	}
}

func (r *quotaRunner) startSlotJob(ctx context.Context, slot *quotaSlot) {
	slot.manual = false
	work, cancel := context.WithTimeout(ctx, quotaJobTimeout)
	job := &quotaJob{slot: slot, work: work, cancel: cancel}
	slot.job = job
	r.running++
	worker, bound := r.worker(), slot.quotaBinding
	go func() {
		job.result, job.goPath = worker.runInitialPhase(work, bound)
		r.done <- job
	}()
}

func (r *quotaRunner) handleAction(ctx context.Context, action QuotaAction) error {
	if action.Refresh {
		// Both may be waiting, and the owner pressed the switch first.
		if err := r.takePresses(ctx); err != nil {
			return err
		}
		r.refresh.add(r.slots.markRefresh(time.Now().UTC()), action.Done)
		return nil
	}
	if action.ReplaceID != "" {
		return r.takePress(ctx, []QuotaAction{action})
	}
	if !action.Source.Valid() {
		return nil
	}
	if action.Enable {
		return r.keep(ctx, r.turnOn(action, r.store.consents())...)
	}
	slot := r.slots[action.Source.ID()]
	if slot == nil || !slot.Enabled {
		return nil
	}
	r.end(slot, codeDisabled)
	return r.keep(ctx, slot)
}

func (r *quotaRunner) handleJobDone(ctx context.Context, job *quotaJob) error {
	r.running--
	slot := job.slot
	if slot.job != job {
		job.cancel()
		return nil
	}
	if job.goPath != "" {
		dispatched, err := r.continueGoFetch(ctx, slot, job)
		if err != nil {
			job.cancel()
			slot.job = nil
			return err
		}
		if dispatched {
			return nil
		}
	}
	job.cancel()
	slot.job = nil
	if slot.Adapter != "" {
		return r.finishAdapter(ctx, slot, job.result)
	}
	res := validateQuotaResult(slot, job.result)
	slot.Record(time.Now().UTC(), res)
	slot.follow(res)
	if err := r.store.saveQuota(ctx, slot.quotaBinding, res.Samples); err != nil {
		return err
	}
	r.refresh.answered(slot)
	r.notify()
	return nil
}

func (r *quotaRunner) continueGoFetch(ctx context.Context, slot *quotaSlot, job *quotaJob) (bool, error) {
	path, pin, before := job.goPath, job.result.Subject, slot.quotaBinding
	job.goPath = ""
	code := "network_error"
	if job.work.Err() == nil {
		code = slot.reserveGoKey(r.slots, pin)
	}
	if code != "" {
		job.result = quota.Result{Code: code}
		return false, nil
	}
	if err := r.store.keepGoKey(ctx, before, slot.quotaBinding); err != nil {
		return false, err
	}
	worker := r.worker()
	src := slot.Source
	r.running++
	go func() {
		if worker.store.quotaPath(src, worker.roots) != path {
			job.result = quota.Result{Code: "profile_inactive"}
		} else {
			job.result = worker.read(job.work, src, path, pin)
		}
		r.done <- job
	}()
	return true, nil
}

func validateQuotaResult(slot *quotaSlot, res quota.Result) quota.Result {
	if slot.Asks("opencode") && len(res.Samples) > 0 && (res.Subject == "" || slot.Pin != res.Subject) {
		return quota.Result{Code: "credential_changed"}
	}
	return res
}
