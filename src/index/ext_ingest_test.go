package index

import (
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/jinhuang712/tokenbit/src/adapter"
	"github.com/jinhuang712/tokenbit/src/meter"
)

func TestAnIdleReadingKeepsWhatWasMissing(t *testing.T) {
	db, reg := prepared(t)
	page := func(offset int64, gaps int, refused ...meter.LimitRejection) adapter.UsageResult {
		out := adapter.UsageResult{Mode: adapter.ModeIncremental, NextCursor: adapter.Cursor{Offset: offset}, Rejections: refused, Complete: true}
		if gaps > 0 {
			out.Gaps = map[string]int{"odd": gaps}
		}
		return out
	}
	for _, turn := range []struct {
		what           string
		page           adapter.UsageResult
		gaps, refusals int
	}{
		{"the first reading", page(5, 2, refusal(1)), 2, 1},
		{"nothing new", page(5, 0), 2, 1},
		{"nothing new again", page(5, 0), 2, 1},
		{"nothing new, told once more", page(5, 2, refusal(1)), 2, 1},
		{"more of the log", page(9, 1, refusal(2)), 3, 2},
		{"nothing new after that", page(9, 0), 3, 2},
	} {
		if err := told(t, db, reg, turn.page); err != nil {
			t.Fatal(turn.what, err)
		}
		wantMissing(t, db, turn.what, turn.gaps, turn.refusals)
	}
	if states, err := db.AdapterStates(t.Context()); err != nil || states[0].Sources[0].Gaps["odd"] != 3 {
		t.Fatalf("%+v %v", states, err)
	}
	// From the beginning, everything is told anew.
	if _, err := db.db.ExecContext(t.Context(), "DELETE FROM ext_cursors"); err != nil {
		t.Fatal(err)
	}
	if err := told(t, db, reg, page(9, 1, refusal(2))); err != nil {
		t.Fatal(err)
	}
	wantMissing(t, db, "all of it once more", 1, 1)
}

func TestWhatIsHandedOverAddsUp(t *testing.T) {
	db, reg := prepared(t)
	refused := func(minute string) string {
		return `{"type":"rejection","client":"app","profile":"p","at":"2026-01-06T14:` + minute + `:00Z"}`
	}
	first := []string{refused("01"), `{"type":"gap","reason":"odd","count":2}`}
	handOver(t, db, reg, first...)
	wantMissing(t, db, "one batch", 2, 1)
	handOver(t, db, reg, refused("02"))
	wantMissing(t, db, "one without a gap", 2, 2)
	handOver(t, db, reg, refused("03"), `{"type":"gap","reason":"odd","count":1}`)
	wantMissing(t, db, "one with another", 3, 3)
	handOver(t, db, reg, first...)
	wantMissing(t, db, "the first one again", 3, 3)
	// What the adapter reads by itself is another stream.
	if err := told(t, db, reg, adapter.UsageResult{Mode: adapter.ModeIncremental, Gaps: map[string]int{"odd": 4}, Complete: true}); err != nil {
		t.Fatal(err)
	}
	wantMissing(t, db, "a reading", 7, 3)
	if states, err := db.AdapterStates(t.Context()); err != nil || states[0].Sources[0].Gaps["odd"] != 7 {
		t.Fatalf("%+v %v", states, err)
	}
}

// A gap without a time of its own used to count as one of 1970.
func TestGapsShowInARangeOfDays(t *testing.T) {
	db, reg := prepared(t)
	gone := map[string]int{"odd": 2}
	if err := told(t, db, reg, adapter.UsageResult{Mode: adapter.ModeIncremental, NextCursor: adapter.Cursor{Offset: 5}, Gaps: gone, Complete: true}); err != nil {
		t.Fatal(err)
	}
	handOver(t, db, reg, `{"type":"usage","id":"x","client":"app","profile":"p","at":"2026-01-06T13:00:00Z","input_tokens":5}`, `{"type":"gap","reason":"odd","count":1}`)
	count := func(from time.Time) int {
		until := time.Now().Add(time.Hour)
		r, err := db.Query(t.Context(), Request{Command: "models", From: &from, Until: &until})
		if err != nil {
			t.Fatal(err)
		}
		return r.Coverage.Reasons["odd"]
	}
	if got := count(time.Now().Add(-time.Hour)); got != 3 {
		t.Fatal("since an hour ago:", got)
	}
	// An idle reading does not make them any newer.
	noticed := time.Now()
	if err := told(t, db, reg, adapter.UsageResult{Mode: adapter.ModeIncremental, NextCursor: adapter.Cursor{Offset: 5}, Complete: true}); err != nil {
		t.Fatal(err)
	}
	if got := count(noticed); got != 0 {
		t.Fatal("since they were noticed:", got)
	}
}

