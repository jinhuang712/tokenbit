package pages

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/tokenbit/src/index"
	"github.com/jinhuang712/tokenbit/src/meter"
)

// goMonth is the official reading of the month of OpenCode Go.
func goMonth(reset time.Time) Allowance {
	a := left("opencode", "opencode-go", "go", 44640, 60)
	a.Length, a.Reset, a.Monthly = monthLength, reset, true
	return a
}

// between is a period with these ends, valued by readings or by limits.
func between(basis string, from, end time.Time) *index.ExpectedValue {
	week, whole, used, share := 50.0, 200.0, 40.0, .2
	return &index.ExpectedValue{Basis: basis, From: from, End: end, WeekUSD: &week, PeriodUSD: &whole, UsedShare: &share, Used: index.Summary{Count: 1, Priced: 1, Estimate: &used}}
}

func on(year int, month time.Month, day int) time.Time {
	return time.Date(year, month, day, 0, 0, 0, 0, time.Local)
}

// billingCases are on 22 December.
var billingCases = []struct {
	name, sub    string
	days         map[string]int
	month        time.Time
	value        *index.ExpectedValue
	line, lineEN string // on the page of the subscription
	mark, markEN string // in the ledger
	day          string // on the configuration page
	tip          string
}{
	{
		name: "a recorded day", sub: "claude", days: map[string]int{"claude": 15}, value: between("readings", on(2026, 12, 15), on(2027, 1, 15)),
		line: "本账期 12/15 – 01/14 · 下次扣费 01/15", lineEN: "Cycle Dec 15 – Jan 14 · Next bill Jan 15",
		mark: "下次扣费 01/15", markEN: "Next bill Jan 15", day: "每月 15 日", tip: "按登记的扣费日计算",
	},
	{
		name: "a day for every plan", sub: "claude", days: map[string]int{"default": 5}, value: between("readings", on(2026, 12, 5), on(2027, 1, 5)),
		line: "本账期 12/05 – 01/04 · 下次扣费 01/05", lineEN: "Cycle Dec 5 – Jan 4 · Next bill Jan 5",
		mark: "下次扣费 01/05", markEN: "Next bill Jan 5", day: "默认 5 日", tip: "采用默认的扣费日",
	},
	{
		name: "no day", sub: "claude", value: between("readings", on(2026, 12, 1), on(2027, 1, 1)),
		line: "本账期 12/01 – 12/31 · 按自然月（未设扣费日）", lineEN: "Cycle Dec 1 – Dec 31 · Calendar month (billing day not set)",
		mark: "按自然月", markEN: "Calendar month", day: "默认 1 日", tip: "告诉 Agent",
	},
	{
		name: "days of accounts only", sub: "claude", days: map[string]int{"claude:org-a": 5}, value: between("readings", on(2026, 12, 1), on(2027, 1, 1)),
		line: "本账期 12/01 – 12/31 · 按自然月（各账号单独扣费）", lineEN: "Cycle Dec 1 – Dec 31 · Calendar month (accounts are billed apart)",
		mark: "按账号扣费", markEN: "By account", day: "按账号设置", tip: "每月 5 日扣费，下次 01/05",
	},
	{
		name: "the official month", sub: "opencode-go", month: on(2027, 1, 12), value: between("published_limits", on(2026, 12, 12), on(2027, 1, 12)),
		line: "本账期 12/12 – 01/11 · 下次扣费 01/12", lineEN: "Cycle Dec 12 – Jan 11 · Next bill Jan 12",
		mark: "下次扣费 01/12", markEN: "Next bill Jan 12", day: "每月 12 日", tip: "OpenCode Go 官方的每月额度重置时间：01/12",
	},
	{
		name: "the official month without a plan on record", sub: "opencode-go", month: on(2027, 1, 12), value: between("readings", on(2026, 12, 1), on(2027, 1, 1)),
		line: "本账期 12/01 – 12/31 · 下次扣费 01/12", lineEN: "Cycle Dec 1 – Dec 31 · Next bill Jan 12",
		mark: "下次扣费 01/12", markEN: "Next bill Jan 12", day: "每月 12 日", tip: "仍按自然月统计",
	},
	{
		// The limits are published, but no reading tells when the month ends.
		name: "limits without a reading", sub: "opencode-go", value: between("published_limits", on(2026, 12, 1), on(2027, 1, 1)),
		line: "本账期 12/01 – 12/31 · 按自然月（未设扣费日）", lineEN: "Cycle Dec 1 – Dec 31 · Calendar month (billing day not set)",
		mark: "按自然月", markEN: "Calendar month", day: "默认 1 日", tip: "尚未登记扣费日",
	},
	{
		name: "an official month that is over", sub: "opencode-go", month: on(2026, 12, 12), value: between("readings", on(2026, 12, 1), on(2027, 1, 1)),
		line: "本账期 12/01 – 12/31 · 按自然月（未设扣费日）", lineEN: "Cycle Dec 1 – Dec 31 · Calendar month (billing day not set)",
		mark: "按自然月", markEN: "Calendar month", day: "默认 1 日", tip: "尚未登记扣费日",
	},
	{
		name: "a recorded day beside the official month", sub: "opencode-go", days: map[string]int{"opencode-go": 20}, month: on(2027, 1, 12), value: between("readings", on(2026, 12, 20), on(2027, 1, 20)),
		line: "本账期 12/20 – 01/19 · 下次扣费 01/20", lineEN: "Cycle Dec 20 – Jan 19 · Next bill Jan 20",
		mark: "下次扣费 01/20", markEN: "Next bill Jan 20", day: "每月 20 日", tip: "按登记的扣费日计算",
	},
	{
		// The figures follow the official month, and the charge the owner.
		name: "a recorded day in the official month", sub: "opencode-go", days: map[string]int{"opencode-go": 20}, month: on(2027, 1, 12), value: between("published_limits", on(2026, 12, 12), on(2027, 1, 12)),
		line: "本账期 12/12 – 01/11 · 下次扣费 01/20", lineEN: "Cycle Dec 12 – Jan 11 · Next bill Jan 20",
		mark: "下次扣费 01/20", markEN: "Next bill Jan 20", day: "每月 20 日", tip: "下次扣费 01/20\n账期跟随 OpenCode Go 官方的每月额度重置时间：01/12",
	},
	{
		name: "the official month before the day for every plan", sub: "opencode-go", days: map[string]int{"default": 5}, month: on(2027, 1, 12), value: between("published_limits", on(2026, 12, 12), on(2027, 1, 12)),
		line: "本账期 12/12 – 01/11 · 下次扣费 01/12", lineEN: "Cycle Dec 12 – Jan 11 · Next bill Jan 12",
		mark: "下次扣费 01/12", markEN: "Next bill Jan 12", day: "每月 12 日", tip: "OpenCode Go 官方的每月额度重置时间：01/12",
	},
	{
		name: "the same without a plan on record", sub: "opencode-go", days: map[string]int{"default": 5}, month: on(2027, 1, 12), value: between("readings", on(2026, 12, 5), on(2027, 1, 5)),
		line: "本账期 12/05 – 01/04 · 下次扣费 01/12", lineEN: "Cycle Dec 5 – Jan 4 · Next bill Jan 12",
		mark: "下次扣费 01/12", markEN: "Next bill Jan 12", day: "每月 12 日", tip: "仍按默认的扣费日统计",
	},
}

