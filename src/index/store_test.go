package index

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jinhuang712/tokenbit/src/codex"
	"github.com/jinhuang712/tokenbit/src/meter"
)

var instant = time.Date(2026, 1, 6, 14, 0, 0, 0, time.UTC)

func database(t *testing.T) *Store {
	t.Helper()
	db, err := Open(t.TempDir(), true)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := db.Close(); err != nil {
			t.Error(err)
		}
	})
	return db
}
func event(id string, in, cache int64) meter.Event {
	return meter.Event{ID: id, At: instant, Client: "claude", Session: "s", Project: "project", Connection: "a", Model: "claude-opus-5-5", Tokens: codex.Tokens{Input: in, Cached: cache, Total: in}}
}
func save(t *testing.T, db *Store, c ...change) {
	t.Helper()
	if err := db.commit(t.Context(), c, Status{}, meter.Preferences{}, false); err != nil {
		t.Fatal(err)
	}
}
func read(t *testing.T, db *Store, f Filter) Report {
	t.Helper()
	r, err := db.Query(t.Context(), Request{Filter: f})
	if err != nil {
		t.Fatal(err)
	}
	return r
}
func TestReconciliationAcrossFilesAndRevisions(t *testing.T) {
	db := database(t)
	one, two, three := event("a", 100, 90), event("b", 10, 1), event("c", 100, 0)
	three.NoCache = true
	one.MirrorIDs = []string{"link"}
	copy := one
	copy.Client = "opencode"
	copy.ID = "x"
	copy.MirrorSession = "s"
	copy.Session = "mirror"
	copy.Connection = "claude-agent"
	save(t, db, change{key: "other", events: []meter.Event{copy}})
	save(t, db, change{key: "file", events: []meter.Event{one, two, three}})
	r := read(t, db, Filter{Session: "s"})
	if len(r.Events) != 3 || len(r.Events[0].Evidence) != 1 || r.Totals.Total != 210 || r.Totals.Denominator != 110 || *r.CacheHit != 91.0/110 || r.Totals.Priced != 2 {
		t.Fatalf("%+v", r)
	}
	if all := read(t, db, Filter{}); all.Totals.Total != 210 {
		t.Fatal("double charged mirror", all.Totals)
	}
	// A cross-day correction, followed by a later replay of the old source.
	updated := event("b", 20, 1)
	updated.At = instant.Add(24 * time.Hour)
	updated.Revised = updated.At
	save(t, db, change{key: "revision", events: []meter.Event{updated}}, change{key: "old", events: []meter.Event{two}})
	days := read(t, db, Filter{Group: "day"}).Groups
	if len(days) != 2 || days[0].Total != 20 || days[1].Total != 200 {
		t.Fatal(days)
	}
	points, err := db.Query(t.Context(), Request{Desktop: true, Now: updated.At})
	if err != nil || len(points.Days) != 2 || points.Days[0].Total != 200 || points.Days[1].Total != 20 {
		t.Fatal(err, points.Days)
	}
	save(t, db, change{key: "revision", replace: true})
	if read(t, db, Filter{}).Totals.Total != 210 {
		t.Fatal("copy was lost")
	}
}
func TestAtomicFailureAndResumedSplit(t *testing.T) {
	db := database(t)
	e := event("same", 100, 40)
	e.MirrorIDs = []string{"first"}
	e.Revised = instant
	save(t, db, change{key: "log", state: stream{Cursor: codex.Cursor{Offset: 100}}, events: []meter.Event{e}})
	partial := event("same", 20, 0)
	partial.NoCache = true
	partial.At = instant.Add(time.Hour)
	partial.MirrorIDs = []string{"second"}
	partial.Model = ""
	save(t, db, change{key: "log", state: stream{Cursor: codex.Cursor{Offset: 150}}, events: []meter.Event{partial}})
	got := read(t, db, Filter{Session: "s"})
	if len(got.Events) != 1 || len(got.Events[0].MirrorIDs) != 2 || got.Totals.Total != 100 || got.Events[0].Model != e.Model {
		t.Fatal(got.Events)
	}
	bad := change{key: "log", replace: true, state: stream{Cursor: codex.Cursor{Offset: 500}}, events: []meter.Event{event("new", 80, 1), {}}}
	if err := db.commit(t.Context(), []change{bad}, Status{}, meter.Preferences{}, false); err == nil {
		t.Fatal("expected rollback")
	}
	before, err := db.load(t.Context())
	if err != nil || before["log"].Cursor.Offset != 150 {
		t.Fatal(err, before)
	}
	after := read(t, db, Filter{})
	if after.Revision != got.Revision || after.Totals.Total != 100 {
		t.Fatal(after)
	}
	if db2, err := Open(db.dir, true); err == nil {
		db2.Close()
		t.Fatal("second writer opened")
	}
}
func TestHistoricalBindingAndWeekly(t *testing.T) {
	db := database(t)
	a, b := event("a", 100, 90), event("b", 100, 90)
	a.Client = "opencode"
	b.Client = "opencode"
	b.Connection = "b"
	prior := a
	prior.ID = "prior"
	prior.At = instant.AddDate(0, 0, -7)
	save(t, db, change{key: "s", events: []meter.Event{a, b, prior}})
	p := meter.Preferences{Bindings: []meter.Binding{
		{Client: "opencode", Connection: "a", From: instant, Subscription: "go", Kind: "included"},
		{Client: "opencode", Connection: "b", From: instant, Subscription: "api", Kind: "extra"},
	}, Payments: []meter.Payment{{Subscription: "go", Kind: "subscription", At: instant, Cents: 1750}}}
	if err := db.commit(t.Context(), nil, Status{}, p, true); err != nil {
		t.Fatal(err)
	}
	all := read(t, db, Filter{Group: "subscription"})
	if all.Totals.Total != 300 || len(all.Groups) != 3 || all.Totals.Unassigned != 1 || *all.Paid != 17.5 {
		t.Fatal(all)
	}
	until := instant.Add(time.Minute)
	f := Filter{From: &instant, Until: &until}
	r, err := db.Query(t.Context(), Request{Filter: f, Command: "report"})
	if err != nil || len(r.Weekly.Findings) != 1 || r.Weekly.Findings[0].Reason != "volume" || r.Weekly.Baseline.Count != 1 || r.Totals.Count != 2 {
		t.Fatal(err, r.Weekly)
	}
	if read(t, db, r.Weekly.Previous).Totals.Total != r.Weekly.Baseline.Total {
		t.Fatal("cannot reproduce")
	}
}
func TestConcurrentReadersSeeOneCommit(t *testing.T) {
	db := database(t)
	save(t, db, change{key: "stream", events: []meter.Event{event("a", 1, 1)}})
	var wg sync.WaitGroup
	for range 20 {
		wg.Go(func() {
			ro, err := Open(db.dir, false)
			if err != nil {
				t.Error(err)
				return
			}
			defer ro.Close()
			for range 3 {
				r, e := ro.Query(t.Context(), Request{Filter: Filter{Session: "s", Group: "session"}})
				if e != nil || len(r.Events) != 1 || r.Events[0].Total != r.Totals.Total || r.Revision != r.Totals.Total {
					t.Errorf("snapshot mismatch %v rev %d, total %d", e, r.Revision, r.Totals.Total)
					return
				}
			}
		})
	}
	for i := int64(2); i <= 12; i++ {
		save(t, db, change{key: "stream", replace: true, events: []meter.Event{event("a", i, 1)}})
	}
	wg.Wait()
}
func TestIncrementalArchiveReplaceAndRestart(t *testing.T) {
	db := database(t)
	ctx := t.Context()
	dir := t.TempDir()
	root := Root{"codex", dir}
	session := filepath.Join(dir, "sessions")
	if err := os.Mkdir(session, 0700); err != nil {
		t.Fatal(err)
	}
	a := scanner{store: db, states: map[string]stream{}, notify: func() {}}
	run := func() {
		t.Helper()
		if err := a.update(ctx, a.scan([]Root{root}), true); err != nil {
			t.Fatal(err)
		}
	}
	bytes, err := os.ReadFile("../testdata/codex/sessions/sample.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(session, "row.jsonl")
	write := func(name string, data []byte) {
		if err := os.WriteFile(name, data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	write(path, bytes[:len(bytes)-2])
	run()
	if r := read(t, db, Filter{}); r.Totals.Total != 19448 || r.Coverage.Partial != 1 {
		t.Fatal(r)
	}
	write(path, bytes)
	run()
	run()
	if r := read(t, db, Filter{}); r.Totals.Total != 41103 || r.Coverage.Partial != 0 {
		t.Fatal(r)
	}
	next := filepath.Join(session, "other.jsonl")
	write(next, bytes)
	run()
	if read(t, db, Filter{}).Totals.Total != 41103 {
		t.Fatal("duplicate archive")
	}
	newText := strings.Replace(string(bytes), `"id":"example"`, `"id":"changed"`, 1)
	replacement := filepath.Join(dir, "replacement")
	write(replacement, []byte(newText))
	if err := os.Rename(replacement, path); err != nil {
		t.Fatal(err)
	}
	a.states, err = db.load(ctx)
	if err != nil {
		t.Fatal(err)
	}
	run()
	if r := read(t, db, Filter{}); r.Totals.Total != 82206 {
		t.Fatal(r)
	}
	if _, err = db.Query(ctx, Request{Filter: Filter{Session: "none"}}); !errors.Is(err, ErrSession) {
		t.Fatal(err)
	}
}
func TestWindowOneShotAndReplay(t *testing.T) {
	db := database(t)
	ctx := context.Background()
	now := time.Now().UTC()
	var samples []meter.Sample
	for i := range 3 {
		u := 76.0 + 6*float64(i)
		samples = append(samples, meter.Sample{Client: "codex", Pool: "p", Account: "a", Subscription: "chatgpt", AsOf: now.Add(time.Duration(i-2) * 30 * time.Minute), Minutes: 300, Reset: now.Add(130 * time.Minute), Used: &u, Fixed: true})
	}
	save(t, db, change{key: "w", windows: samples}, change{key: "copy", windows: samples})
	r, err := db.Query(ctx, Request{Command: "windows", Now: now.Add(time.Second)})
	if err != nil || len(r.Windows) != 1 || !r.Windows[0].Alert {
		t.Fatal(err, r.Windows)
	}
	for i := range 2 {
		ok, err := db.Claim(ctx, r.Windows[0], "alert")
		if err != nil || ok != (i == 0) {
			t.Fatal(err, ok)
		}
	}
	again, err := db.Query(ctx, Request{Command: "windows", Now: now.Add(time.Minute)})
	if err != nil || again.Windows[0].Alert || !again.Windows[0].Muted {
		t.Fatal(err, again.Windows)
	}
}
func TestGeminiInterruptedReplacement(t *testing.T) {
	path := filepath.Join(t.TempDir(), "session-file.json")
	v := file{key: "file", client: "gemini", path: path}
	if err := os.WriteFile(path, []byte(`{"sessionId":"one","messages":[`), 0600); err != nil {
		t.Fatal(err)
	}
	if ch, err := readChange(t.Context(), v, stream{Client: "gemini"}, nil); err == nil || ch != nil {
		t.Fatal("partial erased history")
	}
}
func TestGaugeOriginAndFuture(t *testing.T) {
	db := database(t)
	ctx := t.Context()
	now := time.Now().UTC()
	makeGauge := func(m int, n float64) meter.Sample {
		return meter.Sample{Client: "codex", Subscription: "chatgpt", Pool: "p", Account: "a", Minutes: 300, Fixed: true, Used: &n, AsOf: now.Add(time.Duration(m) * time.Minute), Reset: now.Add(100 * time.Minute)}
	}
	settings := meter.Preferences{Windows: []meter.Sample{makeGauge(-10, 10), makeGauge(-5, 45)}}
	err := db.commit(ctx, []change{{key: "direct", windows: []meter.Sample{makeGauge(0, 80), makeGauge(10, 90)}}}, Status{}, settings, true)
	if err != nil {
		t.Fatal(err)
	}
	r, err := db.Query(ctx, Request{Command: "windows", Now: now.Add(time.Second)})
	if err != nil || len(r.Windows) != 1 || r.Windows[0].Origin != "codex_log" || r.Windows[0].Remaining == nil || *r.Windows[0].Remaining != 20 || r.Windows[0].Exhaust != nil {
		t.Fatal(err, r.Windows)
	}
}
func TestPartialWeeklyPriceAndActivity(t *testing.T) {
	db := database(t)
	a, b, other := event("new", 100, 13), event("old", 100, 13), event("activity", 0, 0)
	a.Model = "no_rate"
	b.At = instant.Add(-168 * time.Hour)
	other.NoUsage = true
	other.Project = "other"
	save(t, db, change{key: "sample", events: []meter.Event{a, b, other}})
	until := instant.Add(time.Minute)
	f := Filter{From: &instant, Until: &until}
	r, err := db.Query(t.Context(), Request{Command: "report", Filter: f})
	if err != nil || r.Totals.Estimate != nil || r.Totals.Activity != 1 || r.Totals.Count != 1 || len(r.Weekly.Findings) != 1 || r.Weekly.Findings[0].Reason != "partial_prices" {
		t.Fatal(err, r.Weekly)
	}
	f.Project = "project"
	if t1 := read(t, db, f); t1.Totals.Total != r.Weekly.Findings[0].Now.Total {
		t.Fatal(t1)
	}
}
func TestIndependentHotAndColdReconciliation(t *testing.T) {
	db := database(t)
	root := Root{"codex", t.TempDir()}
	dir := filepath.Join(root.Path, "sessions")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile("../testdata/codex/sessions/sample.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	write := func(name string, complete bool) {
		rows := strings.Replace(string(data), `"id":"example"`, `"id":"`+name+`"`, 1)
		if !complete {
			rows = rows[:len(rows)-2]
		}
		if err := os.WriteFile(filepath.Join(dir, name+".jsonl"), []byte(rows), 0600); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"hot", "unreported", "cold"} {
		write(name, false)
	}
	a := scanner{store: db, states: map[string]stream{}, notify: func() {}}
	update := func(files []file, full bool) {
		if err := a.update(t.Context(), files, full); err != nil {
			t.Fatal(err)
		}
	}
	paths := a.scan([]Root{root})
	update(paths, true)
	find := func(name string) file {
		for _, v := range paths {
			if filepath.Base(v.path) == name+".jsonl" {
				return v
			}
		}
		t.Fatal("missing source")
		return file{}
	}
	write("hot", true)
	write("unreported", true)
	write("cold", true)
	write("new", true)
	for range 3 {
		update([]file{find("hot")}, false)
	}
	if n := read(t, db, Filter{}).Totals.Total; n != 41103+2*19448 {
		t.Fatal("event replay", n)
	}
	update([]file{find("unreported"), find("hot")}, false)
	if n := read(t, db, Filter{}).Totals.Total; n != 41103*2+19448 {
		t.Fatal("hot fallback", n)
	}
	if err := os.Rename(filepath.Join(dir, "hot.jsonl"), filepath.Join(dir, "rotated.jsonl")); err != nil {
		t.Fatal(err)
	}
	update(a.scan([]Root{root}), true)
	if n := read(t, db, Filter{}).Totals.Total; n != 4*41103 {
		t.Fatal("sweep", n)
	}
	rebuilt := database(t)
	fresh := scanner{store: rebuilt, states: map[string]stream{}, notify: func() {}}
	if err := fresh.update(t.Context(), fresh.scan([]Root{root}), true); err != nil {
		t.Fatal(err)
	}
	before := read(t, db, Filter{Group: "hour"}).Groups
	after := read(t, rebuilt, Filter{Group: "hour"}).Groups
	if len(before) != 1 || len(after) != 1 || before[0].Total != after[0].Total || before[0].Count != after[0].Count {
		t.Fatal(before, after)
	}
}
func TestBillingCycleBoundary(t *testing.T) {
	for _, tc := range [][2]string{{"2026-02-27", "2026-01-31"}, {"2026-02-28", "2026-02-28"}, {"2026-01-02", "2025-12-31"}} {
		now, _ := time.Parse(time.DateOnly, tc[0])
		if got := billingCycleStart(now, 31).Format(time.DateOnly); got != tc[1] {
			t.Fatalf("%v got %s", tc, got)
		}
	}
}

// On the Azores the last of March began at one in 2024.
func TestCycleBoundaryWithoutAMidnight(t *testing.T) {
	inZone(t, "Atlantic/Azores")
	last := time.Date(2024, 3, 31, 1, 0, 0, 0, time.Local)
	if got := billingCycleStart(last.Add(time.Hour), 31); !got.Equal(last) {
		t.Error("begins", got)
	}
	if got := billingPeriod(last.AddDate(0, 0, -20), 31, 0); !got.end.Equal(last) {
		t.Error("ends", got.end)
	}
}

func TestAStoreAtRestKeepsLittle(t *testing.T) {
	writer := database(t)
	reader, err := Open(writer.dir, false)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = reader.Close() }()
	for _, step := range []struct {
		name        string
		turn        func(*Store, context.Context) error
		cache, idle int
	}{{"awake", (*Store).Wake, sqliteWriteCache, 1}, {"at rest", (*Store).Rest, sqliteRestCache, 0}, {"awake again", (*Store).Wake, sqliteWriteCache, 1}} {
		if err := errors.Join(step.turn(writer, t.Context()), step.turn(reader, t.Context())); err != nil {
			t.Fatal(err)
		}
		save(t, writer, change{key: "a", events: []meter.Event{event("a", 10, 5)}})
		if r := read(t, reader, Filter{}); r.Totals.Total == 0 {
			t.Fatal("a store at rest still reads what was written")
		}
		var cache int
		if err := writer.db.QueryRowContext(t.Context(), "PRAGMA cache_size").Scan(&cache); err != nil {
			t.Fatal(err)
		}
		if idle := reader.db.Stats().Idle; -cache != step.cache || idle != step.idle {
			t.Errorf("%s: the writer keeps %d KiB and the reader %d connections", step.name, -cache, idle)
		}
	}
}
