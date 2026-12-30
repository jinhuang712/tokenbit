package index

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jinhuang712/tokenbit/src/meter"
)

func routed(e meter.Event, provider, connection string) meter.Event {
	e.Provider, e.Connection = provider, connection
	return e
}

type routeCopies struct {
	name                 string
	bindings             []meter.Binding
	login, custom        string // the account that the copy names
	unmeasured, activity bool   // of the custom copy, or of both
	account, basis       string
}

func (c routeCopies) events() (login, custom meter.Event) {
	login, custom = routed(event("same", 10, 0), "anthropic", "default"), routed(event("same", 10, 0), "unknown", "custom-endpoint")
	login.Account, custom.Account = c.login, c.custom
	if c.activity {
		login.NoUsage, login.Tokens = true, meter.Event{}.Tokens
	}
	if c.activity || c.unmeasured {
		custom.NoUsage, custom.Tokens = true, meter.Event{}.Tokens
	}
	return login, custom
}

func (c routeCopies) check(t *testing.T, db *Store) {
	t.Helper()
	r := read(t, db, Filter{Session: "s"})
	if len(r.Events) != 1 {
		t.Fatalf("%+v", r.Events)
	}
	e := r.Events[0]
	if e.Provider != "unknown" || e.Connection != "conflicting" || e.Subscription != "unknown" || e.Kind != "unknown" || e.Binding != "conflicting_copies" {
		t.Fatalf("%+v", e)
	}
	if e.Account != c.account || e.AccountBasis != c.basis || (c.basis == "request_account") != (e.RequestAccount == "payer") {
		t.Fatalf("account %s by %s, receipt %q", e.Account, e.AccountBasis, e.RequestAccount)
	}
	for _, sub := range []string{"claude", "deepseek"} {
		if got := read(t, db, Filter{Subscription: sub, Inferred: true}).Totals; got.Count+got.Activity != 0 {
			t.Fatalf("counted for %s: %+v", sub, got)
		}
	}
	// Neither copy is a sign of the login any more.
	r, err := db.Query(t.Context(), Request{Command: "discover", Now: instant.Add(time.Hour)})
	if err != nil || len(c.bindings) == 0 && len(r.Found) != 0 || len(r.Routes) != 1 || r.Routes[0].Candidate != "" {
		t.Fatal(r.Found, r.Routes, err)
	}
}

func TestCopiesOfAnAnswerWithDifferentRoutes(t *testing.T) {
	rule := meter.Binding{Client: "claude", Connection: "default", From: instant, Target: "work", Subscription: "claude", Kind: "included"}
	receipt := rule
	receipt.RequestAccount, receipt.Target = "payer", "payer"
	for _, c := range []routeCopies{
		{name: "no evidence", account: "unknown", basis: "no_account_evidence"},
		{name: "a rule for the login", bindings: []meter.Binding{rule}, account: "unknown", basis: "conflicting_copies"},
		{name: "one payer", login: "payer", custom: "payer", account: "payer", basis: "request_account"},
		{name: "one payer with a rule", bindings: []meter.Binding{receipt}, login: "payer", custom: "payer", account: "payer", basis: "request_account"},
		{name: "one copy names the payer", bindings: []meter.Binding{receipt}, login: "payer", account: "payer", basis: "request_account"},
		{name: "two payers", login: "payer", custom: "another", account: "unknown", basis: "conflicting_request_accounts"},
		{name: "a copy without usage", bindings: []meter.Binding{rule}, unmeasured: true, account: "unknown", basis: "conflicting_copies"},
		{name: "no copy with usage", bindings: []meter.Binding{rule}, activity: true, account: "unknown", basis: "conflicting_copies"},
	} {
		for _, keys := range [][2]string{{"a", "b"}, {"b", "a"}} {
			t.Run(c.name+", the login in "+keys[0], func(t *testing.T) {
				db := database(t)
				prefs := meter.Preferences{Bindings: c.bindings}
				commit := func(ch ...change) {
					t.Helper()
					status := Status{Used: []Use{{"claude", "default", instant}}}
					if err := db.commit(t.Context(), ch, status, prefs, len(ch) == 0); err != nil {
						t.Fatal(err)
					}
				}
				login, custom := c.events()
				commit() // takes in the rules
				commit(change{key: keys[0], events: []meter.Event{login}})
				commit(change{key: keys[1], events: []meter.Event{custom}})
				c.check(t, db)
				// Without the other copy, the login has it back.
				commit(change{key: keys[1], replace: true})
				if e := read(t, db, Filter{Session: "s"}).Events[0]; e.Provider != "anthropic" || e.Connection != "default" || len(c.bindings) != 0 && e.Subscription != "claude" {
					t.Fatalf("alone: %+v", e)
				}
			})
		}
	}
}

