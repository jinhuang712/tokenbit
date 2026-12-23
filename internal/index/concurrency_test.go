package index

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jinhuang712/tokenbit/internal/meter"
)

type stressHarness struct {
	t          *testing.T
	dir        string
	sourceDir  string
	sessions   *os.Root
	writer     *Store
	sharedRO   *Store
	refresh    chan chan struct{}
	queryCount atomic.Int64
	errCount   atomic.Int64
}

func newStressHarness(t *testing.T) *stressHarness {
	t.Helper()
	dir := t.TempDir()
	sourceDir := t.TempDir()
	sessionsDir := filepath.Join(sourceDir, "sessions")
	if err := os.MkdirAll(sessionsDir, 0o700); err != nil {
		t.Fatal(err)
	}
	sessions, err := os.OpenRoot(sessionsDir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sessions.Close() })
	seed, err := os.ReadFile("../../examples/codex/sessions/sample.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	if err := sessions.WriteFile("stress.jsonl", seed, 0o600); err != nil {
		t.Fatal(err)
	}
	writer, err := Open(dir, true)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := writer.Close(); err != nil {
			t.Errorf("writer close: %v", err)
		}
		if err := writer.Close(); err != nil {
			t.Errorf("writer second close: %v", err)
		}
	})
	return &stressHarness{
		t:         t,
		dir:       dir,
		sourceDir: sourceDir,
		sessions:  sessions,
		writer:    writer,
		refresh:   make(chan chan struct{}, 1),
	}
}

func TestHighConcurrencySharedCoreUnderActiveWriter(t *testing.T) {
	h := newStressHarness(t)
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()

	obsErr := h.startObserver(ctx, cancel)
	var err error
	h.sharedRO, err = Open(h.dir, false)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := h.sharedRO.Close(); err != nil {
			t.Errorf("sharedRO close: %v", err)
		}
		if err := h.sharedRO.Close(); err != nil {
			t.Errorf("sharedRO second close: %v", err)
		}
	})

	h.runWorkload(ctx)
	cancel()
	if err := <-obsErr; !errors.Is(err, context.Canceled) {
		t.Fatalf("observe returned %v, want context.Canceled", err)
	}
}

func (h *stressHarness) startObserver(ctx context.Context, cancel context.CancelFunc) <-chan error {
	h.t.Helper()
	ready := make(chan struct{})
	obsErr := make(chan error, 1)
	go func() {
		err := h.writer.Observe(ctx, []Root{{Client: "codex", Path: h.sourceDir}}, ready, h.refresh, nil)
		obsErr <- err
		cancel()
	}()
	select {
	case <-ready:
		return obsErr
	case err := <-obsErr:
		h.t.Fatalf("observe exited before ready: %v", err)
	case <-time.After(5 * time.Second):
		h.t.Fatal("timed out waiting for ready")
	}
	return obsErr
}

func (h *stressHarness) runWorkload(ctx context.Context) {
	h.t.Helper()
	var wg sync.WaitGroup
	wg.Go(func() { h.mutateLoop(ctx) })
	for i := range 8 {
		wg.Go(func() { h.sharedReaderLoop(ctx, i) })
		wg.Go(func() { h.ephemeralReaderLoop(ctx, i) })
	}
	wg.Wait()
	if h.errCount.Load() != 0 {
		h.t.Fatalf("recorded %d concurrent errors", h.errCount.Load())
	}
	if h.queryCount.Load() < 64 {
		h.t.Fatalf("too few concurrent queries executed: %d", h.queryCount.Load())
	}
}

func (h *stressHarness) mutateLoop(ctx context.Context) {
	for i := range 12 {
		if err := h.appendUsageLine(i); err != nil {
			h.errCount.Add(1)
			h.t.Errorf("append %d: %v", i, err)
			return
		}
		if i%3 == 0 && !h.renameAndRefresh(ctx, i) {
			return
		}
		claimWin := meter.Window{
			Client:  "codex",
			Account: "work",
			Pool:    "5h",
			Reset:   time.Date(2026, 1, 2, 0, i, 0, 0, time.UTC),
		}
		if _, err := h.writer.Claim(ctx, claimWin, "stress"); err != nil {
			h.errCount.Add(1)
			h.t.Errorf("claim: %v", err)
			return
		}
		time.Sleep(15 * time.Millisecond)
	}
}

