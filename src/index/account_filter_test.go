package index

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/jinhuang712/tokenbit/src/codex"
	"github.com/jinhuang712/tokenbit/src/meter"
)

// pick is a filter of the overview for some subscriptions and some of their
// accounts, each after its subscription and a colon.
func pick(subs string, accounts ...string) Filter {
	f := Filter{Subscription: subs, Inferred: true}
	if strings.Contains(subs, ",") {
		f.Subscription, f.Subscriptions = "", subs
	}
	for _, one := range accounts {
		sub, account, _ := strings.Cut(one, ":")
		f.PickAccount(sub, account)
	}
	return f
}

func hoursAgo(h float64) time.Time { return instant.Add(-time.Duration(h * float64(time.Hour))) }

// weekReading is one of Claude.
func weekReading(account string, ago, used float64) meter.Sample {
	return meter.Sample{Client: "claude", Subscription: "claude", Account: account, Pool: "claude", Minutes: weekMinutes, AsOf: hoursAgo(ago), Used: &used}
}

type accountUse struct {
	ago              float64
	tokens           int64
	account, creator string
	client           string // Claude Code when empty
}

func accountStore(t *testing.T, p meter.Preferences, readings []meter.Sample, used []accountUse) *Store {
	t.Helper()
	var events []meter.Event
	for i, u := range used {
		e := event(fmt.Sprint("e", i), u.tokens, 0)
		e.At, e.Account, e.Creator, e.Client, e.Connection, e.Model = hoursAgo(u.ago), u.account, u.creator, "claude", "default", worthModel
		if u.client != "" {
			e.Client = u.client
		}
		events = append(events, e)
	}
	p.Prices = []meter.Price{{Model: worthModel, From: instant.AddDate(-1, 0, 0), Until: instant.AddDate(1, 0, 0), Input: 1e6, Output: 1e6}}
	db := database(t)
	if err := db.commit(t.Context(), []change{{key: "fixture", events: events, windows: readings}}, Status{}, p, true); err != nil {
		t.Fatal(err)
	}
	return db
}