func TestAReadingKeepsItsMode(t *testing.T) {
	db, reg := prepared(t)
	first := adapter.UsageResult{Mode: adapter.ModeIncremental, Events: []meter.Event{usageEvent("1", 5)}, NextCursor: adapter.Cursor{Offset: 1}}
	whole := adapter.UsageResult{Mode: adapter.ModeSnapshot, Events: []meter.Event{usageEvent("2", 50)}, Complete: true}
	if err := told(t, db, reg, first, whole); !errors.Is(err, adapter.ErrResult) {
		t.Fatal("it turns into a snapshot:", err)
	}
	if got := read(t, db, Filter{Client: "ext.acme.app"}).Totals; got.Total != 5 {
		t.Fatal("the snapshot took the place of the first page", got)
	}
	part := adapter.UsageResult{Mode: adapter.ModeSnapshot, SnapshotID: "s", NextCursor: adapter.Cursor{Offset: 7}}
	first.Complete, first.NextCursor = true, adapter.Cursor{Offset: 8}
	if err := told(t, db, reg, part, first); !errors.Is(err, adapter.ErrSnapshot) {
		t.Fatal("a snapshot turns into something else:", err)
	}
	// Another reading may well have another mode.
	if err := told(t, db, reg, whole); err != nil {
		t.Fatal(err)
	}
	if got := read(t, db, Filter{Client: "ext.acme.app"}).Totals; got.Total != 50 {
		t.Fatal(got)
	}
}

func TestPagesWithoutAnythingComeToAnEnd(t *testing.T) {
	db, reg := prepared(t)
	var asked []int64
	content := map[int64]bool{}
	reader := &fakeReader{reg: reg, looks: make(chan string, 8), usage: func(req adapter.UsageRequest) (adapter.UsageResult, error) {
		asked = append(asked, req.Cursor.Offset)
		next := req.Cursor.Offset + 1
		out := adapter.UsageResult{Mode: adapter.ModeIncremental, NextCursor: adapter.Cursor{Offset: next}}
		if content[next] {
			out.Events = []meter.Event{usageEvent("e", next)}
		}
		out.Complete = content[next] && !content[next+4]
		return out, nil
	}}
	turn := func() error { return db.syncAdapter(t.Context(), reg, reader, nil).failure() }
	if err := turn(); !errors.Is(err, errNoProgress) || len(asked) != maxBlankPages+1 {
		t.Fatal("it is asked for", len(asked), "pages", err)
	}
	if err := turn(); !errors.Is(err, errNoProgress) || asked[len(asked)-1] != 2*maxBlankPages {
		t.Fatal("it does not go on where it stopped", asked, err)
	}
	// Some pages without anything are no reason to give up.
	asked = nil
	if _, err := db.db.ExecContext(t.Context(), "DELETE FROM ext_cursors"); err != nil {
		t.Fatal(err)
	}
	content = map[int64]bool{4: true, 8: true, 12: true}
	if err := turn(); err != nil || len(asked) != 12 {
		t.Fatal(asked, err)
	}
}

// snapshotWorld counts what is written of the requests of an adapter.
type snapshotWorld struct {
	t   *testing.T
	db  *Store
	reg adapter.RegisteredAdapter
}

