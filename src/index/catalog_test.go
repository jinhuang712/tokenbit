package index

import (
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jinhuang712/tokenbit/src/meter"
)

// acme is an adapter with a client and two subscriptions, one of which only
// some of its connections use.
func acme() meter.Catalog {
	return meter.Catalog{
		Clients: []meter.ClientDescriptor{{ID: "ext.acme.app", Adapter: "acme", Name: meter.LocalizedText{EN: "Acme App"}, ColorToken: "teal"}},
		Subscriptions: []meter.SubscriptionDescriptor{
			{ID: "ext.acme.pro", Adapter: "acme", Name: meter.LocalizedText{EN: "Acme Pro"}, ColorToken: "plum"},
			{ID: "ext.acme.app", Adapter: "acme", Name: meter.LocalizedText{EN: "Acme Free"}}, // named like the client
		},
		Candidates: []meter.CandidateRule{
			{Client: "ext.acme.app", Subscription: "ext.acme.pro", Adapter: "acme"},
			{Client: "ext.acme.app", Connection: "free", Subscription: "ext.acme.app", Adapter: "acme"},
			{Client: "opencode", Connection: "acme", Subscription: "ext.acme.pro", Adapter: "acme"},
		},
	}
}

func saveCatalog(t *testing.T, db *Store, adapter string, c meter.Catalog) meter.Catalog {
	t.Helper()
	if err := db.SaveCatalog(t.Context(), adapter, c); err != nil {
		t.Fatal(err)
	}
	got, err := db.Catalog(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func TestCatalogIsKept(t *testing.T) {
	db := database(t)
	if got, err := db.Catalog(t.Context()); err != nil || !reflect.DeepEqual(got, meter.BuiltinCatalog()) {
		t.Fatal(got, err)
	}
	want := meter.BuiltinCatalog().Merge(acme())
	if got := saveCatalog(t, db, "acme", acme()); !reflect.DeepEqual(got, want) {
		t.Fatalf("%+v", got)
	}
	// A reader of the same index knows it too.
	ro, err := Open(db.dir, false)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ro.Close() }()
	if got, err := ro.Catalog(t.Context()); err != nil || !reflect.DeepEqual(got, want) {
		t.Fatal(got, err)
	}
	if ro.SaveCatalog(t.Context(), "acme", acme()) == nil {
		t.Error("a reader changed the index")
	}
	// Another version of the adapter: names change, those it dropped stay, and
	// the rules are the new ones.
	next := meter.Catalog{
		Clients:    []meter.ClientDescriptor{{ID: "ext.acme.app", Name: meter.LocalizedText{EN: "Acme Two"}}},
		Candidates: []meter.CandidateRule{{Client: "ext.acme.app", Connection: "paid", Subscription: "ext.acme.pro"}},
	}
	got := saveCatalog(t, db, "acme", next)
	client, _ := got.Client("ext.acme.app")
	_, stays := got.Subscription("ext.acme.pro")
	if client.Name.EN != "Acme Two" || !stays || got.Candidate("ext.acme.app", "free") != "" || got.Candidate("ext.acme.app", "paid") != "ext.acme.pro" || got.Candidate("opencode", "acme") != "" {
		t.Fatalf("%+v", got)
	}
}

func TestCatalogTakesNothingOfOthers(t *testing.T) {
	db := database(t)
	grab := acme()
	grab.Clients = append(grab.Clients, meter.ClientDescriptor{ID: "claude", Name: meter.LocalizedText{EN: "Mine"}}, meter.ClientDescriptor{ID: "ext.other.app", Name: meter.LocalizedText{EN: "Mine"}})
	if got := saveCatalog(t, db, "acme", grab); !reflect.DeepEqual(got, meter.BuiltinCatalog().Merge(acme())) {
		t.Fatalf("%+v", got)
	}
	for _, adapter := range []string{"", "a.b", "Acme"} {
		if err := db.SaveCatalog(t.Context(), adapter, acme()); err == nil {
			t.Errorf("%q is an adapter", adapter)
		}
	}
	many := meter.Catalog{}
	for i := range maxCatalogRows + 1 {
		many.Clients = append(many.Clients, meter.ClientDescriptor{ID: "ext.acme.c" + strings.Repeat("x", i%25) + string(rune('a'+i/25))})
	}
	if err := db.SaveCatalog(t.Context(), "acme", many); err == nil {
		t.Error("an adapter can fill the index")
	}
	// Whoever edits the index by hand gets no further than an adapter.
	if _, err := db.db.ExecContext(t.Context(), `INSERT INTO ext_catalog VALUES('client:x','client','acme','{"id":"codex","name":{"en":"Mine"}}',0),
 ('client:y','client','acme','not json',0),('odd:z','odd','acme','{}',0)`); err != nil {
		t.Fatal(err)
	}
	if got, err := db.Catalog(t.Context()); err != nil || !reflect.DeepEqual(got, meter.BuiltinCatalog().Merge(acme())) {
		t.Fatalf("%+v %v", got, err)
	}
}

// An adapter that renames everything each time still has no more than its share
// of the index. What it names now goes before what it named once.
func TestCatalogDoesNotGrowWithNewNames(t *testing.T) {
	db := database(t)
	saveCatalog(t, db, "other", meter.Catalog{Clients: []meter.ClientDescriptor{{ID: "ext.other.app"}}})
	const each = 100
	version := func(n int) meter.Catalog {
		var c meter.Catalog
		for i := range each {
			c.Clients = append(c.Clients, meter.ClientDescriptor{ID: fmt.Sprintf("ext.acme.v%d-%d", n, i)})
		}
		c.Candidates = []meter.CandidateRule{{Client: "ext.acme.v0-0", Subscription: "ext.acme.pro"}}
		return c
	}
	var got meter.Catalog
	for n := range 6 {
		got = saveCatalog(t, db, "acme", version(n))
	}
	var rows int
	if err := db.db.QueryRowContext(t.Context(), "SELECT count(*) FROM ext_catalog WHERE adapter='acme'").Scan(&rows); err != nil || rows != maxCatalogRows {
		t.Fatal(rows, err)
	}
	for i := range each {
		for n, want := range map[int]bool{5: true, 4: true, 2: false, 0: false} {
			if _, known := got.Client(fmt.Sprintf("ext.acme.v%d-%d", n, i)); known != want {
				t.Fatalf("name %d of version %d is known: %v", i, n, known)
			}
		}
	}
	if _, stays := got.Client("ext.other.app"); !stays || got.Candidate("ext.acme.v0-0", "") != "ext.acme.pro" {
		t.Error("it cost another adapter its name, or the rule of now")
	}
	// A clock that was set back does not make the new names the oldest.
	if _, err := db.db.ExecContext(t.Context(), "UPDATE ext_catalog SET updated_at=? WHERE adapter='acme'", time.Now().AddDate(1, 0, 0).UnixMilli()); err != nil {
		t.Fatal(err)
	}
	got = saveCatalog(t, db, "acme", version(9))
	for i := range each {
		if _, known := got.Client(fmt.Sprintf("ext.acme.v9-%d", i)); !known {
			t.Fatal("a new name was dropped for an old one:", i)
		}
	}
}

// An index of an earlier version is read as it is, and gets the table from the
// next writer.
func TestCatalogOfAnOlderIndex(t *testing.T) {
	db := database(t)
	login := event("a", 100, 0)
	login.Connection = defaultConnection
	save(t, db, change{key: "f", events: []meter.Event{login}})
	if _, err := db.db.ExecContext(t.Context(), "DROP TABLE ext_catalog"); err != nil {
		t.Fatal(err)
	}
	ro, err := Open(db.dir, false)
	if err != nil {
		t.Fatal(err)
	}
	r, err := ro.Query(t.Context(), Request{Subscription: "claude", Inferred: true})
	if err != nil || r.Totals.Count != 1 || !reflect.DeepEqual(r.Catalog, meter.BuiltinCatalog()) {
		t.Fatal(r.Totals, err)
	}
	if err := ro.Close(); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	again, err := Open(db.dir, true)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = again.Close() }()
	if got := saveCatalog(t, again, "acme", acme()); got.Candidate("ext.acme.app", "x") != "ext.acme.pro" {
		t.Fatal(got)
	}
	if r := read(t, again, Filter{}); r.Totals.Total != 100 {
		t.Fatal("the upgrade lost something", r.Totals)
	}
}