func overview(t *testing.T, db *Store, q Request) Report {
	t.Helper()
	q.Desktop, q.Now = true, instant
	r, err := db.Query(t.Context(), q)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestPickedAccountsStayComparable(t *testing.T) {
	a := pick("chatgpt,claude", "claude:one", "chatgpt:x", "claude:two", "claude:one")
	b := pick("chatgpt,claude", "claude:two", "claude:one", "chatgpt:x")
	if a != b || (Request{Filter: a}) != (Request{Filter: b}) || a == pick("chatgpt,claude", "claude:one") {
		t.Errorf("%q and %q", a.accounts, b.accounts)
	}
	if none := pick("claude", "claude:", ":one"); none != pick("claude") {
		t.Errorf("picked %q", none.accounts)
	}
	if a.matchesAccount("claude", "x") || !a.matchesAccount("chatgpt", "x") || !a.matchesAccount("opencode-go", "any") {
		t.Error("an account counts for another subscription")
	}
	if out, err := json.Marshal(pick("", "claude:one")); err != nil || string(out) != `{"include_inferred":true}` {
		t.Errorf("the answers of the commands have another form: %s %v", out, err)
	}
}

// Each request has its own power of two, so a sum tells which ones it is of.
func mixedAccounts(t *testing.T) *Store {
	t.Helper()
	return accountStore(t, meter.Preferences{}, []meter.Sample{
		weekReading("one", 100, 10), weekReading("one", 60, 60),
		weekReading("two", 70, 0), weekReading("two", 20, 40),
	}, []accountUse{
		{ago: 120, tokens: 1},                                   // before any reading: the first account that was read
		{ago: 80, tokens: 2},                                    // while only the first was read
		{ago: 65, tokens: 4},                                    // while both were read: nobody's
		{ago: 40, tokens: 8},                                    // while only the second was read
		{ago: 80, tokens: 16, creator: "two"},                   // its log says more than the readings
		{ago: 40, tokens: 32, account: "one", creator: "two"},   // the request says more than its log
		{ago: 65, tokens: 64, creator: "one"},                   // known, whoever was read
		{ago: 40, tokens: 128, account: "three"},                // of an account without readings
		{ago: 40, tokens: 256, client: "codex"},                 // of a subscription without readings
		{ago: 40, tokens: 512, client: "codex", creator: "one"}, // the same name elsewhere
	})
}

func powersIn(sum int64) (n int64) {
	for ; sum > 0; sum &= sum - 1 {
		n++
	}
	return n
}

func TestOverviewCountsThePickedAccounts(t *testing.T) {
	db := mixedAccounts(t)
	from, until := hoursAgo(90), hoursAgo(50)
	for _, c := range []struct {
		name         string
		filter       Filter
		all, between int64
	}{
		{"no account", pick("claude"), 255, 2 + 4 + 16 + 64},
		{"the first", pick("claude", "claude:one"), 1 + 2 + 32 + 64, 2 + 64},
		{"the second", pick("claude", "claude:two"), 8 + 16, 16},
		{"both", pick("claude", "claude:one", "claude:two"), 1 + 2 + 8 + 16 + 32 + 64, 2 + 16 + 64},
		{"one without readings", pick("claude", "claude:three"), 128, 0},
		{"one that is not there", pick("claude", "claude:nobody"), 0, 0},
		{"unknown", pick("claude", "claude:unknown"), 0, 0},
		{"another subscription as a whole", pick("chatgpt,claude", "claude:one"), 99 + 256 + 512, 66},
		{"accounts of both", pick("chatgpt,claude", "claude:one", "chatgpt:one"), 99 + 512, 66},
		{"the other way round", pick("chatgpt,claude", "chatgpt:one"), 255 + 512, 86},
		{"an account of what is not picked", pick("claude", "chatgpt:one"), 255, 86},
		{"every subscription", pick("", "claude:one"), 1023, 86},
	} {
		c.filter.Group = "model"
		for _, ranged := range []bool{false, true} {
			want, f := c.all, c.filter
			if ranged {
				want, f.From, f.Until = c.between, &from, &until
			}
			r := overview(t, db, Request{Command: "overview", Filter: f})
			if r.Totals.Total != want || r.Totals.Count != powersIn(want) {
				t.Errorf("%s, ranged %v: %b in %d requests, want %b", c.name, ranged, r.Totals.Total, r.Totals.Count, want)
			}
			if sumOf(r.Groups) != want || sumOf(r.Usage) != want {
				t.Errorf("%s, ranged %v: models %b and chart %b, want %b", c.name, ranged, sumOf(r.Groups), sumOf(r.Usage), want)
			}
			if sumOf(r.Days) != c.all {
				t.Errorf("%s, ranged %v: %b on all days, want %b", c.name, ranged, sumOf(r.Days), c.all)
			}
			if len(r.Windows) != 2 || len(r.Found) != 2 {
				t.Errorf("%s: %d windows of %d subscriptions", c.name, len(r.Windows), len(r.Found))
			}
		}
	}
}

func TestDesktopModelsKeepThePickedAccountAcrossDateChanges(t *testing.T) {
	db := mixedAccounts(t)
	f := pick("claude", "claude:one")
	from, until := hoursAgo(200), instant
	f.From, f.Until = &from, &until
	got := overview(t, db, Request{Command: "models", Filter: f})
	if got.Totals.Total != 1+2+32+64 {
		t.Fatalf("picked model totals: %b", got.Totals.Total)
	}
}

func TestOtherQueriesIgnoreDesktopAccountPicks(t *testing.T) {
	db := mixedAccounts(t)
	from, picked := hoursAgo(200), pick("claude", "claude:one")
	picked.From = &from
	for _, q := range []Request{{Command: "usage", Desktop: true}, {Command: "usage"}, {Command: "models"}, {Command: "economics"}, {}} {
		q.Filter, q.Now = picked, instant
		if q.Command == "economics" {
			q.From = nil
		}
		whole := q
		whole.accounts = ""
		got, err := db.Query(t.Context(), q)
		want, wantErr := db.Query(t.Context(), whole)
		if err != nil || wantErr != nil {
			t.Fatal(q.Command, err, wantErr)
		}
		a, errA := json.Marshal(got)
		b, errB := json.Marshal(want)
		if errA != nil || errB != nil || string(a) != string(b) || got.Totals.Total != 255 {
			t.Errorf("%s, desktop %v: %d tokens", q.Command, q.Desktop, got.Totals.Total)
		}
	}
}

// The overview of a billing cycle and the ledger say the same of an account,
// also in a cycle that is over or that has no reading at all.
func TestOverviewAgreesWithTheLedger(t *testing.T) {
	const day = 24
	db := accountStore(t, meter.Preferences{}, []meter.Sample{
		weekReading("two", 22*day, 5), weekReading("two", 18*day, 30),
		weekReading("one", 100, 10), weekReading("one", 60, 60),
		weekReading("two", 55, 0), weekReading("two", 20, 40),
	}, []accountUse{
		{ago: 45 * day, tokens: 1000}, {ago: 45 * day, tokens: 2000, creator: "one"}, // nothing was read in that cycle
		{ago: 20 * day, tokens: 4000}, {ago: 10 * day, tokens: 8000}, {ago: 10 * day, tokens: 16000, account: "one"},
		{ago: 115, tokens: 32000}, {ago: 80, tokens: 64000}, {ago: 40, tokens: 128000}, {ago: .5, tokens: 256000, creator: "one"},
	})
	days := map[string]int64{}
	for back, want := range []map[string]float64{{"one": 256, "two": 160}, {"one": 16, "two": 12}, {"one": 2}} {
		ledger := overview(t, db, Request{Command: "economics", BillingCycle: back, Inferred: true}).Ledger
		if len(ledger) != 1 {
			t.Fatalf("%d cycles back: %+v", back, ledger)
		}
		for _, account := range []string{"one", "two"} {
			r := overview(t, db, Request{Filter: pick("claude", "claude:"+account), BillingPeriod: true, BillingCycle: back})
			listed := *ledger[0].account(account)
			if got := amount(r.Totals.Estimate); got != want[account] || got != listed.USD || r.Totals.Count != listed.Count {
				t.Errorf("%d cycles back %s has %v dollars, the ledger %v, want %v", back, account, got, listed.USD, want[account])
			}
			days[account] += r.Totals.Total
			if back == 2 && sumOf(r.Days) != days[account] {
				t.Errorf("%s: %d tokens on all days and %d in all cycles", account, sumOf(r.Days), days[account])
			}
		}
	}
}

func worthOfAccounts(t *testing.T) *Store {
	t.Helper()
	other := weekReading("three", 125, 10)
	other.Pool = "a-pool-of-its-own" // which cannot be valued
	return accountStore(t, meter.Preferences{
		BillingDays: map[string]int{"claude": 1, "claude:one": 3, "claude:two": 3, "claude:three": 5},
		Payments: []meter.Payment{
			{Subscription: "claude", Account: "one", Kind: "subscription", At: hoursAgo(1), Cents: 10_000},
			{Subscription: "claude", Kind: "subscription", At: hoursAgo(1), Cents: 500},
		},
	}, []meter.Sample{
		weekReading("one", 130, 10), weekReading("one", 110, 60), // $100 for 50 points
		weekReading("two", 50, 0), weekReading("two", 20, 40), other, // $20 for 40 points
	}, []accountUse{
		{ago: 120, tokens: 100_000}, {ago: 60, tokens: 5000, creator: "one"}, {ago: 30, tokens: 20_000}, {ago: .5, tokens: 7000},
	})
}

func TestExpectedValueOfPickedAccounts(t *testing.T) {
	db, third := worthOfAccounts(t), billingPeriod(instant, 3, 0)
	ask := func(accounts ...string) Report {
		t.Helper()
		return overview(t, db, Request{Filter: pick("claude", accounts...), BillingPeriod: true})
	}
	if v := ask().Expected; !v.From.Equal(billingPeriod(instant, 1, 0).from) || len(v.Accounts) != 2 || !v.LowerBound || *v.Used.Estimate != 132 {
		t.Fatalf("the whole subscription: %+v", v)
	}
	for _, c := range []struct {
		accounts   []string
		values     int
		week, used float64
	}{
		{[]string{"claude:one"}, 1, 200, 5},
		{[]string{"claude:two"}, 1, 50, 27},
		{[]string{"claude:one", "claude:two"}, 2, 250, 32},
	} {
		r := ask(c.accounts...)
		v := r.Expected
		if v == nil || !v.From.Equal(third.from) || !v.End.Equal(third.end) || !r.Filter.From.Equal(third.from) {
			t.Fatalf("%v: another period than that of the account: %+v", c.accounts, v)
		}
		checkAmount(t, "week", v.WeekUSD, c.week)
		checkAmount(t, "period", v.PeriodUSD, c.week*third.days()/7)
		checkAmount(t, "used", v.Used.Estimate, c.used)
		checkAmount(t, "share", v.UsedShare, c.used / *v.PeriodUSD)
		if len(v.Accounts) != c.values || "claude:"+v.Accounts[0].Account != c.accounts[0] || v.LowerBound {
			t.Errorf("%v: took over what is unknown of the others: %+v", c.accounts, v)
		}
	}
	// The day of the account also counts for an estimate beside another range.
	from := hoursAgo(1)
	f := pick("claude", "claude:one")
	f.From = &from
	if r := overview(t, db, Request{Filter: f}); r.Totals.Count != 0 || *r.Expected.Used.Estimate != 5 {
		t.Errorf("%+v beside %+v", r.Expected, r.Totals)
	}
	// Accounts with different billing days have no cycle in common.
	r := ask("claude:one", "claude:three")
	if r.Expected != nil || !r.Filter.From.Equal(billingPeriod(instant, 1, 0).from) || *r.Totals.Estimate != 105 {
		t.Errorf("%+v from %v", r.Expected, r.Filter.From)
	}
	for account, want := range map[string]float64{"one": 100, "two": 0} {
		if paid := amount(ask("claude:" + account).Paid); paid != want {
			t.Errorf("%s paid %v, want %v", account, paid, want)
		}
	}
	if paid := amount(ask().Paid); paid != 105 {
		t.Errorf("the subscription cost %v", paid)
	}
}

// Usage that could be of either account values neither, whichever is picked.
func TestExpectedValueKeepsSharedUsageApart(t *testing.T) {
	readings := []meter.Sample{
		weekReading("one", 50, 0), weekReading("one", 10, 50),
		weekReading("two", 40, 0), weekReading("two", 5, 20),
	}
	db := accountStore(t, meter.Preferences{}, readings, []accountUse{{ago: 30, tokens: 50_000}, {ago: 25, tokens: 1000, creator: "one"}})
	v := overview(t, db, Request{Filter: pick("claude", "claude:one")}).Expected
	if v.WeekUSD != nil || len(v.Accounts) != 0 || *v.Used.Estimate != 1 {
		t.Errorf("%+v", v)
	}
}

// goReading is of a window of OpenCode Go that ends in so many hours.
func goReading(account, length string, used, left float64) meter.Sample {
	minutes := map[string]int64{"weekly": weekMinutes, "monthly": 31 * 24 * 60}[length]
	return meter.Sample{Period: length, Client: "opencode", Subscription: "opencode-go", Account: account, Pool: "go", Minutes: minutes, AsOf: hoursAgo(3), Reset: hoursAgo(-left), Fixed: true, Used: &used}
}

// goAccounts has a dollar of one model since the reading and three of another
// from a cycle without any, both of nobody, and five that name an account.
func goAccounts(t *testing.T, named string, readings []meter.Sample) *Store {
	t.Helper()
	p := meter.Preferences{Plans: map[string]string{"opencode-go": "go"}}
	var events []meter.Event
	for _, u := range []struct {
		model, creator string
		ago            float64
		tokens         int64
	}{{"kimi-k3", "", 2, 1000}, {"deepseek-v4.1-flash", "", 40 * 24, 3000}, {"kimi-k3", named, 2, 5000}} {
		e := event(fmt.Sprint("e", u.tokens), u.tokens, 0)
		e.Client, e.Connection, e.Model, e.Creator, e.At = "opencode", "opencode-go", u.model, u.creator, hoursAgo(u.ago)
		events = append(events, e)
	}
	for _, model := range []string{"kimi-k3", "deepseek-v4.1-flash"} {
		p.Prices = append(p.Prices, meter.Price{Model: model, From: instant.AddDate(-1, 0, 0), Until: instant.AddDate(1, 0, 0), Input: 1e6, Output: 1e6})
	}
	db := database(t)
	if err := db.commit(t.Context(), []change{{key: "go", events: events, windows: readings}}, Status{}, p, true); err != nil {
		t.Fatal(err)
	}
	return db
}

// The limits are of the one plan that is recorded, so they are those of an
// account only when it has the official month and no other account was read.
func TestPublishedLimitsOfAPickedAccount(t *testing.T) {
	week, month := goReading("mine", "weekly", 40, 48), goReading("mine", "monthly", 20, 240)
	for _, c := range []struct {
		name     string
		readings []meter.Sample
		accounts []string
		limits   bool
	}{
		{"the only one", []meter.Sample{week, month}, []string{"opencode-go:mine"}, true},
		{"an account of another subscription", []meter.Sample{week, month}, []string{"claude:one"}, true},
		{"one that is unrelated", []meter.Sample{week, month}, []string{"opencode-go:nobody"}, false},
		{"beside one that is unrelated", []meter.Sample{week, month}, []string{"opencode-go:mine", "opencode-go:nobody"}, false},
		{"no official month", []meter.Sample{week}, []string{"opencode-go:mine"}, false},
		{"a month that is over", []meter.Sample{week, goReading("mine", "monthly", 20, -1)}, []string{"opencode-go:mine"}, false},
		{"another with a week", []meter.Sample{week, month, goReading("other", "weekly", 70, 48)}, []string{"opencode-go:mine"}, false},
		{"another with a month", []meter.Sample{week, month, goReading("other", "monthly", 70, 300)}, []string{"opencode-go:mine"}, false},
		{"only another has a month", []meter.Sample{week, goReading("other", "monthly", 70, 300)}, []string{"opencode-go:mine"}, false},
		{"both", []meter.Sample{week, month, goReading("other", "monthly", 70, 300)}, []string{"opencode-go:mine", "opencode-go:other"}, false},
	} {
		db := goAccounts(t, "mine", c.readings)
		v := overview(t, db, Request{Filter: pick("opencode-go", c.accounts...)}).Expected
		if v.ByLimits() != c.limits || v.QuotaMonth != c.limits || (v.Models != nil) != c.limits {
			t.Errorf("%s: %+v", c.name, v)
		}
		whole := overview(t, db, Request{Filter: pick("opencode-go")}).Expected
		if !whole.ByLimits() {
			t.Errorf("%s: the subscription lost its limits: %+v", c.name, whole)
		}
		if !c.limits {
			if cycle := billingPeriod(instant, 1, 0); !v.From.Equal(cycle.from) || !v.End.Equal(cycle.end) {
				t.Errorf("%s: took over a month: %+v", c.name, v)
			}
			continue
		}
		checkAmount(t, c.name, v.PeriodUSD, 9/(6./15+3./100))
		checkAmount(t, c.name, v.PeriodUSD, *whole.PeriodUSD)
		checkAmount(t, c.name, v.UsedShare, .2)
		if !v.From.Equal(whole.From) || !v.End.Equal(month.Reset) || v.Used.Count != 2 {
			t.Errorf("%s: %+v, the subscription %+v", c.name, v, whole)
		}
	}
}

// What names another account has no part in the mix that the limits go by.
func TestPublishedLimitsFollowTheOwnMix(t *testing.T) {
	db := goAccounts(t, "other", []meter.Sample{goReading("mine", "weekly", 40, 48), goReading("mine", "monthly", 20, 240)})
	v := overview(t, db, Request{Filter: pick("opencode-go", "opencode-go:mine")}).Expected
	checkAmount(t, "month", v.PeriodUSD, 4/(1./15+3./100))
	checkAmount(t, "used", v.Used.Estimate, 1)
}

func TestUsageOfAPlanAddsUpToTheTotals(t *testing.T) {
	db := database(t)
	quarter := instant.Truncate(24 * time.Hour).Add(9 * time.Hour)
	used := func(id, client string, after time.Duration, tokens codex.Tokens) meter.Event {
		return meter.Event{ID: id, Session: id, Client: client, Connection: "default", Creator: "one", Model: "m", At: quarter.Add(after), Tokens: tokens}
	}
	open := used("open", "claude", 2*time.Minute, codex.Tokens{Input: 100, Cached: 90, Output: 7, Total: 107})
	open.NoCache = true
	seen, later := used("seen", "claude", 3*time.Minute, codex.Tokens{}), used("later", "claude", 40*time.Minute, codex.Tokens{})
	seen.NoUsage, later.NoUsage = true, true // without any usage, one beside others and one alone
	other := used("other", "claude", time.Minute, codex.Tokens{Input: 1000, Total: 1000})
	other.Creator = "two"
	save(t, db, change{key: "s", events: []meter.Event{
		used("a", "claude", time.Minute, codex.Tokens{Input: 10, Cached: 4, Output: 1, Total: 11}), open, seen, later, other,
		used("b", "claude", 16*time.Minute, codex.Tokens{Input: 20, Cached: 5, Output: 2, Total: 22}),
		used("c", "codex", time.Minute, codex.Tokens{Input: 40, Cached: 6, Output: 3, Total: 43}),
	}})
	from, until := quarter.Add(-time.Hour), quarter.Add(time.Hour)
	for _, c := range []struct {
		filter Filter
		first  Summary // of Claude Code in the first quarter hour
		groups int
	}{
		{pick("claude"), Summary{Count: 3, Denominator: 1010, Total: 1118, Output: 8, Cached: 4}, 2},
		{pick("chatgpt,claude"), Summary{Count: 3, Denominator: 1010, Total: 1118, Output: 8, Cached: 4}, 3},
		{pick("chatgpt,claude", "claude:one"), Summary{Count: 2, Denominator: 10, Total: 118, Output: 8, Cached: 4}, 3},
	} {
		c.filter.From, c.filter.Until = &from, &until
		r := overview(t, db, Request{Command: "overview", Filter: c.filter})
		var sum Summary
		for _, g := range r.Usage {
			sum.add(g.Summary)
		}
		s := r.Totals
		if want := (Summary{Count: s.Count, Denominator: s.Denominator, Total: s.Total, Output: s.Output, Cached: s.Cached}); sum != want || s.Activity != 2 {
			t.Errorf("%+v, want %+v", sum, want)
		}
		if first := r.Usage[0]; len(r.Usage) != c.groups || first.Client != "claude" || !first.Last.Equal(quarter) || first.Summary != c.first {
			t.Errorf("%d groups that begin with %+v", len(r.Usage), first)
		}
	}
}

// The query shape must not grow with the number of disjoint inferred periods.
func TestAccountFilterWithLongHistory(t *testing.T) {
	const count = 1100
	db := accountStore(t, meter.Preferences{}, nil, []accountUse{{ago: .5, tokens: 10}, {ago: .75, tokens: 22}, {ago: .5, tokens: 40, account: "two"}})
	f := pick("claude", "claude:one")
	var ids []int64
	for i := 1; i <= count; i++ {
		ids = append(ids, hoursAgo(float64(i)/2).UnixMilli()/trendBucketMS)
	}
	encoded, err := json.Marshal(ids)
	if err != nil {
		t.Fatal(err)
	}
	f.unnamed = &accountTimes{"claude": string(encoded)}
	if err = db.withReadTx(t.Context(), func(tx *sql.Tx) error {
		_, usage, err := groupedContext(t.Context(), tx, f)
		if err == nil && usage.Total != 10 {
			t.Errorf("selected %d tokens, want only the first ten", usage.Total)
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
}
