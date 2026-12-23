package index

import (
	"encoding/json"
	"math"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/jinhuang712/tokenbit/internal/codex"
	"github.com/jinhuang712/tokenbit/internal/meter"
)

func queryModels(t *testing.T, db *Store, f Filter) Report {
	t.Helper()
	until := instant.Add(time.Minute)
	if f.From == nil {
		f.From = &instant
	}
	if f.Until == nil {
		f.Until = &until
	}
	r, err := db.Query(t.Context(), Request{Command: "models", Filter: f, Now: until})
	if err != nil {
		t.Fatal(err)
	}
	f.Group = ""
	u, err := db.Query(t.Context(), Request{Command: "usage", Filter: f, Now: until})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(r.Totals, u.Totals) {
		t.Fatalf("models totals %+v differ from usage totals %+v", r.Totals, u.Totals)
	}
	return r
}

func TestModelsLedgerTotalsAndRoutes(t *testing.T) {
	db := database(t)
	a := event("a", 80, 40)
	a.Provider, a.Connection = "anthropic", "api"
	a.Output, a.Reasoning, a.Written, a.Total = 20, 5, 10, 100
	b, c, d := a, a, a
	b.ID, b.Connection, b.NoCache = "b", "other", true
	c.ID, c.Client = "c", "opencode"
	d.ID, d.Client, d.Provider = "d", "opencode", "openrouter"
	unknown := event("e", 50, 20)
	unknown.Model = "unpriced-test-model"
	save(t, db, change{key: "main", events: []meter.Event{a, b, c, d, unknown}})
	save(t, db, change{key: "replay", events: []meter.Event{a}})
	outside := a
	outside.ID, outside.At = "outside", instant.Add(time.Minute)
	save(t, db, change{key: "outside", events: []meter.Event{outside}})

	byModel := queryModels(t, db, Filter{})
	if len(byModel.Models) != 2 || byModel.Totals.Total != 450 {
		t.Fatalf("unexpected model totals %+v", byModel.Models)
	}
	opus, unpriced := byModel.Models[0], byModel.Models[1]
	if opus.RouteKey != (RouteKey{Model: a.Model}) || opus.Count != 4 || opus.Total != 400 ||
		opus.Input != 320 || opus.Output != 80 || opus.Reasoning != 20 || opus.Written != 40 ||
		opus.Cached != 120 || opus.Comparable != 3 || opus.Denominator != 240 || opus.Average != 100 ||
		opus.Priced != 3 || opus.PriceStatus != "partial_prices" || opus.UnitUSD != nil {
		t.Fatalf("unexpected priced-model aggregation %+v", opus)
	}
	expectModelValue(t, opus.Share, 400.0/450)
	expectModelValue(t, opus.CacheHit, 0.5)
	expectModelValue(t, opus.Estimate, 0.001734)
	if unpriced.Model != unknown.Model || unpriced.PriceStatus != "unpriced" || unpriced.Estimate != nil {
		t.Fatalf("unexpected unpriced model %+v", unpriced)
	}

	routes := queryModels(t, db, Filter{Group: "route", Model: a.Model}).Models
	if len(routes) != 4 {
		t.Fatalf("expected separate provider, client, and connection routes, got %+v", routes)
	}
	for _, want := range []meter.Event{a, b, c, d} {
		filter := Filter{Group: "route", Model: want.Model, Provider: want.Provider, Client: want.Client, Connection: want.Connection}
		filtered := queryModels(t, db, filter).Models
		key := RouteKey{Model: want.Model, Provider: want.Provider, Client: want.Client, Connection: want.Connection}
		if len(filtered) != 1 || filtered[0].RouteKey != key || filtered[0].Count != 1 || filtered[0].Total != 100 {
			t.Fatalf("unexpected filtered route %+v", filtered)
		}
		status := "complete"
		if want.NoCache {
			status = "unpriced"
		}
		if filtered[0].PriceStatus != status {
			t.Fatalf("unexpected route price status %+v", filtered[0])
		}
		if status == "complete" {
			expectModelValue(t, filtered[0].UnitUSD, 28.9)
		}
		expectModelValue(t, filtered[0].Share, 1)
	}
}