// extFixture has the usage of the client of an adapter beside that of Claude.
func extFixture(t *testing.T) *Store {
	t.Helper()
	db := database(t)
	saveCatalog(t, db, "acme", acme())
	var events []meter.Event
	used := func(client, connection string, tokens int64) {
		e := event(client+connection, tokens, 0)
		e.Client, e.Connection, e.Model = client, connection, "unit"
		events = append(events, e)
	}
	used("ext.acme.app", "default", 1000)
	used("ext.acme.app", "free", 300)
	used("opencode", "acme", 40)
	used("opencode", "opencode-go", 5)
	used("claude", "default", 7)
	st := stream{Client: "ext.acme.app"}
	price := meter.Price{Model: "unit", From: instant.AddDate(-1, 0, 0), Until: instant.AddDate(1, 0, 0), Input: 1e6, Output: 1e6}
	status := Status{Used: []Use{{"ext.acme.app", "default", instant}, {"ext.acme.app", "free", instant}, {"claude", "default", instant}, {"ext.gone.app", "x", instant}}}
	if err := db.commit(t.Context(), []change{{key: "f", state: st, events: events}}, status, meter.Preferences{Prices: []meter.Price{price}}, true); err != nil {
		t.Fatal(err)
	}
	return db
}

func TestInferredUsageOfAnExtension(t *testing.T) {
	db := extFixture(t)
	for sub, want := range map[string]int64{"ext.acme.pro": 1040, "ext.acme.app": 300, "opencode-go": 5, "claude": 7, "ext.gone.pro": 0} {
		if got := read(t, db, Filter{Subscription: sub, Inferred: true}).Totals; got.Total != want {
			t.Errorf("%s used %d, want %d", sub, got.Total, want)
		}
		if got := read(t, db, Filter{Subscription: sub}); got.Totals.Count != 0 || slices.Contains(got.Hints, hintInferred) != (want > 0) {
			t.Errorf("%s: %d confirmed requests, hints %q", sub, got.Totals.Count, got.Hints)
		}
	}
	// Several at once, as the desktop asks for them, know the catalog as well.
	for picked, want := range map[string]int64{"claude,ext.acme.pro": 1047, "ext.acme.app,ext.acme.pro": 1340, "ext.gone.pro,opencode-go": 5} {
		if got := read(t, db, Filter{Subscriptions: picked, Inferred: true}).Totals; got.Total != want {
			t.Errorf("%s used %d, want %d", picked, got.Total, want)
		}
	}
	if got := read(t, db, Filter{Client: "ext.acme.app"}).Totals; got.Total != 1300 {
		t.Error(got)
	}
	r, err := db.Query(t.Context(), Request{Command: "discover", Now: instant.Add(time.Minute)})
	if err != nil {
		t.Fatal(err)
	}
	// In the order of the catalog, whatever was used last. The commit took the use
	// from the requests, which know OpenCode Go as well.
	if got := names(r.Found); !slices.Equal(got, []string{"claude", "opencode-go", "ext.acme.app", "ext.acme.pro"}) {
		t.Error(got)
	}
	for _, route := range r.Routes {
		if want := r.Catalog.Candidate(route.Client, route.Connection); want == "" || route.Candidate != want {
			t.Errorf("%s by %s points to %q", route.Client, route.Connection, route.Candidate)
		}
	}
	// None of it is in the answer of the command line.
	if data, err := json.Marshal(r); err != nil || strings.Contains(string(data), "Acme") || strings.Contains(string(data), "quota_way") || strings.Contains(string(data), "atalog") {
		t.Error("the catalog leaks", err)
	}
}

