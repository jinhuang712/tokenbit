package pages

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/tokenbit/src/index"
	"github.com/jinhuang712/tokenbit/src/meter"
)

// ledgerScreen has a subscription with two accounts, one whose usage is above
// its estimate, and one on a plan with published limits.
func ledgerScreen() *Screen {
	first := time.Date(overviewNow.Year(), overviewNow.Month(), 1, 0, 0, 0, 0, overviewNow.Location())
	end := first.AddDate(0, 1, 0)
	value := func(used, week, period float64) *index.ExpectedValue {
		return &index.ExpectedValue{Basis: "readings", From: first, End: end, WeekUSD: &week, PeriodUSD: &period, Used: index.Summary{Count: 9, Priced: 9, Estimate: &used}}
	}
	paid, week, period, used, official := 100., 50., 200., 1./3, .33
	claude := index.LedgerEntry{Subscription: "claude", Value: value(300, 200, 900), ByReadings: true, Paid: &paid, Accounts: []index.LedgerAccount{
		{Account: "org-a", USD: 100, Count: 4, Priced: 3, WeekUSD: &week, PeriodUSD: &period},
		{Account: "org-b", USD: 200, Count: 5, Priced: 5},
	}}
	claude.Value.UsedShare = &used
	claude.Value.Accounts = []index.AccountValue{{Account: "org-a", WeekUSD: 50, Windows: 1}, {Account: "org-c", WeekUSD: 150, Windows: 1}}
	var days []time.Time
	for i := range overviewNow.Day() {
		days = append(days, first.AddDate(0, 0, i))
	}
	for i, d := range days {
		usd := max(0, float64(i-9)) * 25
		claude.Days = append(claude.Days, index.LedgerDay{Day: d, USD: usd, Share: usd / 900})
	}
	gpt := index.LedgerEntry{Subscription: "chatgpt", Value: value(20, 2, 8)}
	gpt.Value.LowerBound = true
	golang := index.LedgerEntry{Subscription: "opencode-go", Value: value(1, 50, 100), Days: []index.LedgerDay{{Day: days[len(days)-1], USD: 33, Share: .33}}}
	golang.Value.Basis, golang.Value.QuotaMonth, golang.Value.UsedShare = "published_limits", true, &official
	return &Screen{
		Select: Selection{Page: "economics"}, Now: overviewNow, From: first, Until: overviewNow, Checked: overviewNow,
		Ledger: []index.LedgerEntry{gpt, claude, golang},
		Settings: meter.Preferences{Payments: []meter.Payment{
			{Subscription: "claude", Account: "org-a", Kind: "subscription", At: first, Cents: 6000},
			{Subscription: "claude", Account: "org-b", Kind: "subscription", At: first, Cents: 4000},
		}},
	}
}

func TestLedgerLinesStartWithTheFirstDollar(t *testing.T) {
	v := ledgerScreen()
	days := ledgerDays(v)
	lines := ledgerLines(v.Ledger, days, "")
	if len(days) != overviewNow.Day() || len(lines) != 2 || lines[0].name != "claude" || lines[0].points[0].day != 9 || lines[0].points[0].value != 0 {
		t.Fatalf("%d days, %+v", len(days), lines)
	}
	if picked := ledgerLines(v.Ledger, days, "claude"); len(picked) != 1 || picked[0].name != "claude" || picked[0].tone != ledgerTone("claude") {
		t.Fatalf("%+v", picked)
	}
	if tip := ledgerDayTip(v.Ledger, days[13]).text(); tip != "12/14  等价估值  已用比例\nClaude  $100  11%" {
		t.Fatal(tip)
	}
	if tip := ledgerDayTip(v.Ledger, days[0]).text(); tip != "12/01  没有用量" {
		t.Fatal(tip)
	}
}

func TestLedgerListsTheAccounts(t *testing.T) {
	v := ledgerScreen()
	// An account that has readings keeps the number that it has elsewhere.
	left := 40.0
	v.Windows = []Allowance{{Subscription: "claude", Account: "org-b", AsOf: overviewNow, Remaining: &left, Minutes: weeklyWindowMinutes}}
	v.Aliases = map[string]string{"org-a": "工作"}
	tt := ui.NewTesterWith(func() { panel(v, func(Selection) {}, func(string) {}) }, 1130, 760, ui.TesterOptions{Now: overviewNow})
	defer tt.Close()
	text := tt.Texts()
	for _, want := range []string{"本期额度", "工作", "账号 1", "$300", "$900", "33%", "50%", "$33", "实付 $100.00 · 已用估值为实付的 3.0 倍", "估值按 API 价格折算，实付按付款记录统计"} {
		if !slices.Contains(text, want) {
			t.Errorf("%q is missing from %v", want, text)
		}
	}
	tip := ledgerTip(v.Ledger[1], v.billing("claude", v.Ledger[1].Value), overviewNow, v.accountNames("claude").of)
	for _, want := range []string{"根据当时的额度数据归入对应账号", "近 30 天"} {
		if !strings.Contains(tip, want) {
			t.Errorf("%q is missing from %q", want, tip)
		}
	}
	if tip := ledgerTip(v.Ledger[0], billing{over: true}, v.Ledger[0].Value.End, func(string) string { return "" }); !strings.Contains(tip, "根据该期的") || !strings.HasSuffix(tip, "可能主要用于其他电脑") {
		t.Error(tip)
	}
}

