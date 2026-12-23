package index

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jinhuang712/tokenbit/internal/meter"
	"github.com/jinhuang712/tokenbit/internal/quota"
)

func startQuotaObserver(t *testing.T, ctx context.Context, cancel context.CancelFunc, db *Store, opts quotaOptions) {
	t.Helper()
	result := make(chan error, 1)
	go func() {
		result <- db.observeQuota(ctx, opts)
	}()
	t.Cleanup(func() {
		cancel()
		if err := <-result; err != nil && !errors.Is(err, context.Canceled) {
			t.Errorf("observeQuota returned unexpected error: %v", err)
		}
	})
}

func waitQuotaSignal[T any](t *testing.T, ctx context.Context, ch <-chan T, msg string) T {
	t.Helper()
	select {
	case v := <-ch:
		return v
	case <-ctx.Done():
		t.Fatal(msg)
		var zero T
		return zero
	}
}

func TestQuotaRunnerWakesAtRetryAtWhenNextIsPast(t *testing.T) {
	db := database(t)
	roots, src := quotaFixture(t, db, "codex")
	now := time.Now().UTC()
	// Simulate persisted state where Next is zero/stale while RetryAt is still in the future.
	retryAt := now.Add(80 * time.Millisecond)
	binding := quotaBinding{Source: src, Enabled: true, RetryAt: retryAt}
	if err := db.saveQuota(t.Context(), binding, nil); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	called := make(chan time.Time, 1)
	fetch := func(s quota.Source, _ context.Context, _, _, _ string) quota.Result {
		at := time.Now().UTC()
		called <- at
		return quota.Result{Samples: []meter.Sample{s.Sample("codex", at, at.Add(time.Hour), 300, 10)}}
	}
	startQuotaObserver(t, ctx, cancel, db, quotaOptions{roots: roots, notify: func() {}, fetch: fetch})

	at := waitQuotaSignal(t, ctx, called, "quotaRunner missed RetryAt wakeup when Next was zero")
	if at.Before(retryAt) {
		t.Fatalf("dispatched before RetryAt: %v < %v", at, retryAt)
	}
}
