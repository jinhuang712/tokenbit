package index

import (
	"testing"
	"time"

	"github.com/jinhuang712/tokenbit/internal/meter"
)

func TestCodexReplayAcrossFiles(t *testing.T) {
	for _, reverse := range []bool{false, true} {
		db := database(t)
		at := instant.Add(time.Hour)
		a := event("r:copy", 100, 0)
		a.Client, a.Basis, a.Profile, a.NoCache = "codex", "response", "main", true
		b := a
		b.At, b.NoCache, b.Cached, b.Project, b.Model = at, false, 40, "elsewhere", "unknown-price"
		early := meter.Binding{Client: a.Client, Connection: a.Connection, Profile: a.Profile, From: instant, Until: at, Target: "before", Kind: "included", Subscription: "chatgpt"}
		late := early
		late.From, late.Until, late.Target = at, time.Time{}, "after"
		prefs := meter.Preferences{Bindings: []meter.Binding{early, late}}
		commit := func(ch change) {
			t.Helper()
			if err := db.commit(t.Context(), []change{ch}, Status{}, prefs, true); err != nil {
				t.Fatal(err)
			}
		}
		orig, copy := change{key: "orig", events: []meter.Event{a}}, change{key: "copy", events: []meter.Event{b}}
		if reverse {
			commit(copy)
			commit(orig)
		} else {
			commit(orig)
			commit(copy)
		}
		period := Filter{Session: a.Session, From: &instant, Until: &at}
		first := read(t, db, period)
		if first.Totals.Total != 100 || first.Totals.Cached != 40 || first.Totals.Count != 1 || len(first.Events) != 1 {
			t.Fatalf("first period: %+v", first.Totals)
		}
		merged := first.Events[0]
		if merged.Account != "before" || merged.Project != a.Project || merged.Model != a.Model || !merged.At.Equal(instant) || merged.NoCache || merged.Cached != 40 || merged.Estimate == nil || *merged.Estimate != *first.Totals.Estimate {
			t.Fatalf("merged %+v", merged)
		}
		if r := read(t, db, Filter{From: &at}); r.Totals.Count != 0 {
			t.Fatalf("moved to later cycle %+v", r.Totals)
		}
		r, err := db.Query(t.Context(), Request{Command: "overview", Desktop: true, Now: instant.Add(2 * time.Hour)})
		if err != nil {
			t.Fatal(err)
		}
		var sum int64
		for _, g := range r.Days {
			if g.Total > 0 && !g.Last.Equal(instant) {
				t.Fatalf("wrong trend hour %+v", g)
			}
			sum += g.Total
		}
		if sum != 100 {
			t.Fatalf("trend counted %d", sum)
		}
		a.Account, b.Account = "A", "B"
		commit(change{key: "orig", replace: true, events: []meter.Event{a}})
		commit(change{key: "copy", replace: true, events: []meter.Event{b}})
		if r := read(t, db, period); r.Totals.Ambiguous != 100 || r.Events[0].Account != "unknown" {
			t.Fatalf("lost conflicting account %+v", r)
		}
		commit(change{key: "orig", replace: true})
		if r := read(t, db, Filter{From: &at}); r.Totals.Total != 100 {
			t.Fatalf("did not recover after deletion %+v", r.Totals)
		}
	}
}

func TestResponseProfilesIndependentOfDiscoveryOrder(t *testing.T) {
	for _, reverse := range []bool{false, true} {
		db := database(t)
		original := event("r:with-profiles", 80, 0)
		original.Client, original.Basis, original.Profile, original.NoCache = "codex", "response", "home", true
		other := original
		other.Profile, other.NoCache, other.Cached, other.At = "work", false, 60, original.At.Add(time.Hour)
		p := meter.Preferences{}
		for _, profile := range []string{"home", "work"} {
			p.Bindings = append(p.Bindings, meter.Binding{Client: "codex", Profile: profile, Connection: original.Connection, From: instant, Target: "payer-" + profile, Kind: "included", Subscription: "chatgpt"})
		}
		collect := func() Report {
			t.Helper()
			sources := []meter.Event{original, other}
			if reverse {
				sources[0], sources[1] = sources[1], sources[0]
			}
			for _, e := range sources {
				if err := db.commit(t.Context(), []change{{key: e.Profile, replace: true, events: []meter.Event{e}}}, Status{}, p, true); err != nil {
					t.Fatal(err)
				}
			}
			return read(t, db, Filter{Session: original.Session})
		}
		r := collect()
		if len(r.Events) != 1 || r.Totals.Ambiguous != 80 || r.Events[0].Profile != "multiple" || r.Events[0].Account != "unknown" {
			t.Fatal("conflicting profiles", r.Events)
		}
		other.Account = "receipt"
		r = collect()
		if len(r.Events) != 1 || r.Events[0].Account != "receipt" || r.Events[0].AccountBasis != "request_account" || r.Events[0].Subscription != "unknown" || !r.Events[0].At.Equal(instant) || r.Totals.Cached != 60 {
			t.Fatal("lost direct payer", r.Events)
		}
	}
}