func TestEveryPageAgreesOnTheNextBill(t *testing.T) {
	was := inEnglish.Load()
	t.Cleanup(func() { inEnglish.Store(was) })
	for _, c := range billingCases {
		v := &Screen{Now: overviewNow, Settings: meter.Preferences{BillingDays: c.days}}
		if !c.month.IsZero() {
			v.Windows = []Allowance{goMonth(c.month)}
		}
		bill := v.billing(c.sub, c.value)
		if got := bill.tip(func(string) string { return "A" }); !strings.Contains(got, c.tip) {
			t.Errorf("%s: no %q in the tip %q", c.name, c.tip, got)
		}
		if got := billingText(v, c.sub).text; got != c.day {
			t.Errorf("%s: the settings say %q, want %q", c.name, got, c.day)
		}
		for _, en := range []bool{false, true} {
			inEnglish.Store(en)
			line, mark := c.line, c.mark
			if en {
				line, mark = c.lineEN, c.markEN
			}
			if got := cycleText(c.value, bill); got != line {
				t.Errorf("%s: %q, want %q", c.name, got, line)
			}
			if got, _ := ledgerCharge(index.LedgerEntry{Subscription: c.sub, Value: c.value}, bill); got != mark {
				t.Errorf("%s: the ledger says %q, want %q", c.name, got, mark)
			}
		}
		inEnglish.Store(false)
	}
}

