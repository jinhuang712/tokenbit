package index

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jinhuang712/tokenbit/src/codex"
	"github.com/jinhuang712/tokenbit/src/meter"
)

// codexLog is the sample of 41103 tokens, as another session. A clock that ran
// wild puts its last request into the year 10000, which nothing can write down.
func codexLog(t *testing.T, session string, wild bool) string {
	t.Helper()
	data, err := os.ReadFile("../testdata/codex/sessions/sample.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	text := strings.Replace(string(data), `"id":"example"`, `"id":"`+session+`"`, 1)
	if wild {
		text = strings.Replace(text, "2026-01-01T12:00:03Z", "9999-12-31T23:30:00-01:00", 1)
	}
	return text
}

const codexLogTokens = 41103

// observing runs Observe until the test ends, and has it scan on demand.
func observing(t *testing.T, db *Store, roots []Root) (scan func() Report) {
	t.Helper()
	ctx, stop := context.WithCancel(t.Context())
	refresh, ended := make(chan chan struct{}), make(chan error, 1)
	go func() { ended <- db.Observe(ctx, roots, nil, refresh, nil) }()
	t.Cleanup(func() {
		stop()
		if err := <-ended; !errors.Is(err, context.Canceled) {
			t.Error("the observer ended by itself:", err)
		}
	})
	return func() Report {
		t.Helper()
		done := make(chan struct{})
		for _, step := range []func() bool{
			func() bool {
				select {
				case refresh <- done:
					return true
				case <-time.After(10 * time.Second):
					return false
				case err := <-ended:
					ended <- err
					t.Fatal("the observer stopped:", err)
					return false
				}
			},
			func() bool {
				select {
				case <-done:
					return true
				case <-time.After(10 * time.Second):
					return false
				}
			},
		} {
			if !step() {
				t.Fatal("no scan within ten seconds")
			}
		}
		r, err := db.Query(t.Context(), Request{Command: "usage", Group: "session"})
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
}

// One log with something impossible in it costs that log, and nothing else.
func TestAnInvalidSourceLeavesTheOthersAlone(t *testing.T) {
	db, home := database(t), t.TempDir()
	good, bad := filepath.Join(home, "codex", "sessions", "good.jsonl"), filepath.Join(home, "codex", "sessions", "bad.jsonl")
	writeProfileFixture(t, good, codexLog(t, "good", false))
	writeProfileFixture(t, bad, codexLog(t, "bad", true))
	writeProfileFixture(t, filepath.Join(home, "claude", "one.jsonl"), `{"type":"assistant","timestamp":"2026-01-01T12:00:00Z","sessionId":"s","uuid":"u","message":{"id":"m","role":"assistant","model":"claude-opus-5-5","usage":{"input_tokens":70,"output_tokens":7}}}`+"\n")
	scan := observing(t, db, []Root{{"codex", filepath.Join(home, "codex")}, {"claude", filepath.Join(home, "claude")}})

	r := scan()
	if len(r.Sessions) != 2 || r.Totals.Total != codexLogTokens+77 {
		t.Fatalf("%d tokens in %+v", r.Totals.Total, r.Sessions)
	}
	source := r.Sources[0]
	if source.Client != "codex" || source.Errors["invalid_batch"] != 1 || source.Failed != 1 || source.Status != "restricted" || r.MetricState != "partial" {
		t.Errorf("nothing tells of the log that was left out: %+v", source)
	}
	if other := r.Sources[1]; len(other.Errors) != 0 || other.Status != "ready" {
		t.Errorf("it is held against another source: %+v", other)
	}

	// Both logs go on: the good one is counted, and the bad one once it is mended.
	writeProfileFixture(t, bad, codexLog(t, "bad", false))
	if r = scan(); r.Totals.Total != 2*codexLogTokens+77 || len(r.Sources[0].Errors) != 0 || r.Sources[0].Status != "ready" {
		t.Fatalf("%d tokens, %+v", r.Totals.Total, r.Sources[0])
	}
	// What was read before stays when the log goes bad later.
	writeProfileFixture(t, good, codexLog(t, "good", true))
	if r = scan(); r.Totals.Total != 2*codexLogTokens+77 || r.Sources[0].Errors["invalid_batch"] != 1 {
		t.Fatalf("%d tokens, %+v", r.Totals.Total, r.Sources[0])
	}
}

// claudeLog has replies of so many input tokens, at times as a log writes them.
func claudeLog(at string, tokens ...int64) string {
	var log strings.Builder
	for i, n := range tokens {
		fmt.Fprintf(&log, `{"type":"assistant","timestamp":%q,"sessionId":"s","uuid":"u%d","message":{"id":"m%d","role":"assistant","model":"claude-opus-5-5","usage":{"input_tokens":%d,"output_tokens":7}}}`+"\n", at, i, i, n)
	}
	return log.String()
}

// Counters near the end of what 64 bits hold would fail the sum of every query
// from then on, if a single one of them came in.
func TestAbsurdCountersDoNotReachTheIndex(t *testing.T) {
	const absurd = 5_000_000_000_000_000_000
	db, home := database(t), t.TempDir()
	bad := filepath.Join(home, "claude", "bad.jsonl")
	writeProfileFixture(t, bad, claudeLog("2026-01-01T12:00:00Z", absurd, absurd, absurd))
	writeProfileFixture(t, filepath.Join(home, "claude", "good.jsonl"), strings.ReplaceAll(claudeLog("2026-01-01T12:00:00Z", 70), `"m0"`, `"good"`))
	writeProfileFixture(t, filepath.Join(home, "codex", "sessions", "good.jsonl"), codexLog(t, "good", false))
	scan := observing(t, db, []Root{{"claude", filepath.Join(home, "claude")}, {"codex", filepath.Join(home, "codex")}})
	r := scan()
	if r.Totals.Total != codexLogTokens+77 || r.Sources[0].Errors["invalid_batch"] != 1 || r.Sources[0].Failed != 1 || len(r.Sources[1].Errors) != 0 {
		t.Fatalf("%d tokens, %+v", r.Totals.Total, r.Sources)
	}
	for _, command := range []string{"usage", "models", "report", "economics", "discover", "windows", "status"} {
		from, until := instant.AddDate(0, 0, -3), instant.AddDate(0, 0, 3)
		q := Request{Command: command, Desktop: true, Now: until}
		q.From, q.Until = &from, &until
		if _, err := db.Query(t.Context(), q); err != nil {
			t.Errorf("%s fails: %v", command, err)
		}
	}
	// The observer goes on, and takes the log once its figures are possible.
	writeProfileFixture(t, bad, claudeLog("2026-01-01T12:00:00Z", 1, 2, 3))
	if r = scan(); r.Totals.Total != codexLogTokens+77+27 || len(r.Sources[0].Errors) != 0 {
		t.Fatalf("%d tokens, %+v", r.Totals.Total, r.Sources[0])
	}
}

// The largest figures that are taken add up, whatever the price.
func TestTheLargestFiguresAddUp(t *testing.T) {
	db := database(t)
	var events []meter.Event
	for i := range 2000 {
		e := event(fmt.Sprint("e", i), maxEventTokens, maxEventTokens)
		e.Model, e.OutputMS, e.ReportedUSD = "unit", maxEventMillis, new(maxReportedUSD)
		events = append(events, e)
	}
	price := meter.Price{Model: "unit", From: instant.AddDate(-1, 0, 0), Until: instant.AddDate(1, 0, 0), Input: 1e7, Output: 1e7, Read: 1e7}
	if err := db.commit(t.Context(), []change{{key: "f", events: events}}, Status{}, meter.Preferences{Prices: []meter.Price{price}}, true); err != nil {
		t.Fatal(err)
	}
	if r := read(t, db, Filter{Group: "model"}); r.Totals.Total != 2000*maxEventTokens || r.Totals.Priced != 0 {
		t.Fatalf("%+v", r.Totals)
	}
}

// A zone a whole day away can be read, but not written. The readers here give
// every time in UTC, so that a log with such a zone is counted like any other.
func TestAnOddZoneInALogIsCounted(t *testing.T) {
	db, home := database(t), t.TempDir()
	writeProfileFixture(t, filepath.Join(home, "claude", "odd.jsonl"), claudeLog("2026-01-02T12:00:00+24:00", 1, 2))
	writeProfileFixture(t, filepath.Join(home, "codex", "sessions", "odd.jsonl"), strings.Replace(codexLog(t, "odd", false), "2026-01-01T12:00:03Z", "2026-01-02T12:00:03+24:00", 1))
	writeProfileFixture(t, filepath.Join(home, "codex", "sessions", "good.jsonl"), codexLog(t, "good", false))
	r := observing(t, db, []Root{{"claude", filepath.Join(home, "claude")}, {"codex", filepath.Join(home, "codex")}})()
	if r.Totals.Total != 2*codexLogTokens+17 || len(r.Sources[0].Errors) != 0 || len(r.Sources[1].Errors) != 0 {
		t.Fatalf("%d tokens, %+v", r.Totals.Total, r.Sources)
	}
}

// An adapter can hand the zone on. That costs its own batch, while the observer
// goes on and commits what the others have.
func TestAnImpossibleZoneLeavesTheOthersAlone(t *testing.T) {
	db, home := database(t), t.TempDir()
	writeProfileFixture(t, filepath.Join(home, "claude", "bad.jsonl"), claudeLog("2026-01-01T12:00:00Z", 1, 2))
	writeProfileFixture(t, filepath.Join(home, "codex", "sessions", "good.jsonl"), codexLog(t, "good", false))
	a, err := db.loadScanner(t.Context(), func() {})
	if err != nil {
		t.Fatal(err)
	}
	zone, refusal := time.FixedZone("", 24*60*60), error(nil)
	a.decode = func(ctx context.Context, v file, prev stream, parents func(string) map[string]bool) (*change, error) {
		ch, err := readChange(ctx, v, prev, parents)
		if ch != nil && v.client == "claude" {
			ch.events[1].At = ch.events[1].At.In(zone)
			refusal = ch.validate()
		}
		return ch, err
	}
	o := &observer{store: db, roots: []Root{{"claude", filepath.Join(home, "claude")}, {"codex", filepath.Join(home, "codex")}}, scanner: a}
	total := func() Report {
		t.Helper()
		if err := o.rescan(t.Context()); err != nil { // what Observe does at its start and again and again
			t.Fatal("the observer stops:", err)
		}
		return read(t, db, Filter{})
	}
	r := total()
	if r.Totals.Total != codexLogTokens || r.Sources[0].Errors["invalid_batch"] != 1 || len(r.Sources[1].Errors) != 0 || r.Sources[1].Status != "ready" {
		t.Fatalf("%d tokens, %+v", r.Totals.Total, r.Sources)
	}
	if !errors.Is(refusal, ErrInvalidBatch) || !errors.Is(refusal, ErrInvalidEvent) {
		t.Error("the batch was refused for something else:", refusal)
	}
	zone = time.FixedZone("", 24*60*60-1)
	writeProfileFixture(t, filepath.Join(home, "claude", "bad.jsonl"), claudeLog("2026-01-01T12:00:00Z", 1, 2, 3))
	if r = total(); r.Totals.Total != codexLogTokens+27 || len(r.Sources[0].Errors) != 0 {
		t.Fatalf("%d tokens, %+v", r.Totals.Total, r.Sources[0])
	}
}

// Whatever time a stream comes to hold, a wild one is found before the write.
func TestEveryTimeOfAStreamIsChecked(t *testing.T) {
	at := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	full := func() *stream {
		return &stream{
			Rejections: []meter.LimitRejection{{AsOf: at, Reset: at}},
			Cursor:     codex.Cursor{LastActivity: at, Context: &codex.ContextSample{At: at}, Limits: &codex.Limits{AsOf: at}},
		}
	}
	// times finds every field that holds one, and fails for a kind it does not know.
	var times func(v reflect.Value, path string) map[string]reflect.Value
	times = func(v reflect.Value, path string) map[string]reflect.Value {
		out := map[string]reflect.Value{}
		switch {
		case v.Type() == reflect.TypeFor[time.Time]():
			out[path] = v
		case v.Kind() == reflect.Pointer && !v.IsNil():
			return times(v.Elem(), path)
		case v.Kind() == reflect.Slice && v.Len() > 0:
			return times(v.Index(0), path)
		case v.Kind() == reflect.Struct:
			for i := range v.NumField() {
				if field := v.Type().Field(i); field.Tag.Get("json") != "-" {
					maps.Copy(out, times(v.Field(i), path+"."+field.Name))
				}
			}
		}
		return out
	}
	names := slices.Sorted(maps.Keys(times(reflect.ValueOf(full()), "")))
	if len(names) != 5 {
		t.Fatal("the stream holds other times than this test fills in:", names)
	}
	if !full().storable() {
		t.Fatal("ordinary times are refused")
	}
	for _, name := range names {
		for _, wild := range []time.Time{at.AddDate(9000, 0, 0), at.In(time.FixedZone("", 24*60*60))} {
			st := full()
			times(reflect.ValueOf(st), "")[name].Set(reflect.ValueOf(wild))
			if _, err := json.Marshal(st); err == nil || st.storable() {
				t.Errorf("%s: %v is taken", name, wild)
			}
		}
	}
}

// A laptop that was closed in the middle of a reply is no reason to refuse the
// log. Only the time that the reply took is not known.
func TestAPauseCostsOnlyTheDuration(t *testing.T) {
	ch := change{
		key:    "f",
		events: []meter.Event{event("short", 10, 0), event("asleep", 10, 0)},
		messages: []codex.MessageTiming{
			{ID: "a", Tokens: 5, DurationMS: 100}, {ID: "b", Tokens: 5, DurationMS: maxEventMillis + 1}, {ID: "c", Tokens: maxEventTokens + 1, DurationMS: 100},
		},
	}
	for i, ms := range []int64{4000, maxEventMillis + 1} {
		ch.events[i].Client, ch.events[i].OutputMS, ch.events[i].ElapsedMS, ch.events[i].ToFirstMS = "opencode", ms, ms, new(int64(1000))
	}
	if err := ch.validate(); !errors.Is(err, ErrInvalidBatch) || !errors.Is(err, ErrInvalidEvent) {
		t.Error("an adapter can say that a reply took days:", err)
	}
	ch.forgetPauses()
	if a, b := ch.events[0], ch.events[1]; a.OutputMS != 4000 || a.ElapsedMS != 4000 || a.ToFirstMS == nil || b.OutputMS != 0 || b.ElapsedMS != 0 || b.ToFirstMS != nil {
		t.Errorf("%+v %+v", a, b)
	}
	for i, want := range []int64{100, 0, 0} {
		if m := ch.messages[i]; m.DurationMS != want || (m.Tokens != 0) != (want != 0) {
			t.Errorf("%+v", m)
		}
	}
	db := database(t)
	save(t, db, ch)
	if got := read(t, db, Filter{}).Totals; got.Count != 2 || got.Total != 20 {
		t.Error("the tokens went with it", got)
	}

	// The rows of one reply of Claude can be read days apart.
	from := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	path := filepath.Join(t.TempDir(), "one.jsonl")
	row := func(at time.Time, uuid string, output int) string {
		return fmt.Sprintf(`{"type":"assistant","timestamp":%q,"sessionId":"s","uuid":%q,"thinkingDurationMs":2000,"message":{"id":"m","role":"assistant","model":"claude-opus-5-5","content":[{"type":"thinking"}],"usage":{"input_tokens":70,"output_tokens":%d}}}`+"\n", at.Format(time.RFC3339), uuid, output)
	}
	v, prev := file{path: path, key: "claude", client: "claude"}, stream{}
	for i, log := range []string{row(from, "u1", 1), row(from, "u1", 1) + row(from.AddDate(0, 0, 3), "u2", 9)} {
		writeProfileFixture(t, path, log)
		ch, err := readChange(t.Context(), v, prev, nil)
		if err != nil || ch == nil || i > 0 && ch.replace {
			t.Fatal(i, ch, err)
		}
		save(t, db, *ch)
		prev = ch.state
	}
	// Nor does it cost the log when both are there from the start.
	if ch, err := readChange(t.Context(), v, stream{}, nil); err != nil || ch.validate() != nil || len(ch.events) != 1 || ch.events[0].OutputMS != 0 {
		t.Errorf("%+v %v", ch, err)
	}
	var longest sql.NullInt64
	if err := db.db.QueryRowContext(t.Context(), "SELECT max(ms) FROM output_times").Scan(&longest); err != nil || longest.Int64 > maxEventMillis {
		t.Error(longest, err)
	}
	if got := read(t, db, Filter{Client: "claude"}).Totals; got.Output != 9 || got.Count != 1 {
		t.Error(got)
	}
}

// One wild cost or token row in a whole-database source costs only that field
// or row, leaving every valid request beside it intact and reporting each gap.
func TestSanitizeBuiltInPreservesOpenCodeDatabase(t *testing.T) {
	for _, client := range []string{"opencode", "antigravity-cli"} {
		good := event("ok", 100, 20)
		good.Client = client
		badCost := event("cost", 50, 10)
		badCost.Client, badCost.ReportedUSD = client, new(2_000_000.0)
		badTokens := event("huge", maxEventTokens+1, 0)
		badTokens.Client = client
		ch := change{key: client + ".db", state: stream{Client: client}, events: []meter.Event{good, badCost, badTokens}}
		ch.sanitizeBuiltIn(client, &ch.state)
		if err := ch.validate(); err != nil {
			t.Fatalf("%s still invalid after sanitize: %v", client, err)
		}
		if len(ch.events) != 2 || ch.events[1].ReportedUSD != nil {
			t.Fatalf("%s unexpected sanitized events: %+v", client, ch.events)
		}
		db := database(t)
		save(t, db, ch)
		got := read(t, db, Filter{Client: client})
		if got.Totals.Count != 2 || got.Totals.Total != 150 {
			t.Fatalf("%s unexpected totals: %+v", client, got.Totals)
		}
		if got.MetricState != "partial" || got.Coverage.Gaps != 2 ||
			got.Coverage.Reasons["reported_cost_out_of_range"] != 1 || got.Coverage.Reasons["tokens_out_of_range"] != 1 {
			t.Fatalf("%s missing gap coverage: state=%s cov=%+v", client, got.MetricState, got.Coverage)
		}
	}
}

// What an adapter read is no file, so that no scan can miss it.
func TestStreamsOfAdaptersAreNotMissing(t *testing.T) {
	a := &scanner{
		states: map[string]stream{"gone": {Client: "codex", Profile: "p"}, "remote": {Client: "ext.acme.app", Profile: "p"}, "legacy": {Client: "ext.acme.app"}},
		status: Status{Sources: []Source{{Client: "codex", Profile: "p", Status: "ready"}, {Client: "ext.acme.app", Profile: "p", Status: "ready"}, {Client: "ext.acme.app", Status: "ready"}}},
	}
	a.countMissingStreams(map[string]bool{})
	if got := a.status.Sources; got[0].Missing != 1 || got[1].Missing != 1 || got[2].Missing != 0 {
		// Both sources of the profile name the log of Codex that is gone, as ever.
		t.Fatalf("%+v", got)
	}
}

func TestARefusedLogIsNotReadAgainUntilItChanges(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "sessions", "bad.jsonl")
	writeProfileFixture(t, path, codexLog(t, "bad", true))
	v := file{path: path, key: "k", client: "codex"}
	a := &scanner{store: database(t)}
	if ch, err := a.read(t.Context(), v, stream{}, nil); ch != nil || !errors.Is(err, ErrInvalidBatch) || !errors.Is(err, ErrInvalidEvent) {
		t.Fatal(ch, err)
	}
	ended, stop := context.WithCancel(t.Context())
	stop() // whoever reads the log now fails with this instead
	if _, err := a.read(ended, v, stream{}, nil); !errors.Is(err, ErrInvalidBatch) {
		t.Fatal("the log was read again:", err)
	}
	writeProfileFixture(t, path, codexLog(t, "mended", false))
	if ch, err := a.read(t.Context(), v, stream{}, nil); err != nil || ch == nil || len(a.refused) != 0 {
		t.Fatal(ch, err)
	}
}

// A commit by itself takes all or nothing, and says whose fault it was.
func TestInvalidDataIsToldFromAFailure(t *testing.T) {
	db := database(t)
	wild := instant.AddDate(9000, 0, 0)
	for name, spoil := range map[string]func(*change){
		"no identity":             func(ch *change) { ch.events[1].ID = "" },
		"an unknown client":       func(ch *change) { ch.events[1].Client = "bogus" },
		"wrong totals":            func(ch *change) { ch.events[1].Total++ },
		"a wild clock":            func(ch *change) { ch.events[1].Revised = wild },
		"a wild zone":             func(ch *change) { ch.events[1].At = instant.In(time.FixedZone("", 24*60*60)) },
		"an endless cost":         func(ch *change) { ch.events[1].ReportedUSD = new(math.Inf(1)) },
		"no cost at all":          func(ch *change) { ch.events[1].ReportedUSD = new(math.NaN()) },
		"an absurd cost":          func(ch *change) { ch.events[1].ReportedUSD = new(maxReportedUSD + 1) },
		"a cost below zero":       func(ch *change) { ch.events[1].ReportedUSD = new(-1.0) },
		"absurd counters":         func(ch *change) { ch.events[1] = event("b", maxEventTokens+1, 0) },
		"absurd in parts":         func(ch *change) { ch.events[1].Output, ch.events[1].Total = maxEventTokens, maxEventTokens+10 },
		"an absurd write":         func(ch *change) { ch.events[1].WriteHour = maxEventTokens + 1 },
		"activity with raw total": func(ch *change) { ch.events[1] = event("b", 5e18, 0); ch.events[1].NoUsage = true },
		"a reply of days":         func(ch *change) { ch.events[1].OutputMS = maxEventMillis + 1 },
		"a wait of days":          func(ch *change) { ch.events[1].ElapsedMS = maxEventMillis + 1 },
		"a start days late":       func(ch *change) { ch.events[1].ToFirstMS = new(int64(maxEventMillis + 1)) },
		"a time below zero":       func(ch *change) { ch.events[1].OutputMS = -1 },
		"a wild cursor":           func(ch *change) { ch.state.Cursor.Context = &codex.ContextSample{At: wild} },
		"a wild refusal":          func(ch *change) { ch.state.Rejections = []meter.LimitRejection{{Reset: wild}} },
	} {
		ch := change{key: "bad", events: []meter.Event{event("a", 10, 0), event("b", 10, 0)}}
		spoil(&ch)
		err := db.commit(t.Context(), []change{{key: "good", events: []meter.Event{event("c", 5, 0)}}, ch}, Status{}, meter.Preferences{}, false)
		if !errors.Is(err, ErrInvalidBatch) {
			t.Errorf("%s: %v", name, err)
		}
		if ofState := name == "a wild cursor" || name == "a wild refusal"; errors.Is(err, ErrInvalidEvent) == ofState {
			t.Errorf("%s: %v", name, err)
		}
	}
	var facts int
	if err := db.db.QueryRowContext(t.Context(), "SELECT count(*) FROM facts").Scan(&facts); err != nil || facts != 0 {
		t.Fatal("a refused commit left something behind", facts, err)
	}
	// A reading of a quota with a wild clock is passed over, as every invalid one.
	used := 5.0
	save(t, db, change{key: "w", windows: []meter.Sample{{Client: "claude", Subscription: "claude", Account: "a", Pool: "claude", Minutes: 300, AsOf: wild, Used: &used}}})
	// The index itself failing is another matter.
	ended, stop := context.WithCancel(t.Context())
	stop()
	if err := db.commit(ended, nil, Status{}, meter.Preferences{}, false); err == nil || errors.Is(err, ErrInvalidBatch) {
		t.Error(err)
	}
}

// Nothing is read of a client that only an adapter knows, even when its folder
// holds what looks like the log of another.
func TestOnlyBuiltInClientsAreReadHere(t *testing.T) {
	dir := t.TempDir()
	log := `{"sessionId":"s","messages":[{"id":"m","type":"gemini","timestamp":"2026-01-01T12:00:00Z","tokens":{"input":5,"output":5}}]}`
	path := filepath.Join(dir, "chats", "session-1.json")
	writeProfileFixture(t, path, log)
	writeProfileFixture(t, filepath.Join(dir, "one.jsonl"), codexLog(t, "one", false))
	writeProfileFixture(t, filepath.Join(dir, "opencode.db"), "")
	for _, client := range []string{"ext.acme.app", "bogus", ""} {
		for _, name := range []string{"session-1.json", "one.jsonl", "opencode.db", "anything"} {
			if match := matchSourceFile(client, path, name); match.ok || match.db {
				t.Errorf("%q takes %s for a log", client, name)
			}
		}
		if files, src := inventory(profileRoot{Root: Root{client, dir}, id: "p"}); len(files) != 0 || src.Status != "not_found" || src.Failed != 0 {
			t.Errorf("%q: %+v %+v", client, files, src)
		}
		if ch, err := readChange(t.Context(), file{path: path, key: "k", client: client}, stream{}, nil); ch != nil || !errors.Is(err, errUnsupportedClient) || classifyReadError(file{}, err) != "unsupported_client" {
			t.Errorf("%q: %+v %v", client, ch, err)
		}
		cr := &changeReader{file: file{path: path, client: client}, ch: &change{}}
		if err := cr.decodeStream(t.Context(), 0, strings.NewReader(log)); !errors.Is(err, errUnsupportedClient) || len(cr.ch.events) != 0 {
			t.Errorf("%q went to another reader: %v", client, err)
		}
		if b, err := cr.readBatch(t.Context(), 0, strings.NewReader(log)); !errors.Is(err, errUnsupportedClient) || len(b.Events) != 0 {
			t.Errorf("%q went to another reader: %v", client, err)
		}
	}
	if ch, err := readChange(t.Context(), file{path: path, key: "k", client: "gemini"}, stream{}, nil); err != nil || len(ch.events) != 1 {
		t.Fatal("Gemini is no longer read", ch, err)
	}
	// The folder can be named in the settings all the same, and disturbs nobody.
	db := database(t)
	profileConfig(t, db.dir, "ext.acme.app", dir, "work")
	a := scanner{store: db, states: map[string]stream{}, notify: func() {}}
	files := a.scan([]Root{{"codex", t.TempDir()}})
	if err := a.update(t.Context(), files, true); err != nil || a.status.ProfilesError || len(files) != 0 || len(a.status.Sources) != 2 || a.status.Sources[1].Client != "ext.acme.app" {
		t.Fatal(files, a.status, err)
	}
	for _, watched := range a.watchDirs {
		if strings.HasPrefix(watched, dir) {
			t.Error("it is watched for nothing:", watched)
		}
	}
}