func newSnapshotWorld(t *testing.T) snapshotWorld {
	t.Helper()
	db, reg := prepared(t)
	if _, err := db.db.ExecContext(t.Context(), `CREATE TABLE writes(id TEXT);
 CREATE TRIGGER count_insert AFTER INSERT ON facts BEGIN INSERT INTO writes VALUES(new.id); END;
 CREATE TRIGGER count_delete AFTER DELETE ON facts BEGIN INSERT INTO writes VALUES(old.id); END;`); err != nil {
		t.Fatal(err)
	}
	return snapshotWorld{t, db, reg}
}

// give has the index read a page, and says how many requests that wrote.
func (w snapshotWorld) give(page adapter.UsageResult) int {
	w.t.Helper()
	before := w.written()
	if err := told(w.t, w.db, w.reg, page); err != nil {
		w.t.Fatal(err)
	}
	return w.written() - before
}

func (w snapshotWorld) written() (n int) {
	w.t.Helper()
	if err := w.db.db.QueryRowContext(w.t.Context(), "SELECT count(*) FROM writes").Scan(&n); err != nil {
		w.t.Fatal(err)
	}
	return n
}

func (w snapshotWorld) wantTotal(total int64) {
	w.t.Helper()
	if got := read(w.t, w.db, Filter{Client: "ext.acme.app"}).Totals; got.Total != total {
		w.t.Fatalf("%+v, want %d", got, total)
	}
}

// aSnapshot has some requests, a gap, two refusals and a balance that was read
// in some minute.
func aSnapshot(minute int, events ...meter.Event) adapter.UsageResult {
	left := float64(minute)
	return adapter.UsageResult{
		Mode: adapter.ModeSnapshot, Events: events, Gaps: map[string]int{"odd": 1}, Rejections: []meter.LimitRejection{refusal(1), refusal(2)}, Complete: true,
		Observations: []meter.Observation{{
			Kind: meter.ObservationBalance, Adapter: "acme", Origin: "adapter_usage", Client: "ext.acme.app", Profile: "p", Account: "acme-current", Subscription: "ext.acme.pro",
			Pool: "main", AsOf: instant.Add(time.Duration(minute) * time.Minute), Currency: "USD", Remaining: &left,
		}},
	}
}

// Every request of a source goes through three tables. A snapshot that is the
// same as before touches none of them.
func TestTheSameSnapshotIsWrittenOnce(t *testing.T) {
	w := newSnapshotWorld(t)
	one, two := usageEvent("1", 5), usageEvent("2", 7)
	if n := w.give(aSnapshot(1, one, two)); n != 2 {
		t.Fatal("the first one:", n)
	}
	if _, err := w.db.db.ExecContext(t.Context(), "UPDATE ext_sources SET last_sync=1"); err != nil {
		t.Fatal(err)
	}
	if n := w.give(aSnapshot(2, two, one)); n != 0 { // the order says nothing
		t.Fatal("the same again:", n)
	}
	if states, err := w.db.AdapterStates(t.Context()); err != nil || time.Since(states[0].Sources[0].LastSync) > time.Hour {
		t.Fatalf("it looks as if nobody had read it: %+v %v", states, err)
	}
	if list, err := w.db.ExtObservations(t.Context()); err != nil || len(list) != 1 || *list[0].Remaining != 2 {
		t.Fatal("its reading of the quota is lost", list, err)
	}
	wantMissing(t, w.db, "the same again", 1, 2)
}

func TestAnotherSnapshotIsWritten(t *testing.T) {
	w := newSnapshotWorld(t)
	one, two := usageEvent("1", 5), usageEvent("2", 7)
	slow := one
	slow.ElapsedMS = 900 // which the JSON of an event does not hold
	w.give(aSnapshot(1, one, two))
	for _, next := range []struct {
		what string
		page adapter.UsageResult
	}{{"another time", aSnapshot(2, slow, two)}, {"one less", aSnapshot(3, two)}} {
		if w.give(next.page) == 0 {
			t.Error(next.what, "goes unnoticed")
		}
	}
	w.wantTotal(7)
	// After another mode, nothing is as the last snapshot left it.
	w.give(adapter.UsageResult{Mode: adapter.ModeIncremental, Events: []meter.Event{usageEvent("3", 11)}, Complete: true})
	if w.give(aSnapshot(4, two)) == 0 {
		t.Fatal("a snapshot is taken for the one before")
	}
	w.wantTotal(7)
}

