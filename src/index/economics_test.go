package index

import (
	"errors"
	"math"
	"testing"
	"time"

	"github.com/jinhuang712/tokenbit/src/meter"
	"github.com/jinhuang712/tokenbit/src/quota"
)

func checkAmount(t *testing.T, name string, actual *float64, want float64) {
	t.Helper()
	if actual == nil {
		t.Fatalf("%s missing, want %v", name, want)
	}
	if math.Abs(*actual-want) > 1e-6 {
		t.Fatalf("%s = %v, want %v", name, *actual, want)
	}
}

func TestEconomicsResetAndOverlappingWindows(t *testing.T) {
	db := database(t)
	start := instant
	at := start.Add(time.Hour)
	now := at.Add(time.Hour)
	a, b := event("first", 1243000, 0), event("second", 587000, 0)
	a.At, b.At = start.Add(time.Minute), at
	for _, e := range []*meter.Event{&a, &b} {
		e.Client, e.Provider, e.Account, e.Profile, e.Model = "codex", "openai", "personal", "main", "unit"
	}
	p := meter.Preferences{
		Prices:   []meter.Price{{Model: "unit", From: start, Until: now, Input: 1000000, Output: 1000000}},
		Bindings: []meter.Binding{{Client: "codex", Connection: "a", RequestAccount: "personal", Subscription: "chatgpt", Kind: "included", From: start}},
		Payments: []meter.Payment{{At: start, Account: "personal", Subscription: "chatgpt", Kind: "subscription", Cents: 20000}},
	}
	var windows []meter.Sample
	for _, minutes := range []int64{300, 10080} {
		for _, v := range []struct {
			t   time.Time
			pct float64
		}{{start, 0}, {at.Add(-time.Second), 84}, {now.Add(-time.Second), 40}} {
			windows = append(windows, meter.Sample{Client: "codex", Profile: "main", Subscription: "chatgpt", Account: "personal", Pool: "codex", Minutes: minutes, Fixed: true, AsOf: v.t, Reset: start.Add(time.Duration(minutes) * time.Minute), Used: &v.pct})
		}
		p.Resets = append(p.Resets, meter.Reset{At: at, Kind: "paid", Account: "personal", Subscription: "chatgpt", Pool: "codex", Minutes: minutes, Before: 85, After: 0})
	}
	p.Resets[0].Cents = 5000
	status := Status{Sources: []Source{{Client: "codex", Profile: "main", Status: "ready"}}}
	changes := []change{{key: "fixture", events: []meter.Event{a, b}, windows: windows}, {key: "copy", events: []meter.Event{b}}}
	load := func() Report {
		t.Helper()
		if err := db.commit(t.Context(), changes, status, p, true); err != nil {
			t.Fatal(err)
		}
		r, err := db.Query(t.Context(), Request{Command: "economics", Now: now, Filter: Filter{Subscription: "chatgpt", Account: "personal", From: &start, Until: &now}})
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	r := load()
	e := r.Economics
	if r.Totals.Total != 1830000 || len(e.Pools) != 2 || len(e.Resets) != 2 {
		t.Fatalf("totals %+v pools %v", r.Totals, len(e.Pools))
	}
	checkAmount(t, "payments", e.PaidUSD, 250)
	checkAmount(t, "reset fee", e.ResetUSD, 50)
	checkAmount(t, "multiple", e.Multiple, 1830./250)
	for _, pool := range e.Pools {
		if len(pool.Segments) != 2 || pool.Consumed != 125 || pool.Restored != 85 || pool.Forfeited != 15 {
			t.Fatalf("pool %+v", pool)
		}
		first, last := pool.Segments[0], pool.Segments[1]
		if first.Usage.Total != 1243000 || last.Usage.Total != 587000 || first.Calibration.Count != 1 || last.Calibration.Count != 1 || first.RemainingUSD != nil || last.Status != "estimated" {
			t.Fatalf("segments %+v", pool.Segments)
		}
		checkAmount(t, "effective", pool.Effective, 185)
		checkAmount(t, "utilization", pool.Utilization, 125./185)
		checkAmount(t, "old full", first.CapacityUSD, 1243./0.85)
		checkAmount(t, "new full", last.CapacityUSD, 1467.5)
		checkAmount(t, "remaining", last.RemainingUSD, 880.5)
		checkAmount(t, "effective usd", pool.EffectiveUSD, 2710.5)
		checkAmount(t, "effective tokens", pool.EffectiveTokens, 2710500)
	}
	past, err := db.Query(t.Context(), Request{Command: "economics", Now: now.AddDate(0, 1, 0), Filter: Filter{Subscription: "chatgpt", Account: "personal", From: &start, Until: &now}})
	if err != nil || len(past.Economics.Pools) != 2 || len(past.Windows) > 0 {
		t.Fatal("historical query", err)
	}
	for _, pool := range past.Economics.Pools {
		checkAmount(t, "historical effective", pool.EffectiveUSD, 2710.5)
		if pool.Segments[1].RemainingUSD != nil || pool.Segments[1].RemainingTokens != nil {
			t.Fatal("historical balance presented as current")
		}
	}
	p.Resets[0].Cents = 0
	if e = load().Economics; e.Multiple != nil || e.MissingFees != 1 {
		t.Fatal("missing fee treated as free")
	}
	p.Prices = nil
	last := load().Economics.Pools[0].Segments[1]
	if last.Status != "partial_prices" || last.RemainingUSD != nil || last.RemainingTokens == nil {
		t.Fatalf("missing price %+v", last)
	}
	p.Resets = nil
	if e = load().Economics; e.Pools[0].Effective != nil || e.Pools[0].Restored != 0 || e.Pools[0].Segments[1].RemainingTokens != nil {
		t.Fatal("inferred a reset purchase")
	}
}

func TestBudgetShortMonthAndHistoricalIsolation(t *testing.T) {
	db := database(t)
	now := time.Date(2028, 3, 31, 17, 0, 0, 0, time.Local)
	p := meter.Preferences{BillingDays: map[string]int{"default": 1, "chatgpt": 2, "chatgpt:personal": 31}}
	if err := db.commit(t.Context(), nil, Status{}, p, true); err != nil {
		t.Fatal(err)
	}
	q := Request{Command: "economics", Now: now, BillingCycle: 1, Account: "personal", Subscription: "chatgpt"}
	r, err := db.Query(t.Context(), q)
	if err != nil || r.Filter.From.Day() != 29 || r.Filter.Until.Day() != 31 || r.Economics.Day != 31 || r.Economics.PaidUSD != nil || len(r.Windows) != 0 {
		t.Fatalf("billing cycle %+v %v", r.Filter, err)
	}
	q.BillingCycle = 2
	r, err = db.Query(t.Context(), q)
	if err != nil || r.Filter.From.Day() != 31 || r.Filter.Until.Day() != 29 {
		t.Fatal(r.Filter, err)
	}
	q.BillingCycle = MaxBillingCycleOffset
	if r, err = db.Query(t.Context(), q); err != nil || r.Filter.From.Year() != 2018 {
		t.Fatal(r.Filter, err)
	}
	q.BillingCycle++
	if _, err = db.Query(t.Context(), q); !errors.Is(err, ErrFilter) {
		t.Fatal("too far back:", err)
	}
}

func TestManualResetInvalidatesGaugeAndClaim(t *testing.T) {
	db := database(t)
	now := time.Now().UTC().Truncate(time.Second)
	used := 85.
	a := meter.Sample{Client: "codex", Profile: "main", Subscription: "chatgpt", Account: "personal", Pool: "codex", Minutes: 300, Fixed: true, AsOf: now.Add(-time.Minute), Reset: now.Add(time.Hour), Used: &used}
	p := meter.Preferences{}
	status := Status{Sources: []Source{{Client: "codex", Profile: "main", Status: "ready"}}}
	saveGauge := func() meter.Window {
		t.Helper()
		if err := db.commit(t.Context(), []change{{key: "file", windows: []meter.Sample{a}}}, status, p, true); err != nil {
			t.Fatal(err)
		}
		r, err := db.Query(t.Context(), Request{Command: "windows", Now: now})
		if err != nil || len(r.Windows) != 1 {
			t.Fatal(r.Windows, err)
		}
		return r.Windows[0]
	}
	w := saveGauge()
	if ok, err := db.Claim(t.Context(), w, "manual"); !ok || err != nil {
		t.Fatal(err)
	}
	a.Reset = a.Reset.Add(time.Second)
	if !saveGauge().Muted {
		t.Fatal("lost mute on rounding drift")
	}
	p.Resets = []meter.Reset{{At: now.Add(-time.Second), Kind: "manual", Account: "personal", Subscription: "chatgpt", Pool: "codex", Minutes: 300, Before: 85}}
	if w = saveGauge(); !w.Stale || w.Muted || w.Reason != "awaiting_reset_observation" {
		t.Fatal(w)
	}
	slot := quota.State{Source: quota.Source{Client: "codex", Profile: "main", Subscription: "chatgpt", Account: "personal"}}
	if _, until, err := db.localCodex(t.Context(), slot, now); err != nil || !until.IsZero() {
		t.Fatal("pre-reset log deferred RPC", until, err)
	}
	a.AsOf, used = now, 3
	if w = saveGauge(); w.Stale || w.Muted || w.Rate != 0 {
		t.Fatal(w)
	}
}

func TestBudgetFreshOriginAndCreditScope(t *testing.T) {
	db := database(t)
	_, src := quotaFixture(t, db, "codex")
	now := instant.Add(time.Hour)
	at := now.Add(-time.Minute)
	reset := now.Add(time.Hour)
	log := []meter.Sample{src.Sample("codex", instant, reset, 300, 0), src.Sample("codex", now.Add(-2*time.Minute), reset, 300, 30)}
	status := Status{Sources: []Source{{Client: "codex", Profile: src.Profile, Status: "ready"}}}
	if err := db.commit(t.Context(), []change{{key: "logs", windows: log}}, status, meter.Preferences{}, true); err != nil {
		t.Fatal(err)
	}
	rpc := []meter.Sample{src.Sample("codex", at, reset, 300, 35)}
	binding := quotaBinding{State: quota.State{Source: src, Enabled: true}}
	binding.Record(at, quota.Result{Samples: rpc, Inventory: &quota.Inventory{AsOf: at, Available: 2, ResetType: "codexRateLimits"}})
	if err := db.saveQuota(t.Context(), binding, rpc); err != nil {
		t.Fatal(err)
	}
	q := Request{Command: "economics", Now: now, Subscription: "chatgpt", From: &instant, Until: &now}
	read := func() Report {
		t.Helper()
		r, err := db.Query(t.Context(), q)
		if err != nil || len(r.Economics.Pools) != 1 || len(r.Quota) != 1 || len(r.Windows) != 1 {
			t.Fatal(err, r)
		}
		return r
	}
	r := read()
	if p := r.Economics.Pools[0]; p.Origin != "codex_rpc" || p.Segments[0].Samples != 1 || p.Segments[0].Stale || p.Segments[0].CapacityUSD != nil {
		t.Fatalf("mixed origins %+v", p)
	}
	if r.Quota[0].CreditsFor(rpc[0], now) == nil {
		t.Fatal("missing fresh credit")
	}
	record := meter.Reset{At: now.Add(-30 * time.Second), Kind: "manual", Account: src.Account, Subscription: src.Subscription, Pool: "codex", Minutes: 300, Before: 35}
	after := event("at-reset", 120, 10)
	after.Client, after.Profile, after.Account, after.At = "codex", src.Profile, src.Account, record.At
	p := meter.Preferences{Resets: []meter.Reset{record}, Bindings: []meter.Binding{{From: instant, Client: after.Client, RequestAccount: src.Account, Subscription: "chatgpt", Kind: "included", Connection: after.Connection}}}
	if err := db.commit(t.Context(), []change{{key: "posted", events: []meter.Event{after}}}, status, p, true); err != nil {
		t.Fatal(err)
	}
	r = read()
	if r.Quota[0].Inventory.Fresh(now) || !r.Windows[0].Stale || r.Economics.Pools[0].Segments[1].Status != "waiting_for_observation" {
		t.Fatal("old readings survived confirmed reset")
	}
	waiting := r.Economics.Pools[0].Segments[1]
	if waiting.Usage.Total != 120 || waiting.Calibration.Count != 0 || waiting.RemainingUSD != nil || waiting.Closing != nil || waiting.CapacityTokens != nil {
		t.Fatalf("waiting period %+v", waiting)
	}
	q.Client = "codex"
	if _, err := db.Query(t.Context(), q); err != ErrFilter {
		t.Fatal("inconsistent economics filters accepted")
	}
}

func TestGoBudgetRequiresEachWindow(t *testing.T) {
	db := database(t)
	_, src := quotaFixture(t, db, "opencode")
	now := instant.Add(time.Hour)
	at := now.Add(-time.Second)
	var gauges []meter.Sample
	for i, minutes := range []int64{300, 10080, 44640} {
		w := src.Sample("go", at, now.Add(time.Hour), minutes, []float64{20, 50, 90}[i])
		w.Period = []string{"5h", "weekly", "monthly"}[i]
		gauges = append(gauges, w)
	}
	b := quotaBinding{State: quota.State{Source: src, Enabled: true}}
	b.Record(at, quota.Result{Samples: gauges})
	if err := db.saveQuota(t.Context(), b, gauges); err != nil {
		t.Fatal(err)
	}
	q := Request{Command: "economics", Now: now, Filter: Filter{Account: src.Account, Subscription: "opencode-go"}, GoPlan: "go", GoModel: "glm-5.3"}
	r, err := db.Query(t.Context(), q)
	if err != nil || r.Economics.Allowance.LimitingWindow != "monthly" {
		t.Fatal(err, r.Economics)
	}
	checkAmount(t, "Go allowance", r.Economics.Allowance.AvailableUSD, 20)
	q.Now = now.Add(time.Hour)
	if r, err = db.Query(t.Context(), q); err != nil || r.Economics.Allowance.AvailableUSD != nil || r.Economics.Allowance.Reason != "stale_window" {
		t.Fatal("old estimate still available", err)
	}
}

func TestConflictingLatestGaugeDoesNotExposeOlderValue(t *testing.T) {
	db := database(t)
	_, src := quotaFixture(t, db, "codex")
	end := instant.Add(time.Hour)
	a := src.Sample("codex", instant, end, 300, 10)
	b := src.Sample("codex", instant.Add(time.Minute), end, 300, 11)
	c := src.Sample("codex", instant.Add(time.Minute), end, 300, 12)
	if err := db.commit(t.Context(), []change{{key: "log", windows: []meter.Sample{a, b}}, {key: "other", windows: []meter.Sample{c}}}, Status{Sources: []Source{{Client: "codex", Profile: src.Profile, Status: "ready"}}}, meter.Preferences{}, true); err != nil {
		t.Fatal(err)
	}
	r, err := db.Query(t.Context(), Request{Command: "windows", Now: instant.Add(time.Minute * 2)})
	if err != nil || len(r.Windows) != 1 || !r.Windows[0].Stale || r.Windows[0].Reason != "ambiguous_window" {
		t.Fatal(err, r.Windows)
	}
}

func TestBudgetReadingOrderAndAmbiguity(t *testing.T) {
	db := database(t)
	_, src := quotaFixture(t, db, "codex")
	now := instant.Add(10 * time.Minute)
	at := now.Add(-time.Second)
	schedule := now.Add(time.Hour)
	first := src.Sample("codex", instant, schedule, 300, 0)
	latest := src.Sample("codex", at.Add(50*time.Microsecond), schedule, 300, 26)
	prior := src.Sample("codex", at, schedule, 300, 25)
	status := Status{Sources: []Source{{Client: src.Client, Profile: src.Profile, Status: "ready"}}}
	load := func(a, b meter.Sample) Report {
		t.Helper()
		changes := []change{{key: "a", windows: []meter.Sample{first, a}, replace: true}, {key: "b", windows: []meter.Sample{b}, replace: true}}
		if err := db.commit(t.Context(), changes, status, meter.Preferences{}, true); err != nil {
			t.Fatal(err)
		}
		r, err := db.Query(t.Context(), Request{Command: "economics", Now: now, Filter: Filter{Account: src.Account, Subscription: "chatgpt", From: &instant, Until: &now}})
		if err != nil || len(r.Windows) != 1 || len(r.Economics.Pools) != 1 {
			t.Fatal(r, err)
		}
		return r
	}
	r := load(latest, prior)
	part := r.Economics.Pools[0].Segments[0]
	if part.Stale || part.Closing == nil || *part.Closing != 26 || r.Windows[0].Used == nil || *r.Windows[0].Used != 26 {
		t.Fatalf("order %+v %+v", part, r.Windows)
	}
	prior.AsOf = latest.AsOf
	r = load(latest, prior)
	part = r.Economics.Pools[0].Segments[0]
	if !part.Stale || part.Closing != nil || part.Opening == nil || *part.Opening != 0 || part.Status != "uncertain_boundary" || r.Windows[0].Remaining != nil || r.Economics.Pools[0].Effective != nil {
		t.Fatalf("ambiguity %+v %+v", part, r.Windows)
	}
}

func TestScheduledZeroGaugeIncludesFirstResponse(t *testing.T) {
	db := database(t)
	_, src := quotaFixture(t, db, "codex")
	reset := instant.Add(time.Hour)
	next := reset.Add(5 * time.Hour)
	now := reset.Add(time.Hour)
	data := []meter.Sample{
		src.Sample("codex", instant, reset, 300, 92),
		src.Sample("codex", reset.Add(time.Millisecond), next, 300, 0),
		src.Sample("codex", now.Add(-time.Minute), next, 300, 25),
	}
	a, b, c := event("prior", 5, 0), event("first", 100, 10), event("second", 200, 20)
	a.At, b.At, c.At = reset.Add(-time.Millisecond), reset, now.Add(-time.Minute)
	for _, e := range []*meter.Event{&a, &b, &c} {
		e.Client, e.Profile, e.Account = "codex", src.Profile, src.Account
	}
	prefs := meter.Preferences{Bindings: []meter.Binding{{Client: "codex", Connection: "a", Kind: "included", RequestAccount: src.Account, Subscription: src.Subscription, From: instant}}}
	status := Status{Sources: []Source{{Client: "codex", Profile: src.Profile, Status: "ready"}}}
	if err := db.commit(t.Context(), []change{{key: "data", events: []meter.Event{a, b, c}, windows: data}}, status, prefs, true); err != nil {
		t.Fatal(err)
	}
	r, err := db.Query(t.Context(), Request{Command: "economics", Now: now, Subscription: src.Subscription, From: &instant, Until: &now})
	if err != nil || len(r.Economics.Pools) != 1 {
		t.Fatal(err, r)
	}
	parts := r.Economics.Pools[0].Segments
	if len(parts) != 2 || parts[0].Usage.Total != 5 || parts[1].Usage.Total != 300 || parts[1].Calibration.Total != 300 || parts[1].Reason != "scheduled" {
		t.Fatalf("at boundary %+v", parts)
	}
	checkAmount(t, "remaining", parts[1].RemainingTokens, 900)
}

func TestUnreportedScheduleHasNoEffectiveCapacity(t *testing.T) {
	db := database(t)
	_, src := quotaFixture(t, db, "codex")
	now := instant.Add(2 * time.Minute)
	rows := []meter.Sample{src.Sample("codex", instant, time.Time{}, 300, 0), src.Sample("codex", instant.Add(time.Minute), time.Time{}, 300, 20)}
	status := Status{Sources: []Source{{Client: "codex", Profile: src.Profile, Status: "ready"}}}
	if err := db.commit(t.Context(), []change{{key: "file", windows: rows}}, status, meter.Preferences{}, true); err != nil {
		t.Fatal(err)
	}
	r, err := db.Query(t.Context(), Request{Command: "economics", Now: now, Subscription: src.Subscription})
	if err != nil || len(r.Economics.Pools) != 1 {
		t.Fatal(err, r)
	}
	p := r.Economics.Pools[0]
	if p.Effective != nil || p.Utilization != nil || p.Segments[0].Reason == "inferred_start" || p.Segments[0].Status != "unverified_reset" {
		t.Fatalf("unreported schedule %+v", p)
	}
}
