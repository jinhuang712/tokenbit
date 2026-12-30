package index

import (
	"context"
	"errors"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/jinhuang712/tokenbit/src/adapter"
	"github.com/jinhuang712/tokenbit/src/meter"
)

// follow runs the loop of the adapters with stand-ins until the test ends.
func follow(t *testing.T, db *Store, open extOpener) {
	t.Helper()
	ctx, stop := context.WithCancel(t.Context())
	ended := make(chan error, 1)
	go func() { ended <- db.runAdapters(ctx, nil, nil, open) }()
	t.Cleanup(func() {
		stop()
		if err := <-ended; !errors.Is(err, context.Canceled) {
			t.Error("the loop ended by itself:", err)
		}
	})
}

func wantLook(t *testing.T, looks <-chan string, what string) {
	t.Helper()
	select {
	case <-looks:
	case <-time.After(10 * time.Second):
		t.Fatal("it does not look after", what)
	}
}

func wantNoLook(t *testing.T, looks <-chan string, what string) {
	t.Helper()
	select {
	case <-looks:
		t.Fatal("it looks after", what)
	case <-time.After(400 * time.Millisecond):
	}
}

func TestTheLoopFollowsTheRegistryTheInboxAndTheFiles(t *testing.T) {
	db, looks, watched := database(t), make(chan string, 16), t.TempDir()
	follow(t, db, func(reg adapter.RegisteredAdapter) extReader {
		return &fakeReader{reg: reg, looks: looks, watch: watched}
	})
	register(t, db, "acme")
	wantLook(t, looks, "it was enabled")
	wantNoLook(t, looks, "nothing")
	if err := adapter.QueueScan(db.dir, "acme"); err != nil {
		t.Fatal(err)
	}
	wantLook(t, looks, "somebody asked")
	// The folder is watched since the first turn. A change that comes while this
	// one is under way brings another.
	writeProfileFixture(t, filepath.Join(watched, "log"), "x")
	wantLook(t, looks, "a file changed")
	if _, err := adapter.DisableAdapter(db.dir, "acme"); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the source is off", func() bool {
		states, err := db.AdapterStates(t.Context())
		return err == nil && len(states) == 1 && states[0].Sources[0].Status == "disabled"
	})
	for len(looks) > 0 {
		<-looks
	}
	if err := adapter.QueueScan(db.dir, ""); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the inbox is empty", func() bool {
		files, err := adapter.InboxFiles(db.dir)
		return err == nil && len(files) == 0
	})
	wantNoLook(t, looks, "it was disabled")
}

func TestOnlyTwoAdaptersRunAtOnce(t *testing.T) {
	db, looks := database(t), make(chan string, 16)
	for _, id := range []string{"a", "b", "c", "d", "e"} {
		register(t, db, id)
	}
	var mu sync.Mutex
	now, most := 0, 0
	count := func(by int) {
		mu.Lock()
		defer mu.Unlock()
		now += by
		most = max(most, now)
	}
	follow(t, db, func(reg adapter.RegisteredAdapter) extReader {
		return &fakeReader{reg: reg, looks: looks, during: func(context.Context) {
			count(1)
			time.Sleep(60 * time.Millisecond)
			count(-1)
		}}
	})
	for range 5 {
		wantLook(t, looks, "the start")
	}
	mu.Lock()
	defer mu.Unlock()
	if most != extMaxConcurrent {
		t.Fatal(most, "at once")
	}
}

func TestGapsAndRefusalsDoNotGrowWithEachReading(t *testing.T) {
	db := database(t)
	reg := register(t, db, "acme")
	save(t, db, change{key: "f", events: []meter.Event{event("a", 100, 0)}})
	refused := meter.LimitRejection{Client: "ext.acme.app", Origin: "adapter", Profile: "p", AsOf: instant}
	// It has no place to go on from, and tells everything each time.
	reader := &fakeReader{reg: reg, looks: make(chan string, 8), usage: func(adapter.UsageRequest) (adapter.UsageResult, error) {
		return adapter.UsageResult{Mode: adapter.ModeIncremental, Gaps: map[string]int{"odd": 2}, Rejections: []meter.LimitRejection{refused}, Complete: true}, nil
	}}
	for range 3 {
		if err := db.syncAdapter(t.Context(), reg, reader, nil).failure(); err != nil {
			t.Fatal(err)
		}
	}
	r, err := db.Query(t.Context(), Request{Command: "discover", Now: instant.Add(time.Hour)})
	if err != nil || r.Coverage.Reasons["odd"] != 2 || len(r.Rejections) != 1 {
		t.Fatalf("%+v %+v %v", r.Coverage, r.Rejections, err)
	}
}