// A refusal counts for the subscription that the client points to, whichever
// client that is.
func TestRefusalsOfAnExtension(t *testing.T) {
	db := database(t)
	saveCatalog(t, db, "acme", acme())
	refuse := func(client string, hours int) meter.LimitRejection {
		at := instant.Add(time.Duration(hours) * time.Hour)
		return meter.LimitRejection{Client: client, Profile: "p", Period: "five_hour", AsOf: at, Reset: instant.Add(9 * time.Hour)}
	}
	hits := []meter.LimitRejection{refuse("claude", 1), refuse("ext.acme.app", 1), refuse("ext.acme.app", 2), refuse("ext.gone.app", 3)}
	save(t, db, change{key: "f", state: stream{Rejections: hits}})
	from, until := instant.Add(-time.Hour), instant.Add(4*time.Hour)
	if r, err := db.Query(t.Context(), Request{Command: "discover", Now: until, Subscriptions: "claude,ext.acme.pro"}); err != nil || len(r.Rejections) != 3 {
		t.Errorf("both plans were refused %d times, want 3: %v", len(r.Rejections), err)
	}
	for sub, want := range map[string]struct {
		hits int
		by   []string
	}{
		"": {4, []string{"claude", "ext.acme.app", "ext.gone.app"}}, "claude": {1, []string{"claude"}}, "ext.acme.pro": {2, []string{"ext.acme.app"}},
		"ext.acme.app": {}, "chatgpt": {}, "ext.gone.pro": {},
	} {
		f := Filter{Subscription: sub, Inferred: sub != ""}
		r, err := db.Query(t.Context(), Request{Command: "discover", Now: until, Filter: f})
		if err != nil || len(r.Rejections) != want.hits {
			t.Errorf("%q was refused %d times, want %d: %v", sub, len(r.Rejections), want.hits, err)
		}
		// Each client has a window of its own, although the profile and the time are the same.
		if r, err = db.Query(t.Context(), Request{Command: "windows", Now: until, Filter: f}); err != nil || len(r.Rejections) != len(want.by) {
			t.Errorf("%q was refused in %+v, want %q: %v", sub, r.Rejections, want.by, err)
		}
		f.From, f.Until = &from, &until
		r, err = db.Query(t.Context(), Request{Command: "report", Desktop: true, Now: until, Filter: f})
		if err != nil || !slices.Equal(r.Weekly.RefusedBy, want.by) || known(r.Weekly.Refusals.Now) != float64(len(want.by)) {
			t.Errorf("the week of %q has %v refusals by %q, want %q: %v", sub, known(r.Weekly.Refusals.Now), r.Weekly.RefusedBy, want.by, err)
		}
		if data, err := json.Marshal(r); err != nil || strings.Contains(string(data), "RefusedBy") {
			t.Error("the answer of the command line changed", err)
		}
	}
}

