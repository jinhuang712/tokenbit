package index

import (
	"database/sql"
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jinhuang712/tokenbit/src/adapter"
	"github.com/jinhuang712/tokenbit/src/meter"
)

func TestTheNewestReadingOfEachQuotaIsShown(t *testing.T) {
	db, reg := prepared(t)
	now := time.Now().UTC().Truncate(time.Millisecond)
	budget := func(at time.Time, used float64, reset time.Time) meter.Observation {
		o := spent(used)
		o.Origin, o.AsOf, o.Reset = "adapter_usage", at, reset
		return o
	}
	last, next := now.Add(-time.Minute), now.Add(24*time.Hour)
	list := []meter.Observation{budget(now.Add(-time.Hour), 90, last), budget(now.Add(-time.Second), 5, next), aWindow(instant, 10)}
	if err := told(t, db, reg, adapter.UsageResult{Mode: adapter.ModeIncremental, Observations: list, Complete: true}); err != nil {
		t.Fatal(err)
	}
	ask := func(at time.Time) ObservationView {
		t.Helper()
		r, err := db.Query(t.Context(), Request{Command: "windows", Now: at})
		if err != nil || len(r.Observations) != 1 {
			t.Fatalf("%+v %v", r.Observations, err)
		}
		return r.Observations[0]
	}
	if v := ask(now); *v.UsedPercent != 5 || !v.Reset.Equal(next) || v.Stale {
		t.Fatalf("%+v", v)
	}
	// A clock that is a little ahead does not make a reading old.
	if v := ask(now.Add(-time.Minute)); v.Stale {
		t.Fatalf("%+v", v)
	}
	if v := ask(now.Add(16 * time.Minute)); !v.Stale || v.Reason != "expired" {
		t.Fatalf("%+v", v)
	}
	r, err := db.Query(t.Context(), Request{Command: "discover", Now: now})
	if err != nil || !slices.ContainsFunc(r.Found, func(f Found) bool {
		return f.Subscription == "ext.acme.pro" && slices.Contains(f.Signs, signReading) && f.Last.Equal(list[1].AsOf)
	}) {
		t.Fatalf("the reading is no sign: %+v %v", r.Found, err)
	}
}

// budgetFrom is a reading of the budget of acme, taken in some way.
func budgetFrom(client, profile, origin string, age time.Duration, used float64) meter.Observation {
	o := spent(used)
	o.Client, o.Profile, o.Origin, o.AsOf = client, profile, origin, time.Now().UTC().Add(-age)
	return o
}

// keep has the index take readings as if an adapter had just given them.
func keep(t *testing.T, db *Store, list ...meter.Observation) {
	t.Helper()
	if err := db.withWriteTx(t.Context(), func(tx *sql.Tx) error { return writeObservations(t.Context(), tx, "extwin:acme:app:p", list) }); err != nil {
		t.Fatal(err)
	}
}

// spentOf lists what is used of each budget that a command shows.
func spentOf(t *testing.T, db *Store, f Filter) (used []float64) {
	t.Helper()
	r, err := db.Query(t.Context(), Request{Command: "windows", Filter: f})
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range r.Observations {
		used = append(used, *v.UsedAmount)
	}
	return used
}

// Two clients can read the quota of one account, and each is asked about alone.
func TestAFilterFindsTheReadingOfItsClient(t *testing.T) {
	db, _ := prepared(t)
	mine, other := budgetFrom("ext.acme.app", "p", "adapter_usage", 5*time.Minute, 10), budgetFrom("ext.acme.cli", "q", "adapter_usage", time.Minute, 20)
	mine.Account, other.Account = "one", "one"
	keep(t, db, mine, other)
	for _, tc := range []struct {
		filter Filter
		want   []float64
	}{
		{Filter{}, []float64{20}}, // it is one quota, and that is the later reading
		{Filter{Client: "ext.acme.app"}, []float64{10}}, {Filter{Client: "ext.acme.cli"}, []float64{20}},
		{Filter{Profile: "p"}, []float64{10}}, {Filter{Account: "one", Client: "ext.acme.app"}, []float64{10}}, {Filter{Client: "opencode"}, nil},
	} {
		if got := spentOf(t, db, tc.filter); !slices.Equal(got, tc.want) {
			t.Errorf("%+v shows %v, want %v", tc.filter, got, tc.want)
		}
	}
}

