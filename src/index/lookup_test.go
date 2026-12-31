package index

import (
	"database/sql"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jinhuang712/tokenbit/src/meter"
)

// queryPlan has the steps in which SQLite would answer a query.
func queryPlan(t *testing.T, db *Store, query string, args ...any) []string {
	t.Helper()
	rows, err := db.db.QueryContext(t.Context(), "EXPLAIN QUERY PLAN "+query, args...)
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
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return plan
}

// A month has a hundred thousand requests, and few of them belong to one plan.
// For all plans at once, SQLite prefers to go through the month.
func TestThePlansAreLookedUp(t *testing.T) {
	db := database(t)
	from, until := instant.AddDate(0, -1, 0), instant
	picked := Filter{Subscriptions: "chatgpt,claude", Inferred: true}
	picked.PickAccount("claude", "someone")
	for name, c := range map[string]struct {
		filter Filter
		uses   []string
	}{
		"one plan":             {Filter{Subscription: "claude"}, []string{"ledger_paid_by"}},
		"two plans":            {Filter{Subscriptions: "chatgpt,claude"}, []string{"ledger_paid_by"}},
		"one that is inferred": {Filter{Subscription: "claude", Inferred: true}, []string{"ledger_paid_by", "ledger_use"}},
		"an account of one":    {picked, []string{"ledger_paid_by", "ledger_use"}},
	} {
		c.filter.From, c.filter.Until = &from, &until
		clause, args := c.filter.clause()
		plan := queryPlan(t, db, "SELECT sum(total) FROM ledger"+clause, args...)
		for _, index := range c.uses {
			if !slices.ContainsFunc(plan, func(step string) bool { return strings.Contains(step, "USING INDEX "+index) }) {
				t.Errorf("%s: %s is not used: %q", name, index, plan)
			}
		}
		if slices.ContainsFunc(plan, func(step string) bool {
			return strings.Contains(step, "SCAN") || strings.Contains(step, "ledger_time")
		}) {
			t.Errorf("%s: goes through all requests: %q", name, plan)
		}
	}
}

// The plan of a client applies to all its connections but the ones that belong
// elsewhere, and to no other client whose name begins alike.
func TestAClientAloneStandsForItsOtherConnections(t *testing.T) {
	db := database(t)
	routes := [][2]string{{"antigravity", "home"}, {"antigravity", "work"}, {"antigravity", "zeta"}, {"antigravity-cli", "home"}, {"codex", "home"}}
	var events []meter.Event
	for _, route := range routes {
		e := event(route[0]+" "+route[1], 1, 0)
		e.Client, e.Connection, e.Session = route[0], route[1], e.ID
		events = append(events, e)
	}
	if err := db.commit(t.Context(), []change{{key: "s", events: events}}, Status{}, meter.Preferences{}, true); err != nil {
		t.Fatal(err)
	}
	catalog := meter.Catalog{Candidates: []meter.CandidateRule{
		{Client: "antigravity", Connection: "work", Subscription: "b"}, {Client: "antigravity", Subscription: "a"}, {Client: "codex", Connection: "home", Subscription: "a"},
	}}
	for picked, want := range map[string][]string{
		"a": {"antigravity home", "antigravity zeta", "codex home"}, "b": {"antigravity work"}, "a,b": {"antigravity home", "antigravity work", "antigravity zeta", "codex home"}, "c": nil,
	} {
		clause, args := Filter{Subscriptions: picked, Inferred: true, catalog: &catalog}.clause()
		if got := texts(t, db, "SELECT session FROM ledger"+clause+" ORDER BY session", args...); !slices.Equal(got, want) {
			t.Errorf("%s has %q, not %q", picked, got, want)
		}
		for _, route := range routes {
			of := catalog.Candidate(route[0], route[1])
			if in := of != "" && slices.Contains(strings.Split(picked, ","), of); in != slices.Contains(want, route[0]+" "+route[1]) {
				t.Errorf("the catalog has another answer for %q", route)
			}
		}
	}
}