func expectModelValue(t *testing.T, got *float64, want float64) {
	t.Helper()
	if got == nil {
		t.Fatalf("missing value, want %v", want)
	}
	if math.Abs(*got-want) > 1e-10 {
		t.Fatalf("got %v, want %v", *got, want)
	}
}

func expectRate(t *testing.T, got *Speed, want Speed) {
	t.Helper()
	if got == nil || got.Samples != want.Samples || got.Tokens != want.Tokens || got.Millis != want.Millis {
		t.Fatalf("got %+v, want %+v", got, want)
	}
	expectModelValue(t, &got.TPS, want.TPS)
	expectModelValue(t, &got.P10, want.P10)
	expectModelValue(t, &got.P50, want.P50)
	expectModelValue(t, &got.P90, want.P90)
}

func TestModelsOpenCodeTimingUsesMeasuredOutput(t *testing.T) {
	db := database(t)
	zero, twoHundred := int64(0), int64(200)
	a := event("a", 80, 40)
	a.Client, a.Provider, a.Connection = "opencode", "anthropic", "api"
	a.Output, a.Reasoning, a.Total, a.ElapsedMS, a.ToFirstMS = 20, 10, 100, 1000, &zero
	b, c, d, mirror := a, a, a, a
	b.ID, b.Output, b.Total, b.ElapsedMS, b.ToFirstMS = "b", 60, 140, 2000, &twoHundred
	b.NoCache = true
	c.ID, c.Output, c.Total, c.ElapsedMS, c.ToFirstMS = "c", 100, 180, 1000, nil
	d.ID, d.ElapsedMS, d.ToFirstMS = "d", 0, nil
	mirror.ID, mirror.Connection = "m", "claude-agent"
	save(t, db, change{key: "snapshot", replace: true, events: []meter.Event{a, b, c, d, mirror}})
	save(t, db, change{key: "snapshot-copy", replace: true, events: []meter.Event{a}})

	r := queryModels(t, db, Filter{Group: "route", Client: "opencode", Connection: "api"})
	if len(r.Models) != 1 || r.Totals.Count != 4 || r.Totals.Output != 200 {
		t.Fatalf("unexpected OpenCode totals %+v", r.Totals)
	}
	m := r.Models[0]
	if m.OpenCode == nil || m.OpenCode.Messages != 4 || m.Codex != nil || m.TimingStatus != "partial_timing" {
		t.Fatalf("unexpected OpenCode timing %+v", m)
	}
	expectRate(t, m.OpenCode.Elapsed, Speed{Samples: 3, Tokens: 180, Millis: 4000, TPS: 45, Percentiles: Percentiles{22, 30, 86}})
	expectRate(t, m.OpenCode.AfterFirst, Speed{Samples: 2, Tokens: 80, Millis: 2800, TPS: 80.0 / 2.8,
		Percentiles: Percentiles{20 + (100.0/3-20)*0.1, (20 + 100.0/3) / 2, 20 + (100.0/3-20)*0.9}})
	if m.OpenCode.TTFT == nil || *m.OpenCode.TTFT != (Percentiles{20, 100, 180}) {
		t.Fatalf("unexpected time to first token %+v", m.OpenCode.TTFT)
	}
	r = queryModels(t, db, Filter{Client: "opencode", Connection: "claude-agent"})
	if len(r.Models) != 1 || r.Models[0].OpenCode != nil || r.Models[0].TimingStatus != "no_timing_evidence" {
		t.Fatalf("Claude-agent timing leaked into model report %+v", r.Models)
	}
}

