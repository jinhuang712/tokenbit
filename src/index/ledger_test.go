package index

import (
	"reflect"
	"testing"
	"time"

	"github.com/jinhuang712/tokenbit/src/meter"
)

func (c worthCase) ledger(t *testing.T, q Request) []LedgerEntry {
	t.Helper()
	q.Command, q.Desktop = "economics", true
	return c.reportAll(t, q).Ledger
}

func TestLedgerDividesThePeriod(t *testing.T) {
	c := worthCase{sub: "claude", client: "claude", readings: []worthReading{
		{100, "one", "claude", 10, 0}, {80, "one", "claude", 60, 0}, // $100 for 50 points
		{50, "two", "claude", 0, 0}, {20, "two", "claude", 40, 0}, // $20 for 40 points
	}, requests: []worthRequest{
		{ago: 120, usd: 3}, // before any reading: the first account that was read
		{ago: 90, usd: 100},
		{ago: 60, usd: 5}, // between the two: still the one that was read last
		{ago: 30, usd: 20}, {ago: .5, usd: 7}, {ago: .4, usd: 1, creator: "one"},
	}}
	entries := c.ledger(t, Request{})
	if len(entries) != 1 || entries[0].Subscription != "claude" || len(entries[0].Accounts) != 2 || entries[0].Unnamed != 0 || !entries[0].ByReadings {
		t.Fatalf("%+v", entries)
	}
	e := entries[0]
	for i, want := range []struct {
		usd, week float64
		count     int64
	}{{109, 200, 4}, {27, 50, 2}} {
		a := e.Accounts[i]
		if a.USD != want.usd || a.Count != want.count || a.Priced != want.count {
			t.Errorf("%+v, want %+v", a, want)
		}
		checkAmount(t, "week", a.WeekUSD, want.week)
		checkAmount(t, "period", a.PeriodUSD, want.week*period{e.Value.From, e.Value.End}.days()/7)
	}
	last := e.Days[len(e.Days)-1]
	if first := e.Days[0]; !first.Day.Equal(e.Value.From) || !last.Day.Equal(localDay(instant)) || last.USD != 136 {
		t.Errorf("%+v to %+v", first, last)
	}
	checkAmount(t, "share", &last.Share, *e.Value.UsedShare)
}

// The ledger adds the usage of a period up from the parts of its owners. That is
// the same usage that every other page and the command line tell of.
func TestLedgerAddsUpToTheUsage(t *testing.T) {
	c := worthCase{sub: "claude", client: "claude", requests: []worthRequest{
		{ago: 90, usd: 100}, {ago: 30, usd: 20, creator: "one"}, {ago: 30, usd: 3}, {ago: .5, usd: 7, creator: "two"}, {ago: .4, usd: 1, model: "no price"},
	}}
	e := c.ledger(t, Request{})[0]
	usage := c.report(t, Request{Command: "usage", From: &e.Value.From}).Totals
	if usage.Count != 5 || usage.Priced != 4 || !reflect.DeepEqual(e.Value.Used, usage) {
		t.Errorf("the ledger has %+v, the usage is %+v", e.Value.Used, usage)
	}
}

// What an account used above its estimate makes that of the plan too low as well,
// even where the other accounts keep the plan below it.
func TestLedgerOfAnAccountAboveItsEstimate(t *testing.T) {
	c := worthCase{sub: "chatgpt", client: "codex", readings: []worthReading{
		{30, "one", "codex", 10, 0}, {10, "one", "codex", 90, 0},
		{25, "two", "codex", 0, 0}, {5, "two", "codex", 50, 0},
	}, requests: []worthRequest{{ago: 100, usd: 60, creator: "one"}, {ago: 20, usd: 1, creator: "one"}, {ago: 15, usd: 200, creator: "two"}}}
	e := c.ledger(t, Request{})[0]
	if len(e.Accounts) != 2 || !e.Accounts[0].Exceeded() || e.Accounts[1].Exceeded() || e.Value.Exceeded() || !e.Value.LowerBound || !e.Value.AccountOver {
		t.Errorf("%+v of %+v", e.Accounts, e.Value)
	}
}