// The end of a period that is over is nobody's next bill.
func TestAPastPeriodHasNoNextBill(t *testing.T) {
	v := &Screen{Now: overviewNow, Windows: []Allowance{goMonth(on(2027, 1, 12))}, Settings: meter.Preferences{BillingDays: map[string]int{"chatgpt": 15}}}
	for _, c := range []struct {
		sub        string
		from, end  time.Time
		text, more string
		line       string
	}{
		{"chatgpt", on(2026, 11, 15), on(2026, 12, 15), "11/15 – 12/14", "", "账期 11/15 – 12/14"},
		{"claude", on(2026, 11, 1), on(2026, 12, 1), "11/01 – 11/30", "· 按自然月", "账期 11/01 – 11/30 · 按自然月"},
		{"opencode-go", on(2026, 11, 1), on(2026, 12, 1), "11/01 – 11/30", "· 按自然月", "账期 11/01 – 11/30 · 按自然月"}, // its month was not followed
	} {
		e := between("readings", c.from, c.end)
		bill := v.billing(c.sub, e)
		if text, more := ledgerCharge(index.LedgerEntry{Subscription: c.sub, Value: e}, bill); text != c.text || more != c.more {
			t.Errorf("%s: %q and %q", c.sub, text, more)
		}
		if got := cycleText(e, bill); got != c.line {
			t.Errorf("%s: %q", c.sub, got)
		}
	}
}

func TestThePagesOfOpenCodeGoShowTheRecordedDay(t *testing.T) {
	value := between("published_limits", on(2026, 12, 12), on(2027, 1, 12))
	screen := func(sel Selection) *Screen {
		return &Screen{
			Select: sel, Now: overviewNow, Checked: overviewNow, From: value.From, Until: overviewNow, Days: overviewDays(), Expected: value,
			Ledger: []index.LedgerEntry{{Subscription: "opencode-go", Value: value}}, Found: found("opencode-go"),
			Windows: []Allowance{goMonth(value.End)}, Settings: meter.Preferences{BillingDays: map[string]int{"opencode-go": 20}},
			QuotaAction: func(...index.QuotaAction) {}, SaveNotices: func(func(*meter.Notices)) {},
		}
	}
	for _, c := range []struct {
		sel  Selection
		want string
	}{
		{Selection{Subscription: "opencode-go"}, "本账期 12/12 – 01/11 · 下次扣费 01/20"},
		{Selection{Page: "economics"}, "下次扣费 01/20"},
		{Selection{Page: "config"}, "每月 20 日"},
	} {
		if texts := openOverview(t, screen(c.sel)).Texts(); !slices.Contains(texts, c.want) || slices.Contains(texts, "下次扣费 01/12") {
			t.Errorf("no %q in %q", c.want, texts)
		}
	}
}

