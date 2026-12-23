package index

import (
	"context"
	"database/sql"
	"time"

	"github.com/jinhuang712/tokenbit/internal/quota"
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
}

type quotaRunner struct {
	store          *Store
	roots          []Root
	actions        <-chan QuotaAction
	ready          <-chan struct{}
	notify         func()
	fetch          quotaFetch
	slots          quotaSlots
	done           chan *quotaJob
	running        int
	refreshPending map[*quotaSlot]struct{}
	refreshDone    []chan struct{}
}

// ObserveQuota runs enabled read-only quota providers until ctx is canceled.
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
	r.refreshPending = make(map[*quotaSlot]struct{})
	for _, b := range bindings {
		r.slots[b.ID()] = &quotaSlot{quotaBinding: b}
	}
	defer r.drainJobs()
	return r.loop(ctx)
}

func (r *quotaRunner) drainJobs() {
	r.slots.cancelAll()
	for r.running > 0 {
		<-r.done
		r.running--
	}
}

func (r *quotaRunner) loop(ctx context.Context) error {
	timer := time.NewTimer(time.Hour)
	timer.Stop()
	defer timer.Stop()
	for {
		r.refreshDone = finishRefreshWaiters(r.refreshPending, r.refreshDone)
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

func finishRefreshWaiters(pending map[*quotaSlot]struct{}, waiters []chan struct{}) []chan struct{} {
	if len(pending) != 0 {
		return waiters
	}
	for _, complete := range waiters {
		close(complete)
	}
	return nil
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
	if !slot.Enabled || slot.job != nil || (slot.Client == "codex" && r.ready != nil && !slot.manual) {
		return time.Time{}, nil
	}
	if !slot.Due(now, slot.manual) {
		return slot.nextWake(now), nil
	}
	if r.running == cap(r.done) {
		return time.Time{}, nil
	}
	if slot.Client == "codex" && !slot.manual {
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
	store *Store
	roots []Root
	fetch quotaFetch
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

func (w quotaWorker) runInitialPhase(work context.Context, src quota.Source, pin string) (quota.Result, string) {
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
		return w.read(work, src, path, pin), ""
	}
}

func (r *quotaRunner) startSlotJob(ctx context.Context, slot *quotaSlot) {
	slot.manual = false
	work, cancel := context.WithTimeout(ctx, quotaJobTimeout)
	job := &quotaJob{slot: slot, work: work, cancel: cancel}
	slot.job = job
	r.running++
	worker := quotaWorker{store: r.store, roots: r.roots, fetch: r.fetch}
	src, pin := slot.Source, slot.Pin
	go func() {
		job.result, job.goPath = worker.runInitialPhase(work, src, pin)
		r.done <- job
	}()
}

func (r *quotaRunner) handleAction(ctx context.Context, action QuotaAction) error {
	if action.Refresh {
		r.handleRefresh(action.Done)
		return nil
	}
	if !action.Source.Valid() {
		return nil
	}
	if action.Enable {
		return r.enableBinding(ctx, action.Source)
	}
	return r.disableBinding(ctx, action.Source)
}

func (r *quotaRunner) handleRefresh(complete chan struct{}) {
	if complete != nil {
		r.refreshDone = append(r.refreshDone, complete)
	}
	for _, slot := range r.slots.markRefresh(time.Now().UTC()) {
		if complete != nil {
			r.refreshPending[slot] = struct{}{}
		}
	}
}

func (r *quotaRunner) enableBinding(ctx context.Context, src quota.Source) error {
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
	if err := r.store.saveQuota(ctx, slot.quotaBinding, nil); err != nil {
		return err
	}
	r.notify()
	return nil
}

func (r *quotaRunner) disableBinding(ctx context.Context, src quota.Source) error {
	slot := r.slots[src.ID()]
	if slot == nil || !slot.Enabled {
		return nil
	}
	slot.disable()
	delete(r.refreshPending, slot)
	if err := r.store.saveQuota(ctx, slot.quotaBinding, nil); err != nil {
		return err
	}
	r.notify()
	return nil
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
	res := validateQuotaResult(slot, job.result)
	slot.Record(time.Now().UTC(), res)
	if err := r.store.saveQuota(ctx, slot.quotaBinding, res.Samples); err != nil {
		return err
	}
	delete(r.refreshPending, slot)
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
	worker := quotaWorker{store: r.store, roots: r.roots, fetch: r.fetch}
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
	if slot.Client == "opencode" && len(res.Samples) > 0 && (res.Subject == "" || slot.Pin != res.Subject) {
		return quota.Result{Code: "credential_changed"}
	}
	return res
}