// What lies in files still holds when the online check of the same quota fails or
// ends, and is of no use once the check has something newer.
func TestAFailingCheckHidesNoReading(t *testing.T) {
	db := database(t)
	reg := registerAble(t, db, "acme", adapter.CapQuotaActive, adapter.CapQuotaLocal)
	save(t, db, change{key: "f", events: []meter.Event{event("a", 100, 0)}})
	b := quotaBinding{Source: acmeSource(), Grant: grantOf(reg)}
	b.Enabled, b.Code = true, "ok"
	state := func(code string) {
		t.Helper()
		b.Code = code
		if err := db.saveQuota(t.Context(), b, nil); err != nil {
			t.Fatal(err)
		}
	}
	state("ok")
	keep(t, db, budgetFrom("ext.acme.app", "p", "adapter_quota", 5*time.Minute, 10), budgetFrom("ext.acme.app", "p", "adapter:acme", time.Minute, 20))
	if got := spentOf(t, db, Filter{}); !slices.Equal(got, []float64{20}) {
		t.Fatalf("the later reading is not shown, but %v", got)
	}
	state("unauthorized")
	r, err := db.Query(t.Context(), Request{Command: "windows"})
	if err != nil || len(r.Observations) != 1 {
		t.Fatal(r.Observations, err)
	}
	if v := r.Observations[0]; *v.UsedAmount != 10 || v.Stale || v.Origin != "adapter_quota" {
		t.Fatalf("%+v", v)
	}
	// With nothing that holds, the later one says more.
	keep(t, db, budgetFrom("ext.acme.app", "p", "adapter_quota", time.Hour, 5))
	later := Request{Command: "windows", Now: time.Now().Add(20 * time.Minute)}
	if r, err = db.Query(t.Context(), later); err != nil || len(r.Observations) != 1 || *r.Observations[0].UsedAmount != 20 || !r.Observations[0].Stale {
		t.Fatalf("%+v %v", r.Observations, err)
	}
}

// A pool that has another name now is not told of for ever.
func TestAReadingIsForgottenLikeAnyOtherSign(t *testing.T) {
	db, _ := prepared(t)
	last, gone := budgetFrom("ext.acme.app", "p", "adapter_usage", signLife-time.Hour, 1), budgetFrom("ext.acme.app", "p", "adapter_usage", signLife+time.Hour, 2)
	last.Pool, gone.Pool = "last", "gone"
	keep(t, db, last, gone)
	if got := spentOf(t, db, Filter{}); !slices.Equal(got, []float64{1}) {
		t.Fatal(got)
	}
}

// A share that no number can hold would leave a command without any answer.
func TestAWildBudgetLeavesTheAnswerWhole(t *testing.T) {
	db, _ := prepared(t)
	wild, tiny := budgetFrom("ext.acme.app", "p", "adapter_usage", time.Minute, 1e307), budgetFrom("ext.acme.app", "p", "adapter_usage", time.Minute, 1e12)
	wild.Pool, wild.LimitAmount = "wild", new(1.0)
	tiny.Pool, tiny.LimitAmount = "tiny", new(5e-324)
	keep(t, db, wild, tiny)
	r, err := db.Query(t.Context(), Request{Command: "windows"})
	if err != nil || len(r.Observations) != 1 || r.Observations[0].Pool != "tiny" || r.Observations[0].UsedPercent != nil {
		t.Fatalf("%+v %v", r.Observations, err)
	}
	if _, err := json.Marshal(r); err != nil {
		t.Fatal(err)
	}
}

// An answer without anything of an adapter reads as it always did.
func TestWithoutAnAdapterNothingIsAdded(t *testing.T) {
	db := database(t)
	save(t, db, change{key: "f", events: []meter.Event{event("a", 100, 0)}})
	for _, command := range []string{"windows", "discover", "usage", "status", "economics", "models"} {
		r, err := db.Query(t.Context(), Request{Command: command, Now: time.Now().Truncate(time.Millisecond)})
		if err != nil {
			t.Fatal(command, err)
		}
		data, err := json.Marshal(r)
		if err != nil || strings.Contains(string(data), `"observations":[`) || strings.Contains(string(data), "quota_offers") || strings.Contains(string(data), `"adapter"`) {
			t.Fatalf("%s: %s %v", command, data, err)
		}
	}
}