// Whatever a period went by, one that is over does not speak of the next bill.
func TestTheTipOfAPastPeriodHasNoNextBill(t *testing.T) {
	was := inEnglish.Load()
	t.Cleanup(func() { inEnglish.Store(was) })
	for _, c := range []struct {
		sub    string
		days   map[string]int
		zh, en string
	}{
		{"claude", map[string]int{"claude": 15, "claude:org-a": 5}, "该账期按登记的扣费日（每月 15 日）划分\n账号 1：每月 5 日扣费\n", "This cycle went by the recorded billing day, day 15 of the month\nAccount 1: billed on day 5\n"},
		{"claude", map[string]int{"default": 5}, "该账期按默认的扣费日（每月 5 日）划分\n", "This cycle went by the default billing day, day 5 of the month\n"},
		{"claude", map[string]int{"claude:org-a": 5}, "合计按自然月统计\n账号 1：每月 5 日扣费\n", "calendar month\nAccount 1: billed on day 5\n"},
		{"claude", nil, "尚未登记扣费日，按自然月统计\n", "No billing day is on record, so this is a calendar month\n"},
		{"opencode-go", nil, "尚未登记扣费日，按自然月统计\n", "No billing day is on record, so this is a calendar month\n"},
		{"opencode-go", map[string]int{"opencode-go": 20}, "该账期按登记的扣费日（每月 20 日）划分\n", "This cycle went by the recorded billing day, day 20 of the month\n"},
		{"opencode-go", map[string]int{"default": 5}, "该账期按默认的扣费日（每月 5 日）划分\n", "This cycle went by the default billing day, day 5 of the month\n"},
	} {
		e := index.LedgerEntry{Subscription: c.sub, Value: between("readings", on(2026, 11, 1), on(2026, 12, 1))}
		v := &Screen{
			Now: overviewNow, Select: Selection{Page: "economics", BillingCycle: 1}, Ledger: []index.LedgerEntry{e},
			Windows: []Allowance{goMonth(on(2027, 1, 12))}, Settings: meter.Preferences{BillingDays: c.days},
		}
		for _, en := range []bool{false, true} {
			inEnglish.Store(en)
			want := c.zh
			if en {
				want = c.en
			}
			tip := ledgerTip(e, v.billing(c.sub, e.Value), overviewNow, v.accountNames(c.sub).of)
			if !strings.Contains(tip, want) {
				t.Errorf("%s %v: no %q in %q", c.sub, c.days, want, tip)
			}
			for _, never := range []string{"下次", "Next bill", ", next "} {
				if strings.Contains(tip, never) {
					t.Errorf("%s %v: %q in %q", c.sub, c.days, never, tip)
				}
			}
		}
	}
}

// An account that is alone has no row, so its subscription carries its day.
func TestTheLedgerShowsTheDayOfAnAccountThatIsAlone(t *testing.T) {
	one := []index.LedgerAccount{{Account: "org-a", USD: 40, Count: 1}}
	two := append(slices.Clone(one), index.LedgerAccount{Account: "org-b", USD: 4, Count: 1})
	running, over := between("readings", on(2026, 12, 1), on(2027, 1, 1)), between("readings", on(2026, 11, 1), on(2026, 12, 1))
	for _, c := range []struct {
		name  string
		days  map[string]int
		entry index.LedgerEntry
		want  string
	}{
		{"only its own", map[string]int{"claude:org-a": 5}, index.LedgerEntry{Value: running, Accounts: one}, "下次扣费 01/05"},
		{"beside the one of the plan", map[string]int{"claude": 1, "claude:org-a": 5}, index.LedgerEntry{Value: running, Accounts: one}, "下次扣费 01/01"},
		{"beside the one for all", map[string]int{"default": 9, "claude:org-a": 5}, index.LedgerEntry{Value: running, Accounts: one}, "下次扣费 01/09"},
		{"the same day", map[string]int{"claude": 5, "claude:org-a": 5}, index.LedgerEntry{Value: running, Accounts: one}, "下次扣费 01/05"},
		{"the day of another", map[string]int{"claude:org-b": 5}, index.LedgerEntry{Value: running, Accounts: one}, "按账号扣费"},
		{"two of them", map[string]int{"claude:org-a": 5}, index.LedgerEntry{Value: running, Accounts: two}, "按账号扣费"},
		{"and usage of nobody", map[string]int{"claude:org-a": 5}, index.LedgerEntry{Value: running, Accounts: one, Unnamed: 7}, "按账号扣费"},
		{"over", map[string]int{"claude:org-a": 5}, index.LedgerEntry{Value: over, Accounts: one}, "11/01 – 11/30"},
	} {
		c.entry.Subscription = "claude"
		v := &Screen{
			Select: Selection{Page: "economics"}, Now: overviewNow, Checked: overviewNow, From: c.entry.Value.From, Until: overviewNow,
			Ledger: []index.LedgerEntry{c.entry}, Settings: meter.Preferences{BillingDays: c.days},
		}
		if got, _ := ledgerCharge(c.entry, v.billing("claude", c.entry.Value)); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
		if texts := openOverview(t, v).Texts(); !slices.Contains(texts, c.want) {
			t.Errorf("%s: no %q in %q", c.name, c.want, texts)
		}
	}
	// When OpenCode Go has an official monthly reset, the subscription row keeps
	// that date even if the single account also has an override on record.
	goEntry := index.LedgerEntry{Subscription: "opencode-go", Value: between("readings", on(2026, 12, 1), on(2027, 1, 1)), Accounts: []index.LedgerAccount{{Account: "go", USD: 40, Count: 1}}}
	goScreen := &Screen{
		Select: Selection{Page: "economics"}, Now: overviewNow, Checked: overviewNow, From: goEntry.Value.From, Until: overviewNow,
		Ledger:   []index.LedgerEntry{goEntry},
		Windows:  []Allowance{goMonth(time.Date(2027, 1, 12, 17, 20, 0, 0, time.Local))},
		Settings: meter.Preferences{BillingDays: map[string]int{"opencode-go:go": 20}},
	}
	if got, _ := ledgerCharge(goEntry, goScreen.billing("opencode-go", goEntry.Value)); got != "下次扣费 01/12" {
		t.Errorf("go official with single account override: %q, want %q", got, "下次扣费 01/12")
	}
}