func TestModelsCodexTimingAcrossCommits(t *testing.T) {
	db := database(t)
	a := event("a", 80, 40)
	a.Client, a.Provider, a.Connection, a.Model, a.Turn = "codex", "openai", "api", "gpt-5.5", "turn"
	a.Output, a.Total = 30, 110
	state := stream{Cursor: codex.Cursor{Session: a.Session}}
	comment := codex.MessageTiming{ID: "comment", Turn: a.Turn, Model: a.Model, Phase: "commentary", At: instant, Tokens: 10, DurationMS: 1000}
	final := codex.MessageTiming{ID: "final", Turn: a.Turn, Model: a.Model, Phase: "final_answer", At: instant, Tokens: 40, DurationMS: 2000}
	missing := codex.MessageTiming{ID: "missing", Turn: a.Turn, Model: a.Model, Phase: "other", At: instant}
	conflicting := final
	conflicting.ID = "conflicting-copy"
	save(t, db, change{key: "stream", state: state, messages: []codex.MessageTiming{comment, final, missing, conflicting}})
	if got := queryModels(t, db, Filter{}); len(got.Models) != 0 {
		t.Fatalf("message timing created token observations %+v", got.Models)
	}
	save(t, db, change{key: "stream", state: state, events: []meter.Event{a}, messages: []codex.MessageTiming{comment}})
	conflicting.DurationMS++
	wrongModel := final
	wrongModel.ID, wrongModel.Model = "wrong-model", "gpt-5.4"
	wrongTurn := final
	wrongTurn.ID, wrongTurn.Turn = "wrong-turn", "orphan"
	otherSession := final
	otherSession.ID = "other-session"
	save(t, db,
		change{key: "copy", state: state, events: []meter.Event{a}, messages: []codex.MessageTiming{comment, final, conflicting, wrongModel, wrongTurn}},
		change{key: "other-session", state: stream{Cursor: codex.Cursor{Session: "different"}}, messages: []codex.MessageTiming{otherSession}})
	f := Filter{Group: "route", Client: "codex", Provider: a.Provider, Connection: a.Connection, Session: a.Session, Project: a.Project}
	r := queryModels(t, db, f)
	if len(r.Models) != 1 || r.Totals.Count != 1 || r.Totals.Output != 30 {
		t.Fatalf("replayed timing multiplied token usage %+v", r.Totals)
	}
	m := r.Models[0]
	if m.Codex == nil || m.Codex.Messages != 3 || m.OpenCode != nil || m.TimingStatus != "partial_timing" {
		t.Fatalf("unexpected Codex timing %+v", m)
	}
	expectRate(t, m.Codex.All, Speed{Samples: 2, Tokens: 50, Millis: 3000, TPS: 50.0 / 3, Percentiles: Percentiles{11, 15, 19}})
	expectRate(t, m.Codex.Commentary, Speed{Samples: 1, Tokens: 10, Millis: 1000, TPS: 10, Percentiles: Percentiles{10, 10, 10}})
	expectRate(t, m.Codex.Final, Speed{Samples: 1, Tokens: 40, Millis: 2000, TPS: 20, Percentiles: Percentiles{20, 20, 20}})

	// A non-winning copy must not silently change which turn gets the speed.
	otherTurn := a
	otherTurn.Turn = "orphan"
	save(t, db, change{key: "zzz", state: state, events: []meter.Event{otherTurn}})
	if got := queryModels(t, db, f); len(got.Models) != 1 || got.Models[0].Codex != nil {
		t.Fatalf("conflicting response turns attributed timing %+v", got.Models)
	}
	save(t, db, change{key: "zzz", replace: true})

	otherProject := a
	otherProject.ID, otherProject.Project = "other-project", "different"
	save(t, db, change{key: "stream", state: state, events: []meter.Event{otherProject}})
	if got := queryModels(t, db, f); len(got.Models) != 1 || got.Totals.Count != 1 || got.Models[0].Codex != nil {
		t.Fatalf("project filter hid contrary evidence about the same turn %+v", got.Models)
	}
	f.Project = ""
	if got := queryModels(t, db, f); len(got.Models) != 1 || got.Totals.Count != 2 || got.Models[0].Codex == nil {
		t.Fatalf("same-route requests disrupted turn timing %+v", got.Models)
	}
	mismatch := a
	mismatch.ID, mismatch.Model, mismatch.At = "other-model", "gpt-5.4", instant.Add(-time.Second)
	save(t, db, change{key: "stream", state: state, events: []meter.Event{mismatch}})
	if got := queryModels(t, db, f); len(got.Models) != 1 || got.Totals.Count != 2 || got.Models[0].Codex != nil {
		t.Fatalf("ambiguous turn leaked timing into requested period %+v", got.Models)
	}
}