func texts(t *testing.T, db *Store, query string, args ...any) []string {
	t.Helper()
	rows, err := db.db.QueryContext(t.Context(), query, args...)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	var out []string
	for rows.Next() {
		var v string
		if err := rows.Scan(&v); err != nil {
			t.Fatal(err)
		}
		out = append(out, v)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

// readingsFixture has a reading every hour of a day for each of two accounts,
// in two files, and one account with a reading after that day alone.
func readingsFixture(t *testing.T) *Store {
	t.Helper()
	db := database(t)
	var changes []change
	for i, file := range []string{"a", "b"} {
		ch := change{key: file}
		for _, account := range []string{"one", "two"} {
			for hour := range 24 {
				v := weekReading(account, 0, float64(hour))
				v.Client, v.AsOf = "client "+file, instant.Add(time.Duration(hour)*time.Hour+time.Duration(i)*time.Microsecond)
				v.Reset = instant.AddDate(0, 0, 5)
				ch.windows = append(ch.windows, v)
			}
		}
		late := weekReading("late", 0, 1)
		late.AsOf, late.Reset = instant.AddDate(0, 0, 2), instant.AddDate(0, 0, 5)
		ch.windows = append(ch.windows, late)
		changes = append(changes, ch)
	}
	if err := db.commit(t.Context(), changes, Status{}, meter.Preferences{}, true); err != nil {
		t.Fatal(err)
	}
	return db
}

func TestEachScopeIsListedOnce(t *testing.T) {
	db := readingsFixture(t)
	from, until := instant.Add(3*time.Hour), instant.Add(20*time.Hour)
	err := db.withReadTx(t.Context(), func(tx *sql.Tx) error {
		for client, want := range map[string]int{"": 2, "client b": 2, "client c": 0} {
			list, err := listWindowScopes(t.Context(), tx, until, buildWindowSQLFilter(Filter{Client: client}, windowQueryOptions{}))
			if err != nil {
				return err
			}
			if len(list) != want || !slices.IsSortedFunc(list, func(a, b windowSeriesScope) int { return strings.Compare(a.scope, b.scope) }) {
				t.Errorf("%q has the scopes %+v", client, list)
			}
			for _, v := range list {
				if v.latest != until.UnixMilli() {
					t.Errorf("the latest reading is of %v", time.UnixMilli(v.latest))
				}
			}
		}
		for account, want := range map[string]int{"": 2, "two": 1, "late": 0} {
			sizes, err := loadScopeCounts(t.Context(), tx, seriesQuery{Account: account, From: &from, Until: &until})
			if err != nil {
				return err
			}
			if len(sizes) != want || slices.ContainsFunc(sizes, func(v scopeCount) bool { return v.count != 2*17 }) {
				t.Errorf("%q has the scopes %+v", account, sizes)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// A listed request names its copy in another file, and the same request as
// OpenCode saw it when it used Claude Code.
func TestAListedRequestNamesItsCopies(t *testing.T) {
	db := database(t)
	of := func(id, client, session, mirror string, links ...string) meter.Event {
		e := event(id, 10, 0)
		e.Client, e.Session, e.MirrorSession, e.MirrorIDs = client, session, mirror, links
		return e
	}
	save(t, db, change{key: "a", events: []meter.Event{of("claude:1", "claude", "s", "", "u1", "u2")}},
		change{key: "b", events: []meter.Event{of("claude:1", "claude", "s", "", "u1")}},
		change{key: "o", events: []meter.Event{
			of("opencode:1", "opencode", "o1", "s", "u1"), of("opencode:2", "opencode", "o2", "another session", "u1"), of("opencode:3", "opencode", "o1", "s", "u3"),
		}})
	r := read(t, db, Filter{Session: "s"})
	if len(r.Events) != 1 || r.Events[0].File != "a" {
		t.Fatalf("%+v", r.Events)
	}
	var got []string
	for _, v := range r.Events[0].Evidence {
		got = append(got, v.File+" "+v.ID)
	}
	if want := []string{"b claude:1", "o opencode:1"}; !slices.Equal(got, want) {
		t.Errorf("it names %q, not %q", got, want)
	}
}