// An account has one name on every page, and none is a part of its identifier.
func TestAnAccountHasOneNameOnEveryPage(t *testing.T) {
	was := inEnglish.Load()
	t.Cleanup(func() { inEnglish.Store(was) })
	days := map[string]int{"claude:org-a": 3, "claude:org-c": 5, "claude:org-z": 7}
	windows := []Allowance{left("claude", "claude", "org-z", 10080, 40), left("claude", "claude", "org-c", 10080, 50)}
	value := between("readings", on(2026, 12, 1), on(2027, 1, 1))
	value.Accounts = []index.AccountValue{{Account: "org-b", WeekUSD: 50, Windows: 1}, {Account: "org-c", WeekUSD: 50, Windows: 1}}
	base := Screen{Now: overviewNow, Checked: overviewNow, Windows: windows, Settings: meter.Preferences{BillingDays: days}}
	subscription, ledger, config := base, base, base
	subscription.Select, subscription.Expected = Selection{Subscription: "claude"}, value
	ledger.Select = Selection{Page: "economics"}
	ledger.Ledger = []index.LedgerEntry{{Subscription: "claude", Value: value, Accounts: []index.LedgerAccount{{Account: "org-0"}, {Account: "org-b"}, {Account: "org-c"}}}}
	config.Select = Selection{Page: "config"}
	// Those with a reading, then those with a day, then those in the figures.
	want := map[string]string{"org-c": "账号 1", "org-z": "账号 2", "org-a": "账号 3", "org-b": "账号 4"}
	for page, v := range map[string]*Screen{"subscription": &subscription, "ledger": &ledger, "config": &config} {
		names := v.accountNames("claude")
		for id, name := range want {
			if got := names.of(id); got != name && (page != "config" || id != "org-b") {
				t.Errorf("%s calls %s %q, want %q", page, id, got, name)
			}
		}
		for _, a := range pnAccounts(v) {
			if got := pnAccountTitle(a, v.Aliases); got != want[a.id] {
				t.Errorf("%s shows %s as %q", page, a.id, got)
			}
		}
	}
	for _, en := range []bool{false, true} {
		inEnglish.Store(en)
		tips := []string{
			billingText(&config, "claude").tip, subscription.billing("claude", value).tip(subscription.accountNames("claude").of), pnWorthTip(&subscription),
			ledgerTip(ledger.Ledger[0], ledger.billing("claude", value), overviewNow, ledger.accountNames("claude").of),
		}
		for _, tip := range tips {
			if strings.Contains(tip, "org-") || strings.Contains(tip, "账号 0") || strings.Contains(tip, "Account 0") {
				t.Errorf("%q", tip)
			}
		}
	}
	inEnglish.Store(false)
	config.Aliases = map[string]string{"org-a": "一个比较长的账号别名，超过十个字"}
	if tip := billingText(&config, "claude").tip; !strings.Contains(tip, "一个比较长的账号别名，超过十个字：每月 3 日") {
		t.Errorf("%q", tip)
	}
}