// Two profiles and two clients count from one each.
func TestSmallNumbersForIDsNeverMeet(t *testing.T) {
	db, reg := prepared(t)
	clean := adapter.NewSanitizer(reg.Manifest)
	raw := func(id string, tokens int64) meter.Event {
		e := meter.Event{ID: id, At: instant, Model: "m"}
		e.Input, e.Total = tokens, tokens
		return e
	}
	reader := &fakeReader{reg: reg, looks: make(chan string, 8), usage: func(req adapter.UsageRequest) (adapter.UsageResult, error) {
		return clean.Usage(req, adapter.UsageResult{Mode: adapter.ModeIncremental, Events: []meter.Event{raw("1", 10), raw("2", 1)}, Complete: true})
	}}
	for _, client := range []string{"ext.acme.app", "ext.acme.cli"} {
		for _, profile := range []string{"home", "work"} {
			reader.found = append(reader.found, adapter.ProfileDiscovery{Client: client, Profile: profile})
		}
	}
	if err := db.syncAdapter(t.Context(), reg, reader, nil).failure(); err != nil {
		t.Fatal(err)
	}
	want := func(what string, count, total int64) {
		t.Helper()
		if got := read(t, db, Filter{}).Totals; got.Total != 100+total || got.Count != count+1 {
			t.Fatalf("%s: %+v", what, got)
		}
	}
	want("four sources", 8, 44)
	// The same requests, handed over, are no others.
	handOver(t, db, reg,
		`{"type":"usage","id":"1","client":"app","profile":"home","at":"2026-01-06T14:00:00Z","model":"m","input_tokens":10}`,
		`{"type":"usage","id":"2","client":"cli","profile":"work","at":"2026-01-06T14:00:00Z","model":"m","input_tokens":1}`)
	want("some of them handed over", 8, 44)
	handOver(t, db, reg, `{"type":"usage","id":"1","client":"cli","profile":"other","at":"2026-01-06T14:00:00Z","model":"m","input_tokens":5}`)
	want("another profile", 9, 49)
}

func TestNoPathReachesTheIndex(t *testing.T) {
	db, reg := prepared(t)
	handOver(t, db, reg,
		`{"type":"usage","id":"C:/Users/secret-person/1","client":"app","profile":"C:/Users/secret-person","at":"2026-01-06T13:00:00Z","input_tokens":5,`+
			`"model":"C:/Users/secret-person/.ssh/id_rsa","connection":"Users/secret-person/private/key","version":"C:/Users/secret-person/v","provider":"home/secret-person"}`,
		`{"type":"rejection","client":"app","profile":"C:/Users/secret-person","at":"2026-01-06T13:00:00Z","period":"Users/secret-person"}`,
		`{"type":"observation","client":"app","profile":"C:/Users/secret-person","kind":"balance","subscription":"pro","pool":"Users/secret-person","label":"C:secret-person",`+
			`"as_of":"2026-01-06T13:00:00Z","currency":"USD","remaining":1}`)
	r := read(t, db, Filter{Client: "ext.acme.app"})
	if r.Totals.Total != 5 {
		t.Fatal("the request itself is lost", r.Totals)
	}
	if list, err := db.ExtObservations(t.Context()); err != nil || len(list) != 1 {
		t.Fatal(list, err)
	}
	wantNoTrace(t, db, "secret-person")
}

