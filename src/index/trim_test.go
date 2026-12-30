package index

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jinhuang712/tokenbit/src/meter"
)

func ask(t *testing.T, db *Store, q Request) Report {
	t.Helper()
	q.Command, q.Now = "usage", instant.Add(48*time.Hour)
	r, err := db.Query(t.Context(), q)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func sessions(t *testing.T) *Store {
	t.Helper()
	db := database(t)
	var events []meter.Event
	for i, tokens := range []int64{30, 500, 20} {
		e := event(string(rune('a'+i)), tokens, 1)
		e.Session, e.Connection = "s"+e.ID, "default"
		e.At = instant.Add(time.Duration(i) * time.Hour)
		events = append(events, e)
	}
	save(t, db, change{key: "file", events: events})
	return db
}

func keys(rows []Group) string {
	var out []string
	for _, g := range rows {
		out = append(out, g.Key)
	}
	return strings.Join(out, " ")
}

func TestAnAnswerKeepsTheFirstRowsAndCountsTheRest(t *testing.T) {
	db := sessions(t)
	r := ask(t, db, Request{Group: "session", Limit: 2})
	if keys(r.Sessions) != "sc sb" || r.Omitted["sessions"] != 1 || r.Totals.Total != 550 {
		t.Fatal(keys(r.Sessions), r.Omitted, r.Totals)
	}
	if r = ask(t, db, Request{Group: "session", Limit: 1, Sort: "tokens"}); keys(r.Sessions) != "sb" {
		t.Fatal(keys(r.Sessions))
	}
	if r = ask(t, db, Request{Group: "session"}); len(r.Sessions) != 3 || r.Omitted != nil {
		t.Fatal(keys(r.Sessions), r.Omitted)
	}
}

func TestTheRequestsOfASessionAreCutByTheOrderAskedFor(t *testing.T) {
	db := database(t)
	var events []meter.Event
	for i, tokens := range []int64{30, 500, 20, 40} {
		e := event(string(rune('a'+i)), tokens, 1)
		e.At = instant.Add(time.Duration(i) * time.Hour)
		events = append(events, e)
	}
	save(t, db, change{key: "file", events: events})
	for order, want := range map[string][]int64{"recent": {20, 40}, "tokens": {500, 40}} {
		r := ask(t, db, Request{Session: events[0].Session, Limit: 2, Sort: order})
		var got []int64
		for _, e := range r.Events {
			got = append(got, e.Total)
		}
		if !slices.Equal(got, want) || r.Omitted["events"] != 2 {
			t.Errorf("%s: %v %v", order, got, r.Omitted)
		}
	}
}

func TestDaysAndHoursFollowTheLocalClock(t *testing.T) {
	old := time.Local
	time.Local = time.FixedZone("UTC+05:30", 19800)
	defer func() { time.Local = old }()
	db := database(t)
	midnight := time.Date(2026, 2, 2, 0, 0, 0, 0, time.Local)
	var events []meter.Event
	for i, minutes := range []int{-15, 0, 45, 60} {
		e := event(string(rune('a'+i)), 10, 1)
		e.At = midnight.Add(time.Duration(minutes) * time.Minute)
		events = append(events, e)
	}
	save(t, db, change{key: "file", events: events})
	days := ask(t, db, Request{Group: "day"}).Groups
	if keys(days) != "2026-02-02 2026-02-01" || days[0].Total != 30 || days[1].Total != 10 {
		t.Fatal(days)
	}
	hours := ask(t, db, Request{Group: "hour"}).Groups
	if keys(hours) != "2026-02-02T01:00+05:30 2026-02-02T00:00+05:30 2026-02-01T23:00+05:30" || hours[1].Count != 2 {
		t.Fatal(keys(hours))
	}
}

func TestAnEmptyAnswerSaysWhy(t *testing.T) {
	db := sessions(t)
	later := instant.Add(40 * time.Hour)
	for _, tc := range []struct {
		filter Filter
		want   string
	}{
		{Filter{}, ""},
		{Filter{Client: "claude", From: &later}, ""},
		{Filter{Model: "no-such-model", Client: "claude"}, hintNoMatch + "model."},
		{Filter{Subscription: "nope"}, hintNoMatch + "subscription."},
		{Filter{Subscription: "claude"}, hintInferred},
		{Filter{Subscription: "claude", Inferred: true}, ""},
	} {
		if got := strings.Join(ask(t, db, Request{Filter: tc.filter}).Hints, "|"); got != tc.want {
			t.Errorf("%+v: %q", tc.filter, got)
		}
	}
}

func TestComparisonLeavesTheSegmentsOut(t *testing.T) {
	answer := func(f Filter) Report {
		r := Report{Filter: f, Economics: &Economics{Pools: []PoolBudget{{Segments: make([]BudgetSegment, 2)}, {Segments: make([]BudgetSegment, 3)}}}}
		r.trim(Request{Command: "economics", Filter: f})
		return r
	}
	all := answer(Filter{})
	if all.Economics.Pools[0].Segments != nil || all.Omitted["segments"] != 5 || !slices.Equal(all.Hints, []string{hintCompare}) {
		t.Fatal(all.Omitted, all.Hints)
	}
	if one := answer(Filter{Subscription: "claude"}); len(one.Economics.Pools[1].Segments) != 3 || one.Omitted != nil || one.Hints != nil {
		t.Fatal(one.Omitted, one.Hints)
	}
	if inferred := answer(Filter{Inferred: true}); inferred.Hints != nil {
		t.Fatal(inferred.Hints)
	}
}