func TestAccountsWithAnotherDayAreMarked(t *testing.T) {
	v := &Screen{Now: overviewNow, Settings: meter.Preferences{BillingDays: map[string]int{"claude": 15, "claude:org-a": 5, "claude:org-b": 15, "claude:org-c": 31, "claude-next:org-d": 7}}}
	bill := v.billing("claude", nil)
	for account, want := range map[string]string{"org-a": "下次扣费 01/05", "org-b": "", "org-c": "下次扣费 12/31", "org-d": "", "org-e": ""} {
		if got := bill.of(account); got != want {
			t.Errorf("%s: %q, want %q", account, got, want)
		}
	}
	if bill.byAccount() || !bill.next.Equal(on(2027, 1, 15)) {
		t.Errorf("%+v", bill)
	}
}

func TestSubscriptionShowsItsCycleAndTheBillsOfItsAccounts(t *testing.T) {
	was := inEnglish.Load()
	t.Cleanup(func() { inEnglish.Store(was) })
	for _, en := range []bool{false, true} {
		inEnglish.Store(en)
		v := subscriptionScreen()
		v.Expected.From, v.Expected.End = on(2026, 12, 15), on(2027, 1, 15)
		v.Settings.BillingDays = map[string]int{"claude": 15, "claude:org-a": 15, "claude:org-b": 5}
		want, charge := "本账期 12/15 – 01/14 · 下次扣费 01/15", "下次扣费 01/05"
		if en {
			want, charge = "Cycle Dec 15 – Jan 14 · Next bill Jan 15", "Bills Jan 5"
		}
		p := openOverview(t, v)
		settle(t, p.Tester)
		if texts := p.Texts(); !slices.Contains(texts, want) || len(slices.DeleteFunc(texts, func(s string) bool { return s != charge })) != 1 {
			t.Errorf("%q", p.Texts())
		}
		checkTexts(t, "the smallest page", p.Tester, ui.TitleBar{})
		// An account that is alone has no name, but its day still differs.
		v.Windows = v.Windows[2:]
		if p = openOverview(t, v); !p.HasText(charge) {
			t.Errorf("%q", p.Texts())
		}
	}
}

