package index

import (
	"testing"
	"time"

	"github.com/jinhuang712/tokenbit/src/adapter"
	"github.com/jinhuang712/tokenbit/src/meter"
)

// A clock that was wrong for an hour must not decide what is left for a year.
func TestAReadingFromTheFutureGivesWay(t *testing.T) {
	db, reg := prepared(t)
	reading := func(at time.Time, left float64) {
		t.Helper()
		o := meter.Observation{
			Kind: meter.ObservationBalance, Adapter: "acme", Origin: "adapter_usage", Client: "ext.acme.app", Profile: "p", Account: "acme-current",
			Subscription: "ext.acme.pro", Pool: "main", AsOf: at.UTC(), Currency: "USD", Remaining: &left,
		}
		if err := told(t, db, reg, adapter.UsageResult{Mode: adapter.ModeIncremental, Observations: []meter.Observation{o}, Complete: true}); err != nil {
			t.Fatal(err)
		}
	}
	left := func() float64 {
		t.Helper()
		list, err := db.ExtObservations(t.Context())
		if err != nil || len(list) != 1 {
			t.Fatal(list, err)
		}
		return *list[0].Remaining
	}
	reading(time.Now().AddDate(1, 0, 0), 99) // as if the clock had been a year ahead
	reading(time.Now(), 3)
	if left() != 3 {
		t.Fatal("the reading of next year stays:", left())
	}
	reading(time.Now().Add(-time.Hour), 5)
	if left() != 3 {
		t.Fatal("an older one takes its place:", left())
	}
}

// aWindow is a reading of a window that ends in two days.
func aWindow(at time.Time, used float64) meter.Observation {
	return meter.Observation{
		Kind: meter.ObservationWindow, Adapter: "acme", Origin: "adapter_usage", Client: "ext.acme.app", Profile: "p", Account: "acme-current", Subscription: "ext.acme.pro",
		Pool: "main", AsOf: at, Reset: instant.Add(48 * time.Hour), Minutes: 10080, UsedPercent: &used, FixedReset: true,
	}
}

// The next snapshot takes the place of the requests. The pace at which the quota
// of a week is used up is measured from a reading a day before.
func TestASnapshotKeepsTheReadingsOfBefore(t *testing.T) {
	db, reg := prepared(t)
	var readings []meter.Sample
	for i, used := range []float64{10, 12, 20, 40} {
		o := aWindow(instant.Add(time.Duration(i)*10*time.Hour), used)
		sample, ok := o.ToSample()
		if !ok {
			t.Fatal(o)
		}
		readings = append(readings, sample)
		page := adapter.UsageResult{Mode: adapter.ModeSnapshot, Events: []meter.Event{usageEvent("1", int64(i+5))}, Observations: []meter.Observation{o}, Complete: true}
		if err := told(t, db, reg, page); err != nil {
			t.Fatal(err)
		}
	}
	wantReadings(t, db, extSource{"acme", "ext.acme.app", "p"}, len(readings))
	if got := read(t, db, Filter{Client: "ext.acme.app"}).Totals; got.Total != 8 {
		t.Fatal("the requests of before stay", got)
	}
	now := readings[3].AsOf
	all, last := meter.Forecast(readings, time.Time{}, now), meter.Forecast(readings[3:], time.Time{}, now)
	r, err := db.Query(t.Context(), Request{Command: "windows", Now: now})
	if err != nil || len(r.Windows) != 1 || all.Rate == last.Rate {
		t.Fatal(r.Windows, all.Rate, last.Rate, err)
	}
	if w := r.Windows[0]; w.Rate != all.Rate || w.Reason != all.Reason {
		t.Fatalf("a forecast of %v an hour (%s), want %v (%s)", w.Rate, w.Reason, all.Rate, all.Reason)
	}
}

func wantReadings(t *testing.T, db *Store, src extSource, want int) {
	t.Helper()
	for file, n := range map[string]int{"extwin:" + src.adapter + ":" + src.client + ":" + src.profile: want, src.file(): 0} {
		var got int
		if err := db.db.QueryRowContext(t.Context(), "SELECT count(*) FROM windows WHERE file=?", file).Scan(&got); err != nil || got != n {
			t.Fatalf("%s has %d readings, want %d (%v)", file, got, n, err)
		}
	}
}