func TestCopiesWithOneRouteKeepTheirPlan(t *testing.T) {
	db := database(t)
	rule := meter.Binding{Client: "claude", Connection: "custom-endpoint", From: instant, Subscription: "deepseek", Kind: "extra"}
	one := routed(event("same", 10, 0), "unknown", "custom-endpoint")
	other := one
	other.NoCache = true
	if err := db.commit(t.Context(), []change{{key: "a", events: []meter.Event{one}}, {key: "b", events: []meter.Event{other}}}, Status{}, meter.Preferences{Bindings: []meter.Binding{rule}}, true); err != nil {
		t.Fatal(err)
	}
	if e := read(t, db, Filter{Session: "s"}).Events[0]; e.Connection != "custom-endpoint" || e.Subscription != "deepseek" || e.Binding != "local_binding" {
		t.Fatalf("%+v", e)
	}
}

// OpenCode names the answers of Anthropic by a connection of its own, so the
// same answer in both tools is no contradiction.
func TestAnotherToolIsNoOtherRoute(t *testing.T) {
	db := database(t)
	own := routed(event("claude:shared", 10, 0), "anthropic", "default")
	theirs := routed(event("claude:shared", 10, 0), "anthropic", "anthropic")
	theirs.Client, theirs.NoCache = "opencode", true
	save(t, db, change{key: "b", events: []meter.Event{own}}, change{key: "a", events: []meter.Event{theirs}})
	r := read(t, db, Filter{Subscription: "claude", Inferred: true})
	if e := read(t, db, Filter{Session: "s"}).Events; r.Totals.Count != 1 || len(e) != 1 || e[0].Client != "claude" || e[0].Connection != "default" {
		t.Fatalf("%+v %+v", r.Totals, e)
	}
}

// The parts of one answer can come with several reads of its log.
func TestPartsOfAnAnswerWithDifferentRoutes(t *testing.T) {
	for _, unmeasured := range []bool{false, true} {
		db := database(t)
		used := uses{}
		add := func(provider, connection string, minute int) meter.Event {
			t.Helper()
			e := routed(event("same", 10, 0), provider, connection)
			e.At = instant.Add(time.Duration(minute) * time.Minute)
			if e.Revised = e.At; unmeasured {
				e.NoUsage, e.Tokens, e.Revised = true, meter.Event{}.Tokens, time.Time{}
			}
			used.note(e.Client, e.Connection, e.At)
			written, err := db.commitScan(t.Context(), commitParams{batch: []change{{key: "log", events: []meter.Event{e}}}, state: Status{Used: used.list()}})
			if err != nil {
				t.Fatal(err)
			}
			used = usesOf(written)
			return read(t, db, Filter{Session: "s"}).Events[0].Event
		}
		if e := add("anthropic", "default", 5); e.Connection != "default" || used.list()[0].Connection != "default" {
			t.Fatalf("%+v %v", e, used)
		}
		// Rows need not come in the order of their times.
		for _, next := range [][2]string{{"unknown", "custom-endpoint"}, {"anthropic", "default"}} {
			if e := add(next[0], next[1], 3); e.Provider != "unknown" || e.Connection != "conflicting" {
				t.Fatalf("unmeasured %t, after %s: %+v", unmeasured, next, e)
			}
			if got := used.list(); len(got) != 1 || got[0].Connection != "conflicting" {
				t.Fatal("a use that no request shows", got)
			}
		}
	}
}