// Four accounts with a window each leave the least room. The age of an old
// reading and another billing day are drawn whole there, beside any alias.
func TestNarrowAccountsShowTheirAgeAndTheirBill(t *testing.T) {
	was := inEnglish.Load()
	t.Cleanup(func() { inEnglish.Store(was) })
	const long = "a rather long alias of forty-eight letters or so"
	accounts := []struct {
		id, alias string
		old, bill bool
	}{
		{"org-a", long, false, true}, {"org-b", "", false, false}, {"org-c", long + ".", true, true}, {"org-d", "", true, true},
	}
	v := subscriptionScreen()
	v.Settings.BillingDays, v.Windows, v.Aliases, v.Expected.Accounts = map[string]int{"claude": 1}, nil, map[string]string{}, nil
	for i, one := range accounts {
		a := left("claude", "claude", one.id, 10080, float64(20+i)) // keeps them in this order
		if a.Reset = overviewNow.Add(9 * 24 * time.Hour); one.old {
			a = stale(a, time.Duration(300+i)*time.Minute)
		}
		if one.alias != "" {
			v.Aliases[one.id] = one.alias
		}
		if one.bill {
			v.Settings.BillingDays["claude:"+one.id] = 24 + i
		}
		v.Windows = append(v.Windows, a)
		v.Expected.Accounts = append(v.Expected.Accounts, index.AccountValue{Account: one.id, WeekUSD: 12340, Windows: 1})
	}
	for _, en := range []bool{false, true} {
		inEnglish.Store(en)
		for _, width := range []float32{leastWidth, WindowWidth} {
			tt := ui.NewTesterWith(func() { panel(v, func(Selection) {}, func(string) {}) }, width, WindowHeight, ui.TesterOptions{Now: overviewNow})
			settle(t, tt)
			cell := (width - pnSideWidth - 2*pnPageSide) / pnQuotaCells
			tops := map[float32]bool{} // of the windows
			for i, one := range accounts {
				column := ui.Rect{X: pnSideWidth + pnPageSide + float32(i)*cell, W: cell}
				length := inColumn(tt, column, "7d")
				tops[length.Y] = true
				title, age, bill := one.alias, "", ""
				if title == "" {
					title = Say("账号 ", "Account ") + fmt.Sprint(map[string]int{"org-b": 2, "org-d": 4}[one.id])
				}
				if one.old {
					age = Say("5 小时前", "5h ago")
				}
				if one.bill {
					bill = v.billing("claude", v.Expected).of(one.id)
				}
				var lines []ui.Rect
				for _, name := range []string{title, age, bill} {
					if name == "" {
						continue
					}
					at := inColumn(tt, column, name)
					whole := textSize(t, name)
					if at.W < min(whole, 40)-1 || at.H < 12 || name != one.alias && at.W < whole-1 {
						t.Errorf("%.0f, %s: %q shows %.0f by %.0f of %.0f", width, one.id, name, at.W, at.H, whole)
					}
					if at.X+at.W > column.X+column.W || at.Y+at.H > length.Y {
						t.Errorf("%.0f, %s: %q leaves its place: %+v", width, one.id, name, at)
					}
					if !inked(tt, at) {
						t.Errorf("%.0f, %s: %q is not drawn", width, one.id, name)
					}
					lines = append(lines, at)
				}
				if one.old && (lines[0].Y+lines[0].H <= lines[1].Y || lines[1].Y+lines[1].H <= lines[0].Y) {
					t.Errorf("the age is not beside the name: %+v", lines)
				}
			}
			if len(tops) != 1 {
				t.Errorf("%.0f: the windows are not on one line: %v", width, tops)
			}
			checkTexts(t, "four accounts", tt, ui.TitleBar{})
			tt.Close()
		}
	}
}

// inColumn is what shows of a text that begins in a column.
func inColumn(tt *ui.Tester, column ui.Rect, name string) ui.Rect {
	for _, a := range tt.AccessAll() {
		if a.Role == ui.RoleText && a.Name == name && a.Bounds.X >= column.X && a.Bounds.X < column.X+column.W {
			return a.Bounds
		}
	}
	return ui.Rect{}
}

// textSize is how wide a text of the notes over a window is with all the room.
func textSize(t *testing.T, text string) float32 {
	t.Helper()
	tt := ui.NewTesterWith(func() {
		ui.Row().Children(func() { pnText(text, 12, pnMute).Style(s.NoWrap(true), s.FontFeatures(pnDigits)) })
	}, 800, 40, ui.TesterOptions{Now: overviewNow})
	defer tt.Close()
	at, ok := tt.Find(text)
	if !ok {
		t.Fatal("no", text)
	}
	return at.W
}

// inked reports a place where something is drawn on the ground.
func inked(tt *ui.Tester, at ui.Rect) bool {
	img := tt.Image()
	ground := img.RGBAAt(int(at.X), int(at.Y))
	for y := int(at.Y); y < int(at.Y+at.H); y++ {
		for x := int(at.X); x < int(at.X+at.W); x++ {
			if c := img.RGBAAt(x, y); max(c.G, ground.G)-min(c.G, ground.G) > 24 {
				return true
			}
		}
	}
	return false
}

