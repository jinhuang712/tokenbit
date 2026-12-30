package index

import (
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/jinhuang712/tokenbit/src/meter"
)

// worthCase holds the readings and the requests of one subscription. Times
// are hours before now, and a request costs a dollar for each thousand tokens.
type worthCase struct {
	sub, client string
	readings    []worthReading
	requests    []worthRequest
}

type worthReading struct {
	ago     float64
	account string
	pool    string
	used    float64
	left    time.Duration // until the reset, zero when unreported
}

type worthRequest struct {
	ago     float64
	usd     int64
	creator string
	model   string
}

const worthModel = "unit"

func (c worthCase) report(t *testing.T, q Request) Report {
	t.Helper()
	q.Subscription = c.sub
	return c.reportAll(t, q)
}

// reportAll leaves the subscription open.
func (c worthCase) reportAll(t *testing.T, q Request) Report {
	t.Helper()
	at := func(ago float64) time.Time { return instant.Add(-time.Duration(ago * float64(time.Hour))) }
	var events []meter.Event
	for i, v := range c.requests {
		e := event(fmt.Sprint("e", i), v.usd*1000, 0)
		e.Client, e.Connection, e.At, e.Model, e.Creator = c.client, "default", at(v.ago), v.model, v.creator
		if e.Model == "" {
			e.Model = worthModel
		}
		events = append(events, e)
	}
	var windows []meter.Sample
	for _, v := range c.readings {
		s := meter.Sample{Client: c.client, Subscription: c.sub, Account: v.account, Pool: v.pool, Minutes: weekMinutes, AsOf: at(v.ago), Used: &v.used}
		if v.left > 0 {
			s.Reset, s.Fixed = s.AsOf.Add(v.left), true
		}
		windows = append(windows, s)
	}
	db := database(t)
	price := meter.Price{Model: worthModel, From: instant.AddDate(-1, 0, 0), Until: instant.AddDate(1, 0, 0), Input: 1e6, Output: 1e6}
	gemini := price
	gemini.Model = "gemini-unit"
	p := meter.Preferences{Prices: []meter.Price{price, gemini}}
	if err := db.commit(t.Context(), []change{{key: "fixture", events: events, windows: windows}}, Status{}, p, true); err != nil {
		t.Fatal(err)
	}
	q.Now, q.Inferred = instant, true
	r, err := db.Query(t.Context(), q)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func (c worthCase) expected(t *testing.T) *ExpectedValue {
	t.Helper()
	from := instant.Add(-time.Hour)
	r := c.report(t, Request{Command: "overview", Desktop: true, From: &from})
	if r.Expected == nil {
		t.Fatal("the page of a subscription has no estimate")
	}
	return r.Expected
}

func TestExpectedValueAddsTheAccounts(t *testing.T) {
	c := worthCase{sub: "claude", client: "claude", readings: []worthReading{
		{100, "one", "claude", 10, 0}, {80, "one", "claude", 60, 0}, // $100 for 50 points
		{70, "one", "claude", 5, 0}, {60, "one", "claude", 30, 0}, // $25 for 25 points
		{50, "two", "claude", 0, 0}, {20, "two", "claude", 40, 0}, // $20 for 40 points
		{19, "two", "claude", 1, 0}, {18, "two", "claude", 9, 0}, // too short to say anything
	}, requests: []worthRequest{{ago: 90, usd: 100}, {ago: 65, usd: 25}, {ago: 30, usd: 20}, {ago: 18.5, usd: 90}, {ago: .5, usd: 7}}}
	v := c.expected(t)
	// 125 dollars for 75 points, and 20 dollars for 40.
	checkAmount(t, "week", v.WeekUSD, 125/.75+20/.4)
	checkAmount(t, "period", v.PeriodUSD, (125/.75+20/.4)*31/7)
	if v.LowerBound || len(v.Accounts) != 2 {
		t.Fatalf("%+v", v)
	}
	if a := v.Accounts[0]; a.Account != "one" || a.Windows != 2 || a.Points != 75 || a.LowUSD != 100 || a.HighUSD != 200 {
		t.Errorf("%+v", a)
	}
	if v.Used.Count != 5 || *v.Used.Estimate != 242 {
		t.Errorf("the period used %d requests for %v dollars", v.Used.Count, *v.Used.Estimate)
	}
	checkAmount(t, "share", v.UsedShare, 242 / *v.PeriodUSD)
}

func TestExpectedValueFromOneReading(t *testing.T) {
	c := worthCase{sub: "google-ai-ultra", client: "antigravity", readings: []worthReading{
		{1, "login", "gemini", 50, 100 * time.Hour}, {1, "login", "claude-gpt", 20, 100 * time.Hour},
	}, requests: []worthRequest{
		{ago: 70, usd: 500, model: "gemini-unit"}, // before the window opened, 68 hours before the reading
		{ago: 40, usd: 30, model: "gemini-unit"}, {ago: 30, usd: 900}, {ago: .5, usd: 40, model: "gemini-unit"},
	}}
	v := c.expected(t)
	checkAmount(t, "week", v.WeekUSD, 60)
	if !v.LowerBound {
		t.Error("the pool that has no models of its own is missing from the estimate")
	}
}

func TestExpectedValueTellsAccountsApart(t *testing.T) {
	readings := []worthReading{
		{50, "one", "codex", 0, 0}, {10, "one", "codex", 50, 0},
		{40, "two", "codex", 0, 0}, {5, "two", "codex", 20, 0},
	}
	named := worthCase{sub: "chatgpt", client: "codex", readings: readings, requests: []worthRequest{{ago: 30, usd: 50, creator: "one"}, {ago: 20, usd: 10, creator: "two"}}}
	checkAmount(t, "named", named.expected(t).WeekUSD, 150)
	// Nobody knows which account a request without a name moved.
	unnamed := named
	unnamed.requests = []worthRequest{{ago: 30, usd: 50}, {ago: 20, usd: 10}}
	if v := unnamed.expected(t); v.WeekUSD != nil {
		t.Errorf("counted shared usage twice: %+v", v)
	}
}

func TestExpectedValueNeedsLocalUsage(t *testing.T) {
	c := worthCase{sub: "claude", client: "claude", readings: []worthReading{{50, "one", "claude", 0, 0}, {10, "one", "claude", 50, 0}}, requests: []worthRequest{{ago: 5, usd: 3}}}
	if r := c.report(t, Request{Command: "overview", Desktop: true, Model: worthModel}); r.Expected != nil {
		t.Errorf("one model stands for the whole quota: %+v", r.Expected)
	}
	if v := c.expected(t); v.WeekUSD != nil || v.PeriodUSD != nil || v.UsedShare != nil || v.LowerBound || v.Used.Count != 1 {
		t.Errorf("valued a quota that was used elsewhere: %+v", v)
	}
	c.requests = append(c.requests, worthRequest{ago: 20, usd: 10}, worthRequest{ago: 20, usd: 10, model: "unpriced"})
	if v := c.expected(t); v.WeekUSD == nil || *v.WeekUSD != 20 || !v.LowerBound {
		t.Errorf("usage without a price has to show: %+v", v)
	}
}

func TestExpectedValueBelowTheKnownUsage(t *testing.T) {
	// Most of the week went on another machine, so a dollar here moved it far.
	c := worthCase{sub: "chatgpt", client: "codex", readings: []worthReading{{30, "one", "codex", 10, 0}, {10, "one", "codex", 90, 0}}, requests: []worthRequest{{ago: 100, usd: 60}, {ago: 20, usd: 1}}}
	v := c.expected(t)
	checkAmount(t, "week", v.WeekUSD, 1/.8)
	if v.UsedShare != nil || !v.LowerBound || !v.Exceeded() {
		t.Errorf("used more than there was: %+v", v)
	}
	if days := c.ledger(t, Request{})[0].Days; days != nil {
		t.Errorf("drew a share that is not known: %+v", days)
	}
}

func TestEconomicsHoldsTheExpectedValue(t *testing.T) {
	c := worthCase{sub: "claude", client: "claude", readings: []worthReading{{50, "one", "claude", 0, 0}, {10, "one", "claude", 50, 0}}, requests: []worthRequest{{ago: 20, usd: 10}}}
	r := c.report(t, Request{Command: "economics"})
	checkAmount(t, "week", r.Expected.WeekUSD, 20)
	if !r.Expected.From.Equal(*r.Filter.From) || !r.Expected.End.Equal(r.Economics.End) {
		t.Errorf("another period: %+v", r.Expected)
	}
	if r := c.report(t, Request{Command: "economics", BillingCycle: 2}); r.Expected.WeekUSD != nil {
		t.Error("a past period borrowed later readings")
	}
}

// A few hours round to no days, so there is no whole to have used a part of.
func TestExpectedValueOfAFewHours(t *testing.T) {
	from, until := instant.Add(-3*time.Hour), instant.Add(time.Hour)
	before := worthRequest{ago: 20, usd: 10}
	for name, requests := range map[string][]worthRequest{
		"no usage":     {before},
		"priced usage": {before, {ago: 1, usd: 5}},
	} {
		c := worthCase{sub: "claude", client: "claude", readings: []worthReading{{50, "one", "claude", 0, 0}, {10, "one", "claude", 50, 0}}, requests: requests}
		r := c.report(t, Request{Command: "economics", From: &from, Until: &until})
		v := r.Expected
		if int(v.Used.Count) != len(requests)-1 || v.WeekUSD == nil || v.PeriodUSD != nil || v.UsedShare != nil || v.LowerBound || v.Exceeded() {
			t.Errorf("%s: %+v", name, v)
		}
		if _, err := json.Marshal(r); err != nil {
			t.Error(name, err)
		}
	}
}

// A page of the first day alone still says what the whole cycle used.
func TestAPartOfTheCycleKeepsItsUsage(t *testing.T) {
	cycle := billingPeriod(instant, 1, 0)
	second := MidnightAfter(cycle.from, 1)
	morning := func(day time.Time) float64 { return instant.Sub(day.Add(10 * time.Hour)).Hours() }
	c := worthCase{sub: "claude", client: "claude", requests: []worthRequest{{ago: morning(cycle.from), usd: 3}, {ago: morning(second), usd: 4}}}
	for _, v := range []struct {
		name        string
		from, until time.Time
		usd         float64
	}{{"the first day", cycle.from, second, 3}, {"the second day", second, MidnightAfter(second, 1), 4}, {"the cycle", cycle.from, instant, 7}} {
		r := c.report(t, Request{Command: "overview", Desktop: true, From: &v.from, Until: &v.until})
		checkAmount(t, v.name, r.Totals.Estimate, v.usd)
		if used := r.Expected.Used; used.Count != 2 || *used.Estimate != 7 {
			t.Errorf("%s: the cycle used %d requests for %v dollars", v.name, used.Count, *used.Estimate)
		}
	}
}
