package index

import (
	"maps"
	"testing"
	"time"

	"github.com/jinhuang712/tokenbit/internal/codex"
	"github.com/jinhuang712/tokenbit/internal/meter"
)

// Gaps count for a range only when a record of the range can be behind them:
// by the time of the request, or else by the last write of its log.
func TestGapsBelongToTheRange(t *testing.T) {
	db := database(t)
	day := 24 * time.Hour
	log := func(key, client, reason string, written time.Time, n int, events ...meter.Event) change {
		return change{key: key, replace: true, events: events, state: stream{Client: client, Modified: written.UnixNano(), Cursor: codex.Cursor{
			Skipped: n, Reasons: map[string]int{reason: n},
		}}}
	}
	request := func(id, client string, at time.Time) meter.Event {
		return meter.Event{ID: id, Client: client, Session: "s-" + client, At: at, Model: "m", Input: 10, Output: 1, Total: 11}
	}
	unknown, unused := request("a-1", "antigravity", instant), request("o-1", "opencode", instant.Add(-3*day))
	unknown.NoCache, unused.NoUsage, unused.Tokens = true, true, codex.Tokens{}
	older := request("a-2", "antigravity", instant.Add(-3*day))
	older.NoCache = true
	save(
		t, db,
		log("claude-old", "claude", "invalid_usage", instant.Add(-2*day), 4, request("c-1", "claude", instant.Add(-2*day))),
		log("claude-new", "claude", "invalid_usage", instant, 3, request("c-2", "claude", instant)),
		log("db-a", "antigravity", "antigravity_cache_unknown", instant, 2, unknown, older),
		log("db-o", "opencode", "opencode_missing_usage", instant, 1, unused),
	)
	from, until := instant.Add(-day), instant.Add(time.Minute)
	for _, c := range []struct {
		name    string
		from    *time.Time
		gaps    int
		count   int64
		reasons map[string]int
	}{
		{"all history", nil, 10, 0, map[string]int{"invalid_usage": 7, "antigravity_cache_unknown": 2, "opencode_missing_usage": 1}},
		{"last day", &from, 4, 2, map[string]int{"invalid_usage": 3, "antigravity_cache_unknown": 1}},
	} {
		r, err := db.Query(t.Context(), Request{Command: "usage", From: c.from, Until: &until, Now: until})
		if err != nil {
			t.Fatal(err)
		}
		if r.Coverage.Gaps != c.gaps || r.Coverage.Requests != c.count || !maps.Equal(r.Coverage.Reasons, c.reasons) || r.MetricState != "partial" {
			t.Errorf("%s: %+v %s", c.name, r.Coverage, r.MetricState)
		}
	}
}

// The ledger of the desktop finds its range last, and its gaps follow it.
func TestLedgerCountsGapsOfItsPeriod(t *testing.T) {
	db := database(t)
	for i, written := range []time.Time{instant, instant.AddDate(0, -3, 0)} {
		save(t, db, change{key: string(rune('a' + i)), state: stream{Client: "claude", Modified: written.UnixNano(), Cursor: codex.Cursor{Skipped: 1, Reasons: map[string]int{"invalid_usage": 1}}}})
	}
	r, err := db.Query(t.Context(), Request{Command: "economics", Inferred: true, Desktop: true, Now: instant})
	if err != nil || r.Coverage.Gaps != 1 {
		t.Fatalf("%+v %v", r.Coverage, err)
	}
}

func TestDeletedLogKeepsItsUsage(t *testing.T) {
	db := database(t)
	e := meter.Event{ID: "a", Client: "claude", Session: "s", At: instant, Model: "m", Input: 10, Output: 1, Total: 11}
	status := Status{Sources: []Source{{Client: "claude", Status: "ready", Files: 1, Missing: 1}}}
	if err := db.commit(t.Context(), []change{{key: "gone", replace: true, events: []meter.Event{e}}}, status, meter.Preferences{}, false); err != nil {
		t.Fatal(err)
	}
	if r := read(t, db, Filter{}); r.Coverage.Missing != 1 || r.Totals.Total != 11 || r.MetricState != "measured" {
		t.Fatalf("%+v %+v %s", r.Coverage, r.Totals, r.MetricState)
	}
}