// A reading of an adapter that names no origin is not one from the logs of Codex.
func TestOriginOfAReading(t *testing.T) {
	for _, c := range []struct {
		sub, origin string
		local       bool
		want        string
	}{
		{"chatgpt", "", false, "codex_log"}, {"", "", false, "codex_log"}, {"chatgpt", "codex_rpc", false, "codex_rpc"}, {"chatgpt", "codex_rpc", true, "local_import"},
		{"ext.acme.pro", "", false, ""}, {"ext.acme.pro", "acme_usage", false, "acme_usage"}, {"ext.acme.pro", "", true, "local_import"},
	} {
		if got := originOf(meter.Sample{Subscription: c.sub, Origin: c.origin}, c.local); got != c.want {
			t.Errorf("%+v came from %q", c, got)
		}
	}
}

func TestLedgerAndWeekOfAnExtension(t *testing.T) {
	db := extFixture(t)
	r, err := db.Query(t.Context(), Request{Command: "economics", Desktop: true, Inferred: true, Now: instant.Add(time.Hour)})
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]float64{}
	var order []string
	for _, e := range r.Ledger {
		order = append(order, e.Subscription)
		got[e.Subscription] = *e.Value.Used.Estimate
	}
	if want := []string{"claude", "opencode-go", "ext.acme.app", "ext.acme.pro"}; !slices.Equal(order, want) || got["ext.acme.pro"] != 1.04 || got["ext.acme.app"] != .3 {
		t.Error(order, got)
	}
	until := instant.Add(time.Hour)
	from := until.AddDate(0, 0, -3)
	r, err = db.Query(t.Context(), Request{Command: "report", Desktop: true, Now: until, From: &from, Until: &until})
	if err != nil {
		t.Fatal(err)
	}
	usd := map[string]float64{}
	for _, one := range r.Weekly.Subscriptions {
		usd[one.Subscription] = known(one.USD.Now)
	}
	if want := map[string]float64{"ext.acme.pro": 1.04, "ext.acme.app": .3, "opencode-go": .005, "claude": .007}; !reflect.DeepEqual(usd, want) {
		t.Error(usd)
	}
	// Without the adapter the usage is still there, and belongs to nobody.
	if _, err := db.db.ExecContext(t.Context(), "DELETE FROM ext_catalog"); err != nil {
		t.Fatal(err)
	}
	if got := read(t, db, Filter{Client: "ext.acme.app"}).Totals; got.Total != 1300 || got.Unassigned != 2 {
		t.Error(got)
	}
}