func TestUsageThatWasHandedOver(t *testing.T) {
	db := database(t)
	reg := register(t, db, "acme")
	save(t, db, change{key: "f", events: []meter.Event{event("a", 100, 0)}})
	hand := func(line string) {
		t.Helper()
		usage, err := adapter.DecodeIngest(reg, []byte(line+"\n"+`{"type":"done","mode":"incremental","complete":true}`))
		if err != nil {
			t.Fatal(err)
		}
		if err = adapter.QueueUsage(db.dir, "acme", usage); err != nil {
			t.Fatal(err)
		}
	}
	const line = `{"type":"usage","id":"x","client":"app","profile":"p","session_ref":"s","at":"2026-01-06T13:00:00Z","input_tokens":5,"output_tokens":1}`
	hand(line)
	hand(line)
	all, err := adapter.LoadRegistry(db.dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.takeInbox(t.Context(), all); err != nil {
		t.Fatal(err)
	}
	if got := read(t, db, Filter{Client: "ext.acme.app"}).Totals; got.Total != 6 || got.Count != 1 {
		t.Fatal(got)
	}
	// A snapshot of the same source does not take it away.
	reader := &fakeReader{reg: reg, looks: make(chan string, 8), usage: func(adapter.UsageRequest) (adapter.UsageResult, error) {
		return adapter.UsageResult{Mode: adapter.ModeSnapshot, Events: []meter.Event{usageEvent("y", 10)}, Complete: true}, nil
	}}
	if err = db.syncAdapter(t.Context(), reg, reader, nil).failure(); err != nil {
		t.Fatal(err)
	}
	if got := read(t, db, Filter{Client: "ext.acme.app"}).Totals; got.Total != 16 {
		t.Fatal(got)
	}
	// Nobody else puts anything there, nor for an adapter that is gone.
	writeProfileFixture(t, filepath.Join(db.dir, adapter.InboxDir, "1.json"), `{"version":1,"kind":"usage","adapter":"acme","sources":[{"client":"claude","profile":"p","result":{"mode":"incremental","complete":true}}]}`)
	hand(`{"type":"usage","id":"z","client":"app","at":"2026-01-06T13:00:00Z","input_tokens":900}`)
	if _, err = db.takeInbox(t.Context(), adapter.Registry{}); err != nil {
		t.Fatal(err)
	}
	if got := read(t, db, Filter{}).Totals; got.Total != 116 {
		t.Fatal(got)
	}
	if files, err := adapter.InboxFiles(db.dir); err != nil || len(files) != 0 {
		t.Fatal(files, err)
	}
}

// One damaged entry must not stop the adapters beside it.
func TestADamagedEntryStopsOnlyItsAdapter(t *testing.T) {
	db, reg := prepared(t)
	other := register(t, db, "other")
	looks := make(chan string, 16)
	all := adapter.Registry{Adapters: []adapter.RegisteredAdapter{other}, Broken: []string{"acme"}}
	reader := &fakeReader{reg: reg, looks: looks}
	if err := db.syncAdapter(t.Context(), reg, reader, nil).failure(); err != nil {
		t.Fatal(err)
	}
	if err := db.markAdapters(t.Context(), all); err != nil {
		t.Fatal(err)
	}
	if s := stateOf(t, db, "ext.acme.app"); s.Status != extDisabled {
		t.Fatalf("%+v", s)
	}
	r := &extRunner{store: db, open: func(reg adapter.RegisteredAdapter) extReader { return &fakeReader{reg: reg, looks: looks} }, slots: map[string]*extSlot{}, notify: func() {}}
	r.reload(context.WithoutCancel(t.Context()), time.Now())
	if len(r.slots) != 2 {
		t.Fatal(r.slots)
	}
	r.keepOnly(all.Adapters)
	if len(r.slots) != 1 || r.slots["other"] == nil {
		t.Fatal(r.slots)
	}
}