func (h *stressHarness) appendUsageLine(i int) error {
	line := fmt.Sprintf(
		`{"timestamp":"2026-01-01T13:00:%02dZ","type":"token_usage_record","payload":{"response_id":"stress-%d","usage":{"input_tokens":10,"output_tokens":5,"total_tokens":15}}}`+"\n",
		10+i, i,
	)
	f, err := h.sessions.OpenFile("stress.jsonl", os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	_, wErr := f.WriteString(line)
	cErr := f.Close()
	if wErr != nil {
		return wErr
	}
	return cErr
}

func (h *stressHarness) renameAndRefresh(ctx context.Context, i int) bool {
	if err := meter.RenameAccount(h.dir, "work", fmt.Sprintf("Work %d", i)); err != nil {
		h.errCount.Add(1)
		h.t.Errorf("rename account: %v", err)
		return false
	}
	ack := make(chan struct{})
	select {
	case h.refresh <- ack:
	case <-ctx.Done():
		return false
	}
	select {
	case <-ack:
		return true
	case <-ctx.Done():
		return false
	}
}

func (h *stressHarness) sharedReaderLoop(ctx context.Context, worker int) {
	cmds := stressQueryRequests()
	var prevRev, prevTotal int64
	for step := range 24 {
		q := cmds[(worker+step)%len(cmds)]
		r, err := h.sharedRO.Query(ctx, q)
		if err != nil {
			h.errCount.Add(1)
			h.t.Errorf("shared reader %d (%s): %v", worker, q.Command, err)
			return
		}
		if r.Revision < prevRev {
			h.errCount.Add(1)
			h.t.Errorf("shared reader %d revision went backwards: %d -> %d", worker, prevRev, r.Revision)
			return
		}
		prevRev = r.Revision
		if q.Command == "usage" && q.Group == "" {
			if r.Totals.Total < prevTotal || r.Totals.Total < 41103 {
				h.errCount.Add(1)
				h.t.Errorf("shared reader %d non-monotonic totals: %d -> %d", worker, prevTotal, r.Totals.Total)
				return
			}
			prevTotal = r.Totals.Total
		}
		h.queryCount.Add(1)
	}
}

func (h *stressHarness) ephemeralReaderLoop(ctx context.Context, worker int) {
	cmds := stressQueryRequests()
	for step := range 8 {
		ro, err := Open(h.dir, false)
		if err != nil {
			h.errCount.Add(1)
			h.t.Errorf("ephemeral open %d: %v", worker, err)
			return
		}
		q := cmds[(worker+step)%len(cmds)]
		r, err := ro.Query(ctx, q)
		closeErr := ro.Close()
		if err != nil || closeErr != nil || r.Revision < 1 {
			h.errCount.Add(1)
			h.t.Errorf("ephemeral query %d (%s): err=%v close=%v rev=%d", worker, q.Command, err, closeErr, r.Revision)
			return
		}
		h.queryCount.Add(1)
	}
}

func stressQueryRequests() []Request {
	from := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	until := time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC)
	return []Request{
		{Command: "status"},
		{Command: "windows"},
		{Command: "discover"},
		{Command: "usage", Group: ""},
		{Command: "usage", Group: "session"},
		{Command: "models", From: &from, Until: &until, Group: "model"},
		{Command: "economics", From: &from, Until: &until},
		{Command: "report", From: &from, Until: &until},
	}
}

func TestColdStartReaderWriterRace(t *testing.T) {
	dir := t.TempDir()
	var wg sync.WaitGroup
	var badErrors, sawReady atomic.Int64
	done := make(chan struct{})

	for range 10 {
		wg.Go(func() {
			pollColdStartReader(t, dir, done, &badErrors, &sawReady)
		})
	}
	time.Sleep(10 * time.Millisecond)
	db, err := Open(dir, true)
	if err != nil {
		close(done)
		wg.Wait()
		t.Fatal(err)
	}
	save(t, db, change{key: "cold", events: []meter.Event{event("init", 10, 1)}})
	deadline := time.Now().Add(3 * time.Second)
	for sawReady.Load() < 10 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	close(done)
	wg.Wait()
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	if badErrors.Load() != 0 || sawReady.Load() == 0 {
		t.Fatalf("cold start badErrors=%d sawReady=%d", badErrors.Load(), sawReady.Load())
	}
}

func pollColdStartReader(t *testing.T, dir string, done <-chan struct{}, badErrors, sawReady *atomic.Int64) {
	for {
		select {
		case <-done:
			return
		default:
		}
		ro, err := Open(dir, false)
		if err != nil {
			if !errors.Is(err, ErrNotIndexed) {
				badErrors.Add(1)
				t.Errorf("unexpected cold-start open error: %v", err)
				return
			}
			continue
		}
		r, qErr := ro.Query(t.Context(), Request{Command: "status"})
		_ = ro.Close()
		if qErr != nil {
			if !errors.Is(qErr, ErrNotIndexed) {
				badErrors.Add(1)
				t.Errorf("unexpected cold-start query error: %v", qErr)
				return
			}
			continue
		}
		if r.Revision >= 1 {
			sawReady.Add(1)
			return
		}
	}
}

func TestNilAndReadOnlyStoreLifecycleGuards(t *testing.T) {
	var nilStore *Store
	if err := nilStore.Close(); err != nil {
		t.Fatalf("nil Close: %v", err)
	}
	if err := nilStore.Observe(t.Context(), nil, nil, nil, nil); !errors.Is(err, sql.ErrTxDone) {
		t.Fatalf("nil Observe: got %v, want sql.ErrTxDone", err)
	}
	db := database(t)
	ro, err := Open(db.dir, false)
	if err != nil {
		t.Fatal(err)
	}
	if err := ro.Observe(t.Context(), nil, nil, nil, nil); !errors.Is(err, sql.ErrTxDone) {
		t.Fatalf("read-only Observe: got %v, want sql.ErrTxDone", err)
	}
	if err := ro.Close(); err != nil {
		t.Fatalf("first ro Close: %v", err)
	}
	if err := ro.Close(); err != nil {
		t.Fatalf("second ro Close: %v", err)
	}
}