func TestModelsReindexAndIncrementalTiming(t *testing.T) {
	db := database(t)
	v := file{client: "codex", key: "fixture", profile: "default", path: filepath.Join(t.TempDir(), "sample.jsonl")}
	const initial = `{"type":"session_meta","payload":{"id":"s-private","model_provider":"openai"}}
{"type":"turn_context","payload":{"turn_id":"t-private","model":"gpt-5.5"}}
{"timestamp":"2026-01-06T14:00:00Z","type":"token_usage_record","payload":{"response_id":"r-private","model":"gpt-5.5","turn_id":"t-private","usage":{"input_tokens":100,"cached_input_tokens":70,"output_tokens":45,"total_tokens":145}}}
`
	const msg = `{"timestamp":"2026-01-06T14:00:05Z","type":"event_msg","payload":{"type":"item_completed","turn_id":"t-private","item":{"type":"AgentMessage","id":"m-private","phase":"final_answer","content":"text-private"},"started_at_ms":1000,"completed_at_ms":3000,"content_token_count":40}}
`
	read := func(prev stream, replace bool) stream {
		t.Helper()
		ch, err := readChange(t.Context(), v, prev, nil)
		if err != nil || ch == nil || ch.replace != replace || !ch.state.TimingRead {
			t.Fatalf("invalid update: %+v %v", ch, err)
		}
		save(t, db, *ch)
		b, err := json.Marshal(ch.state)
		var next stream
		if err != nil || strings.Contains(string(b), "-private") || json.Unmarshal(b, &next) != nil {
			t.Fatalf("bad cursor: %s %v", b, err)
		}
		return next
	}
	writeProfileFixture(t, v.path, initial)
	first := read(stream{}, true)
	before := queryModels(t, db, Filter{})
	if len(before.Models) != 1 || before.Totals.Total != 145 || before.Models[0].Codex != nil {
		t.Fatal(before.Models)
	}
	writeProfileFixture(t, v.path, initial+msg+msg)
	next := read(first, false)
	check := func() {
		t.Helper()
		got := queryModels(t, db, Filter{})
		if !reflect.DeepEqual(got.Totals, before.Totals) || len(got.Models) != 1 || got.Models[0].Codex == nil {
			t.Fatal(got.Models)
		}
		expectRate(t, got.Models[0].Codex.Final, Speed{Samples: 1, Tokens: 40, Millis: 2000, TPS: 20, Percentiles: Percentiles{20, 20, 20}})
	}
	check()
	next.TimingRead = false
	upgraded := read(next, true)
	check()
	if ch, err := readChange(t.Context(), v, upgraded, nil); err != nil || ch != nil {
		t.Fatal("repeated full scan", err)
	}
	if _, err := db.db.Exec("DROP TABLE request_times; DROP TABLE message_times"); err != nil {
		t.Fatal(err)
	}
	old := queryModels(t, db, Filter{})
	if len(old.Models) != 1 || old.Models[0].TimingStatus != "index_upgrade_required" || !reflect.DeepEqual(old.Totals, before.Totals) {
		t.Fatal(old.Models)
	}
}

func TestModelDefaultRangeCanBeQueriedAgain(t *testing.T) {
	db := database(t)
	save(t, db, change{key: "sample", events: []meter.Event{event("a", 1, 0)}})
	now := time.Date(2026, 2, 7, 12, 0, 0, 123456789, time.Local)
	r, err := db.Query(t.Context(), Request{Command: "models", Now: now})
	if err != nil || r.Filter.Group != "model" || !r.Filter.From.Equal(time.Date(2026, 2, 1, 0, 0, 0, 0, time.Local)) || !r.Filter.Until.Equal(now.Truncate(time.Millisecond)) {
		t.Fatal(r.Filter, err)
	}
	until := time.Date(2026, 2, 8, 0, 0, 0, 0, time.Local)
	r, err = db.Query(t.Context(), Request{Command: "models", Now: now, Filter: Filter{Until: &until}})
	if err != nil || !r.Filter.From.Equal(until.AddDate(0, 0, -7)) {
		t.Fatal(r.Filter, err)
	}
}