// The scanner notes what it reads. Only a commit that can put a connection out
// of use looks at the ledger, and the scanner then takes its answer.
func TestUseFollowsTheLedger(t *testing.T) {
	db := database(t)
	save(t, db) // the first commit takes in the prices
	a, err := db.loadScanner(t.Context(), func() {})
	if err != nil {
		t.Fatal(err)
	}
	flush := func(ch change) []Use {
		t.Helper()
		p := &updatePass{scanner: &a, mode: scanHot}
		p.appendBatchChange(stream{}, ch)
		if err := p.flush(t.Context()); err != nil {
			t.Fatal(err)
		}
		again, err := db.loadScanner(t.Context(), func() {})
		if err != nil || !slices.Equal(again.used.list(), a.used.list()) || !slices.Equal(a.status.Used, a.used.list()) {
			t.Fatal("memory and index differ", again.used, a.used, err)
		}
		return a.used.list()
	}
	st := stream{Client: "claude"}
	login, custom := routed(event("one", 10, 0), "anthropic", "default"), routed(event("one", 10, 0), "unknown", "custom-endpoint")
	a.used.note("claude", "noted", instant)
	if got := flush(change{key: "log", state: st, events: []meter.Event{login}}); len(got) != 2 || got[0].Connection != "default" || got[1].Connection != "noted" {
		t.Fatal("an append needs no look at the ledger", got)
	}
	if got := flush(change{key: "log", state: st, replace: true, events: []meter.Event{custom}}); len(got) != 1 || got[0].Connection != "custom-endpoint" {
		t.Fatal("the old route stays in use", got)
	}
	later := custom
	later.ID, later.At = "two", instant.Add(time.Hour)
	if got := flush(change{key: "log", state: st, events: []meter.Event{later}}); len(got) != 1 || !got[0].Last.Equal(later.At) {
		t.Fatal(got)
	}
	if got := flush(change{key: "copy", state: st, events: []meter.Event{login}}); len(got) != 2 || got[0].Connection != "conflicting" || got[1].Connection != "custom-endpoint" {
		t.Fatal("a copy that contradicts puts both out of use", got)
	}
}

// What a failed commit noted is gone with it once the index is loaded again.
func TestFailedCommitLeavesUseAsItWas(t *testing.T) {
	db := database(t)
	login := routed(event("one", 10, 0), "anthropic", "default")
	st := stream{Client: "claude"}
	load := func() scanner {
		t.Helper()
		a, err := db.loadScanner(t.Context(), func() {})
		if err != nil {
			t.Fatal(err)
		}
		return a
	}
	flush := func(a *scanner, ch change) error {
		p := &updatePass{scanner: a, mode: scanHot}
		p.appendBatchChange(stream{}, ch)
		return p.flush(t.Context())
	}
	a := load()
	if err := flush(&a, change{key: "log", state: st, events: []meter.Event{login}}); err != nil {
		t.Fatal(err)
	}
	before := load()
	custom := routed(event("one", 10, 0), "unknown", "custom-endpoint")
	for _, ch := range []change{{key: "log", state: st, replace: true}, {key: "copy", state: st}} {
		a = load()
		ch.events = []meter.Event{custom, {Client: "claude"}} // the second has no ID
		if err := flush(&a, ch); err == nil {
			t.Fatal("expected a rollback")
		}
		if again := load(); !slices.Equal(again.used.list(), before.used.list()) || len(again.states) != 1 || len(again.used) != 1 {
			t.Fatal(again.used, before.used)
		}
	}
	a = load()
	if err := flush(&a, change{key: "log", state: st, replace: true, events: []meter.Event{custom}}); err != nil {
		t.Fatal(err)
	}
	if got := load().used.list(); len(got) != 1 || got[0].Connection != "custom-endpoint" {
		t.Fatal(got)
	}
}

// Each commit of a first reading asks for the uses, so that must not read or
// sort the ledger.
func TestUsesAreFoundThroughTheirIndex(t *testing.T) {
	db := database(t)
	rows, err := db.db.QueryContext(t.Context(), "EXPLAIN QUERY PLAN "+nextUseSQL, "")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	var plan []string
	for rows.Next() {
		var id, parent, unused int
		var step string
		if err := rows.Scan(&id, &parent, &unused, &step); err != nil {
			t.Fatal(err)
		}
		plan = append(plan, step)
	}
	if err := rows.Err(); err != nil || len(plan) != 1 || !strings.Contains(plan[0], "SEARCH ledger USING INDEX ledger_use") {
		t.Fatalf("%q %v", plan, err)
	}
}
