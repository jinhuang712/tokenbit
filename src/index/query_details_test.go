package index

import (
	"testing"
	"time"

	"github.com/jinhuang712/tokenbit/src/meter"
)

func TestTrendUnalignedBoundsAndDeletedGhostRows(t *testing.T) {
	db := database(t)
	base := time.Date(2026, 5, 1, 10, 0, 0, 0, time.UTC)
	e1 := meter.Event{
		ID: "e1", Session: "s1", Client: "codex", Provider: "openai", Connection: "default",
		Model: "gpt-5", At: base.Add(2 * time.Minute), Basis: "counter_delta",
		Input: 100, Output: 20, Total: 120,
	}
	e2 := e1
	e2.ID = "e2"
	e2.At = base.Add(10 * time.Minute)
	e2.Input, e2.Output, e2.Total = 200, 40, 240
	e3 := e1
	e3.ID = "e3"
	e3.At = base.Add(20 * time.Minute)
	e3.Input, e3.Output, e3.Total = 300, 60, 360

	if err := db.commit(t.Context(), []change{
		{key: "f1", replace: true, events: []meter.Event{e1, e2}},
		{key: "f2", replace: true, events: []meter.Event{e3}},
	}, Status{}, meter.Preferences{}, false); err != nil {
		t.Fatal(err)
	}
	// Replace f2 with no events so trend_remove leaves a zero-total bucket at 10:15.
	if err := db.commit(t.Context(), []change{{key: "f2", replace: true}}, Status{}, meter.Preferences{}, false); err != nil {
		t.Fatal(err)
	}

	tx, err := db.db.BeginTx(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback() }()

	// Aligned query uses trend table and must exclude zero-total ghost buckets.
	fromAligned, untilAligned := base, base.Add(30*time.Minute)
	aligned, err := trend(t.Context(), tx, Filter{From: &fromAligned, Until: &untilAligned})
	if err != nil {
		t.Fatal(err)
	}
	if len(aligned) != 1 || aligned[0].Total != 360 {
		t.Fatalf("expected 1 non-zero aligned bucket with total 360, got %+v", aligned)
	}

	// Unaligned query [10:05, 10:15) must include e2 (10:10) and exclude e1 (10:02).
	fromUnaligned, untilUnaligned := base.Add(5*time.Minute), base.Add(15*time.Minute)
	unaligned, err := trend(t.Context(), tx, Filter{From: &fromUnaligned, Until: &untilUnaligned})
	if err != nil {
		t.Fatal(err)
	}
	if len(unaligned) != 1 || unaligned[0].Total != 240 {
		t.Fatalf("expected unaligned bucket total 240, got %+v", unaligned)
	}
}

func TestCompactRejectionsDeterministicDedup(t *testing.T) {
	at := instant
	r1 := meter.LimitRejection{Profile: "ab", Session: "c", Period: "five_hour", Client: "claude", AsOf: at, Reset: at.Add(time.Hour)}
	r2 := meter.LimitRejection{Profile: "a", Session: "bc", Period: "five_hour", Client: "claude", AsOf: at, Reset: at.Add(2 * time.Hour)}
	rep := Report{Rejections: []meter.LimitRejection{r1, r2, r1}}
	rep.compactRejections("discover")
	if len(rep.Rejections) != 2 {
		t.Fatalf("expected 2 distinct rejections after dedup, got %+v", rep.Rejections)
	}
	if rep.Rejections[0].Profile != "a" || rep.Rejections[1].Profile != "ab" {
		t.Fatalf("unexpected deterministic order: %+v", rep.Rejections)
	}
}

func TestModelsQueryHonorsConfiguredBillingPeriod(t *testing.T) {
	db := database(t)
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.Local)
	prefs := meter.Preferences{BillingDays: map[string]int{"default": 15}}
	if err := db.commit(t.Context(), nil, Status{}, prefs, true); err != nil {
		t.Fatal(err)
	}
	wantFrom := time.Date(2026, 11, 15, 0, 0, 0, 0, time.Local)
	r, err := db.Query(t.Context(), Request{Command: "models", BillingPeriod: true, Now: now})
	if err != nil {
		t.Fatal(err)
	}
	if r.Filter.From == nil || !r.Filter.From.Equal(wantFrom) {
		t.Fatalf("models billing period From = %v, want %v", r.Filter.From, wantFrom)
	}
	r, err = db.Query(t.Context(), Request{BillingPeriod: true, BillingCycle: 1, Now: now, Desktop: true})
	if err != nil {
		t.Fatal(err)
	}
	if !r.Filter.From.Equal(wantFrom.AddDate(0, -1, 0)) || r.Filter.Until == nil || !r.Filter.Until.Equal(wantFrom) {
		t.Fatalf("the period before is %v to %v", r.Filter.From, r.Filter.Until)
	}
}
