package index

import (
	"testing"
	"time"

	"github.com/jinhuang712/tokenbit/src/meter"
)

// goReport is OpenCode Go on the plan given: 3 dollars of one model and one
// of another here, and a fifth of the month gone by the official reading.
func goReport(t *testing.T, plan string, gauge bool) *ExpectedValue {
	t.Helper()
	p := meter.Preferences{Plans: map[string]string{"opencode-go": plan}}
	if plan == "" {
		p.Plans = nil
	}
	return goQuery(t, p, gauge, Request{Command: "overview", Desktop: true, Subscription: "opencode-go"}).Expected
}

func goQuery(t *testing.T, p meter.Preferences, gauge bool, q Request) Report {
	t.Helper()
	used, reset := 20.0, instant.Add(10*24*time.Hour)
	price := meter.Price{From: instant.AddDate(-1, 0, 0), Until: instant.AddDate(1, 0, 0), Input: 1e6, Output: 1e6}
	var events []meter.Event
	for id, model := range map[string]string{"a": "deepseek-v4.1-flash", "b": "kimi-k3", "c": "a-model-without-a-limit"} {
		e := event(id, 1000, 0)
		if id == "a" {
			e.Input, e.Total = 3000, 3000
		}
		e.Client, e.Connection, e.Model, e.At = "opencode", "opencode-go", model, instant.AddDate(0, 0, -40)
		events = append(events, e)
		price.Model = model
		p.Prices = append(p.Prices, price)
	}
	c := change{key: "fixture", events: events}
	if gauge {
		month := meter.Sample{Period: "monthly", Client: "opencode", Subscription: "opencode-go", Account: "go", Pool: "go", Minutes: 31 * 24 * 60, AsOf: instant.Add(-time.Minute), Reset: reset, Fixed: true, Used: &used}
		c.windows = []meter.Sample{month}
		for hours, used := range map[int]float64{-12: 0, 12: 50} { // half of a week for the five dollars
			week := month
			week.Period, week.Minutes, week.Used = "weekly", weekMinutes, &used
			week.AsOf, week.Reset, week.Fixed = instant.AddDate(0, 0, -40).Add(time.Duration(hours)*time.Hour), time.Time{}, false
			c.windows = append(c.windows, week)
		}
	}
	db := database(t)
	if err := db.commit(t.Context(), []change{c}, Status{}, p, true); err != nil {
		t.Fatal(err)
	}
	q.Now, q.Inferred = instant, true
	r, err := db.Query(t.Context(), q)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestExpectedValueFromPublishedLimits(t *testing.T) {
	// Go allows 100 dollars of the first model or 15 of the second, so three
	// dollars and one take 3/100 and 1/15 of the month.
	want := 4 / (3./100 + 1./15)
	v := goReport(t, "go", true)
	checkAmount(t, "month", v.PeriodUSD, want)
	checkAmount(t, "week", v.WeekUSD, want/2)
	checkAmount(t, "share", v.UsedShare, .2)
	if end := instant.Add(10 * 24 * time.Hour); !v.ByLimits() || !v.QuotaMonth || !v.End.Equal(end) || !v.From.Equal(end.Local().AddDate(0, -1, 0)) {
		t.Errorf("the month of the reading is the period: %+v", v)
	}
	if len(v.Models) != 2 || v.Models[0] != "deepseek-v4.1-flash" || v.Used.Count != 0 {
		t.Errorf("%+v", v)
	}
	checkAmount(t, "go-plus", goReport(t, "go-plus", true).PeriodUSD, 4/(3./200+1./60))
	// Without a reading the share is what this machine used.
	local := goReport(t, "go", false)
	checkAmount(t, "local share", local.UsedShare, 0)
	if billing := billingPeriod(instant, 1, 0); !local.ByLimits() || local.QuotaMonth || !local.From.Equal(billing.from) || !local.End.Equal(billing.end) {
		t.Errorf("without a reading the period is the billing cycle: %+v", local)
	}
	if v := goReport(t, "", true); v.ByLimits() || v.PeriodUSD != nil {
		t.Errorf("guessed the plan: %+v", v)
	}
}

func TestQuotaMonthInEconomics(t *testing.T) {
	p := meter.Preferences{Plans: map[string]string{"opencode-go": "go"}}
	month := goQuery(t, p, true, Request{Command: "economics", Subscription: "opencode-go"})
	if v := month.Expected; !v.ByLimits() || !v.QuotaMonth || !v.End.Equal(instant.Add(10*24*time.Hour)) {
		t.Errorf("%+v", v)
	}
	if v := goQuery(t, p, true, Request{Command: "economics", BillingCycle: 1, Subscription: "opencode-go"}).Expected; v.ByLimits() || v.QuotaMonth {
		t.Errorf("the running month stands for a past billing cycle: %+v", v)
	}
	// A range that was asked for keeps its dates, though it is still running.
	from, until := instant.AddDate(0, 0, -41), instant.AddDate(0, 0, 2)
	r := goQuery(t, p, true, Request{Command: "economics", Subscription: "opencode-go", From: &from, Until: &until})
	v := r.Expected
	if r.Economics.Basis != rangeCustom || v.Basis != basisReadings || v.QuotaMonth || v.Models != nil || !v.From.Equal(from) || !v.End.Equal(until) || v.Used.Count != 3 {
		t.Fatalf("%+v", v)
	}
	checkAmount(t, "week", v.WeekUSD, 10)
	checkAmount(t, "range", v.PeriodUSD, 10*43./7)
	checkAmount(t, "share", v.UsedShare, 5 / *v.PeriodUSD)
}

func TestTheOfficialMonthBeginsInAShortOne(t *testing.T) {
	at := func(text string) time.Time {
		when, err := time.ParseInLocation("2006-01-02 15:04:05.000000000", text, time.Local)
		if err != nil {
			t.Fatal(err)
		}
		return when
	}
	for end, from := range map[string]string{
		"2027-03-31 00:00:00.000000000": "2027-02-28 00:00:00.000000000",
		"2028-03-31 00:00:00.000000000": "2028-02-29 00:00:00.000000000",
		"2027-03-31 12:34:56.000000789": "2027-02-28 12:34:56.000000789",
		"2027-03-29 12:00:00.000000000": "2027-02-28 12:00:00.000000000",
		"2027-05-31 23:59:59.000000000": "2027-04-30 23:59:59.000000000",
		"2027-01-31 12:00:00.000000000": "2026-12-31 12:00:00.000000000",
		"2027-01-12 09:30:00.000000000": "2026-12-12 09:30:00.000000000",
	} {
		var w meter.Window
		w.Reset = at(end).UTC()
		limits := planLimits{gauge: &w}
		if got := limits.period(period{}); !got.end.Equal(at(end)) || !got.from.Equal(at(from)) || got.from.Location() != time.Local {
			t.Errorf("the month to %s begins %v, want %s", end, got.from, from)
		}
	}
}

// A reading from before a confirmed reset tells when another month ends.
func TestAConfirmedResetEndsTheOfficialMonth(t *testing.T) {
	used := 20.0
	w := meter.Window{Reason: "expired", Stale: true}
	w.Subscription, w.Period, w.Used, w.Reset = "opencode-go", "monthly", &used, instant.Add(time.Hour)
	r := Report{Windows: []meter.Window{w}}
	if r.monthlyGauge(Filter{Subscription: "opencode-go"}, instant) == nil {
		t.Error("an old reading still tells the month")
	}
	r.Windows[0].Reason = "awaiting_reset_observation"
	if got := r.monthlyGauge(Filter{Subscription: "opencode-go"}, instant); got != nil {
		t.Errorf("%+v", got)
	}
}

// The official month is the one that the pace and the cycle go by, also when it
// began on a day that its end lacks. A confirmed reset does not shorten it.
func TestQuotaMonthBeginsAtTheResetBefore(t *testing.T) {
	p := meter.Preferences{Plans: map[string]string{"opencode-go": "go"}, Resets: []meter.Reset{
		{At: noonOf(2, 9), Kind: "manual", Account: "mine", Subscription: "opencode-go", Pool: "go", Minutes: 31 * 24 * 60, Before: 90},
	}}
	e := event("a", 1000, 0)
	e.Client, e.Connection, e.Model, e.At = "opencode", "opencode-go", "kimi-k3", noonOf(1, 29)
	p.Prices = []meter.Price{{Model: e.Model, From: noonOf(1, 1), Until: noonOf(12, 1), Input: 1e6, Output: 1e6}}
	db := database(t)
	readings := []meter.Sample{monthReading(noonOf(1, 20), noonOf(1, 31)), monthReading(noonOf(2, 21), noonOf(2, 28))}
	if err := db.commit(t.Context(), []change{{key: "go", events: []meter.Event{e}, windows: readings}}, Status{}, p, true); err != nil {
		t.Fatal(err)
	}
	r, err := db.Query(t.Context(), Request{Desktop: true, Subscription: "opencode-go", Inferred: true, Now: noonOf(2, 21)})
	if err != nil {
		t.Fatal(err)
	}
	// The request of 29 January is of the month before.
	if v := r.Expected; !v.QuotaMonth || !v.From.Equal(noonOf(1, 31)) || !v.End.Equal(noonOf(2, 28)) || v.Used.Count != 0 {
		t.Errorf("%+v", v)
	}
}
