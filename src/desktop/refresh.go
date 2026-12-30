package desktop

import (
	"context"
	"sync"

	"github.com/jinhuang712/tokenbit/src/index"
)

// actions is a lossless FIFO queue of window callbacks drained by the loop.
// Pushing never blocks the UI thread and never drops a request on bursts.
type actions struct {
	mu    sync.Mutex
	items []func() bool
	ready chan struct{}
}

func newActions() *actions {
	return &actions{ready: make(chan struct{}, 1)}
}

func (q *actions) push(fn func() bool) {
	q.mu.Lock()
	q.items = append(q.items, fn)
	q.mu.Unlock()
	sendNonBlocking(q.ready, struct{}{})
}

func (q *actions) pop() func() bool {
	q.mu.Lock()
	defer q.mu.Unlock()
	if len(q.items) == 0 {
		return nil
	}
	fn := q.items[0]
	q.items[0] = nil
	q.items = q.items[1:]
	if len(q.items) > 0 {
		sendNonBlocking(q.ready, struct{}{})
	}
	return fn
}

// refresher coordinates a user-triggered refresh of the local logs and the
// enabled quota checks, and keeps what it asks of these even when the quota
// worker's channel is full. The switches go past it, see index.Store.SwitchQuota.
type refresher struct {
	active         bool
	quotaFailed    bool
	done           chan struct{}
	observeDone    chan struct{}
	observeRefresh chan chan struct{}
	quotaDone      chan struct{}
	pending        []index.QuotaAction
	readAll        func(<-chan struct{})
}

func newRefresher(quotaDone chan struct{}) refresher {
	return refresher{
		done:           make(chan struct{}, 1),
		observeDone:    make(chan struct{}),
		observeRefresh: make(chan chan struct{}),
		quotaDone:      quotaDone,
	}
}

// queueQuota keeps a refresh of the quotas until the quota worker takes it.
func (r *refresher) queueQuota(action index.QuotaAction) {
	if r.quotaFailed {
		if action.Done != nil {
			close(action.Done)
		}
		return
	}
	r.pending = append(r.pending, action)
}

// nextQuota returns the channel and next action for the loop's select, or a
// nil channel when nothing waits or the quota worker has stopped.
func (r *refresher) nextQuota(out chan<- index.QuotaAction) (chan<- index.QuotaAction, index.QuotaAction) {
	if r.quotaFailed || len(r.pending) == 0 {
		return nil, index.QuotaAction{}
	}
	return out, r.pending[0]
}

// sentQuota drops the head of the queue once the quota worker took it.
func (r *refresher) sentQuota() {
	r.pending[0] = index.QuotaAction{}
	r.pending = r.pending[1:]
}

// failQuotas marks the quota worker stopped and releases any pending refreshes.
func (r *refresher) failQuotas() {
	r.quotaFailed = true
	for _, action := range r.pending {
		if action.Done != nil {
			close(action.Done)
		}
	}
	r.pending = nil
}

// start begins one refresh unless one is under way, returning false when it
// was already active.
func (r *refresher) start() bool {
	if r.active {
		return false
	}
	r.active = true
	var quotaDone chan struct{}
	if !r.quotaFailed {
		quotaDone = make(chan struct{})
		r.queueQuota(index.QuotaAction{Refresh: true, Done: quotaDone})
	}
	r.readAll(quotaDone)
	return true
}

func (r *refresher) finish() { r.active = false }

// readAgain waits until the logs are read and the quotas have answered, or
// until those who do it have ended.
func (r *refresher) readAgain(ctx context.Context, quotaDone <-chan struct{}) {
	var both sync.WaitGroup
	both.Go(func() {
		done := make(chan struct{})
		ask(ctx, r.observeRefresh, done, done, r.observeDone)
	})
	if quotaDone != nil {
		both.Go(func() {
			select {
			case <-quotaDone:
			case <-r.quotaDone:
			case <-ctx.Done():
			}
		})
	}
	both.Wait()
	sendNonBlocking(r.done, struct{}{})
}

// ask gives a worker a job and waits until it is done. It gives up once the
// worker is gone or ctx ends.
func ask[T any](ctx context.Context, worker chan<- T, job T, done, gone <-chan struct{}) {
	select {
	case worker <- job:
	case <-gone:
		return
	case <-ctx.Done():
		return
	}
	select {
	case <-done:
	case <-gone:
	case <-ctx.Done():
	}
}