func TestLedgerNamesTheNextBill(t *testing.T) {
	was := inEnglish.Load()
	t.Cleanup(func() { inEnglish.Store(was) })
	for _, c := range []struct {
		name   string
		days   map[string]int
		past   bool
		zh, en []string
		not    string
	}{
		{"recorded", map[string]int{"claude": 1, "claude:org-b": 5, "google-ai-ultra": 1}, false, []string{"下次扣费 01/01", "下次扣费 01/05", "按自然月"}, []string{"Next bill Jan 1", "Bills Jan 5", "Calendar month"}, "按账号扣费"},
		{"by account", map[string]int{"claude:org-a": 9, "claude:org-b": 5}, false, []string{"按账号扣费", "下次扣费 01/09", "下次扣费 01/05"}, []string{"By account", "Bills Jan 9", "Bills Jan 5"}, "下次扣费 01/01"},
		{"over", map[string]int{"claude": 1, "claude:org-b": 5}, true, []string{"11/01 – 11/30"}, []string{"Nov 1 – Nov 30"}, "下次扣费 01/05"},
	} {
		for _, en := range []bool{false, true} {
			inEnglish.Store(en)
			v := ledgerScreen()
			v.Settings.BillingDays = c.days
			widest := v.Ledger[0]
			widest.Subscription = "google-ai-ultra" // the longest name
			v.Ledger = append(v.Ledger, widest)
			if c.past {
				v.Select.BillingCycle = 1
				for i, e := range v.Ledger {
					value := *e.Value
					value.From, value.End = on(2026, 11, 1), on(2026, 12, 1)
					v.Ledger[i].Value = &value
				}
			}
			want := c.zh
			if en {
				want = c.en
			}
			tt := ui.NewTesterWith(func() { panel(v, func(Selection) {}, func(string) {}) }, leastWidth, WindowHeight, ui.TesterOptions{Now: overviewNow})
			settle(t, tt)
			texts := tt.Texts()
			for _, one := range want {
				if !slices.Contains(texts, one) {
					t.Errorf("%s: no %q in %q", c.name, one, texts)
				}
			}
			if slices.Contains(texts, c.not) {
				t.Errorf("%s: %q in %q", c.name, c.not, texts)
			}
			checkTexts(t, "the ledger, "+c.name, tt, ui.TitleBar{})
			tt.Close()
		}
	}
}

func TestLedgerTipSaysWhereTheDayComesFrom(t *testing.T) {
	v := ledgerScreen()
	name := func(string) string { return "工作" }
	tip := func() string {
		return ledgerTip(v.Ledger[1], v.billing("claude", v.Ledger[1].Value), overviewNow, name)
	}
	if got := tip(); !strings.HasPrefix(got, "账期 12/01 至 12/31\n尚未登记扣费日，按自然月统计\n") {
		t.Errorf("%q", got)
	}
	v.Settings.BillingDays = map[string]int{"claude": 1, "claude:org-a": 5}
	if got := tip(); !strings.HasPrefix(got, "账期 12/01 至 12/31\n按登记的扣费日计算，下次扣费 01/01\n工作：每月 5 日扣费，下次 01/05\n") {
		t.Errorf("%q", got)
	}
}

func TestEveryPageHasTheSettings(t *testing.T) {
	r := index.Report{Settings: meter.Preferences{BillingDays: map[string]int{"claude": 15}}}
	for _, page := range []string{"", "economics", "config"} {
		if v := NewScreen(Selection{Page: page}, r, overviewNow); v.Settings.BillingDays["claude"] != 15 {
			t.Errorf("%q: %+v", page, v.Settings)
		}
	}
}

func TestSettingsDefaultBillingTipMatchesRecord(t *testing.T) {
	was := inEnglish.Load()
	t.Cleanup(func() { inEnglish.Store(was) })
	for _, en := range []bool{false, true} {
		inEnglish.Store(en)
		recorded := &Screen{Now: overviewNow, Settings: meter.Preferences{BillingDays: map[string]int{"default": 5}}}
		got := billingText(recorded, "claude")
		if got.text != Say("默认 5 日", "Day 5 by default") || strings.Contains(got.tip, Say("尚未登记", "No billing day")) {
			t.Errorf("recorded default (en=%v): %+v", en, got)
		}
		unset := &Screen{Now: overviewNow}
		got = billingText(unset, "claude")
		if got.text != Say("默认 1 日", "Day 1 by default") || !strings.Contains(got.tip, Say("尚未登记", "No billing day")) {
			t.Errorf("unset default (en=%v): %+v", en, got)
		}
	}
}