func TestLedgerTipNamesTheMonth(t *testing.T) {
	entry := ledgerScreen().Ledger[2]
	t.Cleanup(func() { inEnglish.Store(false) })
	nobody := func(string) string { return "" }
	check := func(want string, now time.Time) {
		t.Helper()
		if tip := ledgerTip(entry, billing{over: !entry.Value.End.After(now)}, now, nobody); !slices.Contains(strings.Split(tip, "\n"), want) {
			t.Errorf("%q is missing from %q", want, tip)
		}
	}
	for _, c := range []struct {
		english         bool
		official, ended string
	}{
		{false, "根据官方的每月用量折算，包括其他设备", "根据该期的用量和额度数据估算"},
		{true, "From the official monthly reading, with other devices", "Estimated from the usage and quota readings of that period"},
	} {
		inEnglish.Store(c.english)
		entry.Value.Basis, entry.Value.QuotaMonth = "published_limits", true
		check(periodText(entry.Value), overviewNow)
		check(c.official, overviewNow)
		entry.Value.QuotaMonth = false // the limits are known, but no reading of the month
		check(periodText(entry.Value), overviewNow)
		if tip := ledgerTip(entry, billing{}, overviewNow, nobody); strings.Contains(tip, c.official) {
			t.Errorf("local usage stands as an official reading: %q", tip)
		}
		entry.Value.Basis = "readings"
		check(c.ended, entry.Value.End)
	}
}

func TestLedgerSaysPeriodInEnglish(t *testing.T) {
	english(t)
	p := openOverview(t, ledgerScreen())
	for _, text := range []string{"Plan value", "This billing period", "Last billing period", "Value used", "Est. full period", "Share used", "Est. full week", "Estimates use API prices. Paid amounts come from your records."} {
		if !p.HasText(text) {
			t.Error("missing", text, p.Texts())
		}
	}
}

func TestLedgerPicksOneSubscription(t *testing.T) {
	v := ledgerScreen()
	var went []Selection
	show := func(v *Screen) *ui.Tester {
		tt := ui.NewTesterWith(func() { panel(v, func(s Selection) { went = append(went, s) }, func(string) {}) }, 1130, 760, ui.TesterOptions{Now: overviewNow})
		t.Cleanup(tt.Close)
		return tt
	}
	tt := show(v)
	press(t, tt, "上一账期")
	if len(went) != 1 || went[0].BillingCycle != 1 {
		t.Fatal(went)
	}
	// The pick shows before the figures arrive: they are the same for all.
	v.Going = &Selection{Page: "economics", Subscription: "claude"}
	if v.ledgerPicked() != "claude" {
		t.Fatal(v.ledgerPicked())
	}
	v.Going = &Selection{Page: "models", Subscription: "chatgpt"}
	if v.ledgerPicked() != "" {
		t.Fatal(v.ledgerPicked())
	}
	v.Going, v.Select.Subscription = nil, "google-ai-ultra"
	if text := show(v).Texts(); !slices.Contains(text, "本期没有 Google AI Ultra 的用量") {
		t.Fatal(text)
	}
	v.Ledger, v.Select = nil, Selection{Page: "economics", BillingCycle: 1}
	if text := show(v).Texts(); !slices.Contains(text, "上期没有用量") {
		t.Fatal(text)
	}
}

func TestLedgerRequestCoversEverySubscription(t *testing.T) {
	q := Request(Selection{Page: "economics", Subscription: "claude", BillingCycle: 1}, overviewNow)
	if q.Command != "economics" || !q.Desktop || !q.Inferred || q.BillingCycle != 1 || q.Filter != (index.Filter{Inferred: true}) {
		t.Fatalf("%+v", q)
	}
}

// Each day of the chart tells its own figures, not only the first.
func TestEveryDayOfALedgerHasATip(t *testing.T) {
	v := ledgerScreen()
	tt := ui.NewTesterWith(func() { panel(v, func(Selection) {}, func(string) {}) }, 1130, 760, ui.TesterOptions{Now: overviewNow})
	defer tt.Close()
	settle(t, tt)
	chart, ok := tt.Find("本期各订阅的额度使用比例")
	if !ok {
		t.Fatal("no chart", tt.Texts())
	}
	days := ledgerDays(v)
	scale := scaleDays(chart, len(days), pnModelPlot)
	for day, want := range map[int][]string{
		0: {"12/01", "没有用量"}, 10: {"12/11", "等价估值", "已用比例", "Claude", "$25.00", "3%"}, 13: {"12/14", "等价估值", "已用比例", "Claude", "$100", "11%"},
		len(days) - 1: {"12/22", "等价估值", "已用比例", "Claude", "$300", "33%", "OpenCode Go", "$33.00", "33%"},
	} {
		tt.MoveTo(ui.Point{X: scale.x(float32(day)), Y: chart.Y + 60})
		tt.Advance(time.Second)
		text := tt.Texts()
		want = append(want, "空格或右键固定")
		if tip := text[max(0, len(text)-len(want)):]; !slices.Equal(tip, want) { // it is drawn over the page, and so comes last
			t.Errorf("day %d says %v, not %v", day, tip, want)
		}
		tt.MoveTo(ui.Point{X: 700, Y: 740})
		tt.Advance(time.Second)
	}
}