func TestLedgerKeepsWhatNobodyClaims(t *testing.T) {
	c := worthCase{sub: "claude", client: "claude", readings: []worthReading{
		{50, "one", "claude", 0, 0}, {10, "one", "claude", 50, 0},
		{40, "two", "claude", 0, 0}, {5, "two", "claude", 20, 0},
	}, requests: []worthRequest{{ago: 45, usd: 9}, {ago: 30, usd: 50}}}
	e := c.ledger(t, Request{})[0]
	if e.Unnamed != 50 || len(e.Accounts) != 1 || e.Accounts[0].Account != "one" || e.Accounts[0].USD != 9 {
		t.Fatalf("%+v", e)
	}
}

func TestLedgerOfAnotherPeriod(t *testing.T) {
	c := worthCase{sub: "claude", client: "claude", requests: []worthRequest{{ago: 24 * 20, usd: 50}, {ago: 1, usd: 9}}}
	r := c.reportAll(t, Request{Command: "economics", Desktop: true, BillingCycle: 1})
	want := billingPeriod(instant, 1, 1)
	if len(r.Ledger) != 1 || !r.Filter.From.Equal(want.from) || !r.Filter.Until.Equal(want.end) || *r.Ledger[0].Value.Used.Estimate != 50 {
		t.Fatalf("%v to %v: %+v", r.Filter.From, r.Filter.Until, r.Ledger)
	}
	if r := c.reportAll(t, Request{Command: "economics", Desktop: true, BillingCycle: 5}); r.Ledger != nil || !r.Filter.From.Equal(billingPeriod(instant, 1, 5).from) {
		t.Errorf("%v: %+v", r.Filter.From, r.Ledger)
	}
	if e := r.Ledger[0]; e.Value.PeriodUSD != nil || e.Days != nil || e.Paid != nil {
		t.Errorf("no reading, so no estimate: %+v", e)
	}
}

func TestLedgerFollowsTheOfficialMonth(t *testing.T) {
	p := meter.Preferences{Plans: map[string]string{"opencode-go": "go"}, Payments: []meter.Payment{
		{Subscription: "opencode-go", At: instant.Add(-time.Hour), Cents: 1000, Kind: "subscription"},
	}}
	entries := goQuery(t, p, true, Request{Command: "economics", Desktop: true}).Ledger
	if len(entries) != 1 || !entries[0].Value.ByLimits() || !entries[0].Value.QuotaMonth || len(entries[0].Days) != 1 || entries[0].Paid == nil || *entries[0].Paid != 10 {
		t.Fatalf("%+v", entries)
	}
	last := entries[0].Days[0]
	checkAmount(t, "share", &last.Share, .2)
	checkAmount(t, "spent", &last.USD, .2**entries[0].Value.PeriodUSD)
}

func TestBillingRangeKeepsToShortMonths(t *testing.T) {
	day := func(text string) time.Time {
		at, err := time.ParseInLocation(time.DateOnly, text, time.Local)
		if err != nil {
			t.Fatal(err)
		}
		return at
	}
	for _, c := range []struct {
		now         string
		day, before int
		from, end   string
	}{
		{"2026-12-22", 15, 0, "2026-12-15", "2027-01-15"},
		{"2026-12-22", 15, 1, "2026-11-15", "2026-12-15"},
		{"2026-12-15", 15, 0, "2026-12-15", "2027-01-15"},
		{"2027-02-10", 31, 0, "2027-01-31", "2027-02-28"},
		{"2027-02-28", 31, 0, "2027-02-28", "2027-03-31"},
		{"2028-02-10", 30, 0, "2028-01-30", "2028-02-29"},
	} {
		from, end := BillingRange(day(c.now).Add(time.Hour), c.day, c.before)
		if !from.Equal(day(c.from)) || !end.Equal(day(c.end)) {
			t.Errorf("%+v: %v to %v", c, from, end)
		}
	}
}
