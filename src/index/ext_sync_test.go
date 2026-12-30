package index

import (
	"errors"
	"testing"

	"github.com/jinhuang712/tokenbit/src/adapter"
	"github.com/jinhuang712/tokenbit/src/meter"
)

// What passes the sanitizer can still be more than the index takes.
func TestTheIndexHasTheLastWord(t *testing.T) {
	db := database(t)
	reg := register(t, db, "acme")
	save(t, db, change{key: "f", events: []meter.Event{event("a", 100, 0)}})
	wild := usageEvent("b", 5)
	wild.At = instant.AddDate(9000, 0, 0)
	reader := &fakeReader{reg: reg, looks: make(chan string, 8)}
	give := func(events ...meter.Event) error {
		reader.usage = func(adapter.UsageRequest) (adapter.UsageResult, error) {
			return adapter.UsageResult{Mode: adapter.ModeIncremental, Events: events, NextCursor: adapter.Cursor{Offset: 1}, Complete: true}, nil
		}
		return db.syncAdapter(t.Context(), reg, reader, nil).failure()
	}
	if err := give(usageEvent("a", 7), wild); !errors.Is(err, ErrInvalidBatch) {
		t.Fatal(err)
	}
	r := read(t, db, Filter{})
	if r.Totals.Total != 100 || r.Sources[0].Errors["invalid_batch"] != 1 {
		t.Fatalf("%+v %+v", r.Totals, r.Sources)
	}
	if at, err := db.extCursor(t.Context(), extSource{"acme", "ext.acme.app", "p"}); err != nil || at.mode != "" {
		t.Fatal("the cursor goes on without its requests", at, err)
	}
	if err := give(usageEvent("a", 7)); err != nil {
		t.Fatal(err)
	}
	if r = read(t, db, Filter{}); r.Totals.Total != 107 || r.Sources[0].Status != "ready" || len(r.Sources[0].Errors) != 0 {
		t.Fatalf("%+v %+v", r.Totals, r.Sources)
	}
	reader.usage = func(req adapter.UsageRequest) (adapter.UsageResult, error) {
		return adapter.UsageResult{Mode: adapter.ModeIncremental, NextCursor: req.Cursor}, nil
	}
	if err := db.syncAdapter(t.Context(), reg, reader, nil).failure(); !errors.Is(err, errNoProgress) {
		t.Fatal("it is asked forever:", err)
	}
}