func TestADigestIsAboutTheContent(t *testing.T) {
	one, two := usageEvent("1", 5), usageEvent("2", 7)
	again := usageEvent("1", 6)
	of := func(events ...meter.Event) string { return contentDigest(events, nil, nil, nil) }
	if of(one, two) != of(two, one) || of(one) == of(two) || of(one, again) == of(again, one) || of() == "" {
		t.Fatal("the order decides, or the content does not")
	}
	wild := one
	wild.At = instant.AddDate(9000, 0, 0)
	if of(wild) != "" {
		t.Fatal("a time that nobody can write has a digest")
	}
	if a, b := contentDigest(nil, []meter.LimitRejection{refusal(1), refusal(2)}, nil, nil), contentDigest(nil, []meter.LimitRejection{refusal(2), refusal(1)}, nil, nil); a != b || a == of() {
		t.Fatal("refusals", a, b)
	}
	if a := contentDigest(nil, nil, nil, map[string]int{"odd": 1}); a == of() || slices.Contains([]string{of(one), ""}, a) {
		t.Fatal("gaps", a)
	}
}

func TestSmallNumbersForSessionsNeverMeet(t *testing.T) {
	db, reg := prepared(t)
	var lines []string
	for _, client := range []string{"app", "cli"} {
		for _, profile := range []string{"home", "work"} {
			for _, id := range []string{"1", "2"} {
				lines = append(lines, fmt.Sprintf(`{"type":"usage","id":%q,"client":%q,"profile":%q,"session_ref":"1","at":"2026-01-06T13:00:00Z","input_tokens":5}`, id, client, profile))
			}
		}
	}
	handOver(t, db, reg, lines...)
	r, err := db.Query(t.Context(), Request{Command: "usage", Group: "session"})
	if err != nil {
		t.Fatal(err)
	}
	seen := 0
	for _, g := range r.Sessions {
		if g.Total == 10 && g.Count == 2 {
			seen++
		}
	}
	if seen != 4 || len(r.Sessions) != 5 { // and the one of Claude Code
		t.Fatalf("%d sessions of the adapter: %+v", seen, r.Sessions)
	}
}

// A reading with a wrong clock costs itself, and says so.
func TestAReadingFromTheFutureCostsNoRequest(t *testing.T) {
	db, reg := prepared(t)
	handOver(t, db, reg, handed("1", "app"),
		`{"type":"observation","client":"app","profile":"p","kind":"balance","subscription":"pro","pool":"main","as_of":"`+time.Now().AddDate(1, 0, 0).UTC().Format(time.RFC3339)+`","currency":"USD","remaining":1}`)
	r := read(t, db, Filter{Client: "ext.acme.app"})
	if r.Totals.Total != 5 || r.Coverage.Reasons["future_observation"] != 1 {
		t.Fatalf("%+v %+v", r.Totals, r.Coverage)
	}
	if list, err := db.ExtObservations(t.Context()); err != nil || len(list) != 0 {
		t.Fatal(list, err)
	}
}

// Every refusal of a snapshot is compared with all others while the index is
// locked. A time is the same one in any zone, and with any clock.
func TestManyRefusalsHoldNobodyUp(t *testing.T) {
	const count = 50_000
	list := make([]meter.LimitRejection, count)
	for i := range list {
		list[i] = refusal(i)
	}
	began := time.Now()
	got := addRefusals(list[:5], append(list, list...))
	if took := time.Since(began); took > 2*time.Second {
		t.Error("it takes", took)
	}
	if len(got) != maxExtRejections || got[0] != list[count-maxExtRejections] || got[len(got)-1] != list[count-1] {
		t.Fatal("the last ones are not kept", len(got))
	}
	now := time.Now()
	first := meter.LimitRejection{Client: "ext.acme.app", AsOf: now, Reset: now.Add(time.Hour)}
	again := first
	again.AsOf, again.Reset = now.Round(0).In(time.FixedZone("elsewhere", 3600)), first.Reset.UTC()
	other := first
	other.Session = "another"
	if got := addRefusals([]meter.LimitRejection{first}, []meter.LimitRejection{again, other, other}); !slices.Equal(got, []meter.LimitRejection{first, other}) {
		t.Fatalf("%+v", got)
	}
}

func BenchmarkRefusals(b *testing.B) {
	list := make([]meter.LimitRejection, 10_000)
	for i := range list {
		list[i] = refusal(i)
	}
	for b.Loop() {
		addRefusals(nil, list)
	}
}
