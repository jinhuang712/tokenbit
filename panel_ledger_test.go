package main

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/tokenbit/internal/index"
	"github.com/jinhuang712/tokenbit/internal/meter"
)

// ledgerScreen has a subscription with two accounts, one whose usage is above
// its estimate, and one on a plan with published limits.
func ledgerScreen() *screen {
	first := time.Date(overviewNow.Year(), overviewNow.Month(), 1, 0, 0, 0, 0, overviewNow.Location())
	end := first.AddDate(0, 1, 0)
	value := func(used, week, period float64) *index.ExpectedValue {
		return &index.ExpectedValue{Basis: "readings", From: first, End: end, WeekUSD: &week, PeriodUSD: &period, Used: index.Summary{Count: 9, Priced: 9, Estimate: &used}}
	}
	claude := index.LedgerEntry{Subscription: "claude", Value: value(300, 200, 900), ByReadings: true, Paid: new(100.0), Accounts: []index.LedgerAccount{
		{Account: "org-a", USD: 100, Count: 4, Priced: 3, WeekUSD: new(50.0), PeriodUSD: new(200.0)},
		{Account: "org-b", USD: 200, Count: 5, Priced: 5},
	}}
	claude.Value.UsedShare = new(1. / 3)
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
	golang.Value.Basis, golang.Value.UsedShare = "published_limits", new(.33)
	return &screen{
		Select: selection{Page: "economics"}, Now: overviewNow, From: first, Until: overviewNow, Checked: overviewNow,
		Ledger: []index.LedgerEntry{gpt, claude, golang},
	}
}

func TestLedgerLinesStartWithTheFirstDollar(t *testing.T) {
	v := ledgerScreen()
	days := ledgerDays(v)
	lines := ledgerLines(v.Ledger, days, "")
	if len(days) != overviewNow.Day() || len(lines) != 2 || lines[0].name != "claude" || lines[0].points[0].day != 9 || lines[0].points[0].value != 0 {
		t.Fatalf("%d days, %+v", len(days), lines)
	}
	if picked := ledgerLines(v.Ledger, days, "claude"); picked[1].name != "claude" || picked[0].tone != pnUnpickedLine || picked[1].tone != ledgerTone("claude") {
		t.Fatalf("%+v", picked)
	}
	if tip := ledgerDayTip(v.Ledger, days[13]).text(); !strings.HasSuffix(tip, "\nClaude  $100  11%") {
		t.Fatal(tip)
	}
	if tip := ledgerDayTip(v.Ledger, days[0]).text(); !strings.HasSuffix(tip, "没有用量") {
		t.Fatal(tip)
	}
}

func TestLedgerListsTheAccounts(t *testing.T) {
	v := ledgerScreen()
	// An account that has readings keeps the number that it has elsewhere.
	left := 40.0
	v.Windows = []allowance{{Subscription: "claude", Account: "org-b", AsOf: overviewNow, Remaining: &left, Minutes: weeklyWindowMinutes}}
	v.Aliases = map[string]string{"org-a": "工作"}
	tt := ui.NewTesterWith(func() { panel(v, func(selection) {}, func(string) {}) }, 1130, 760, ui.TesterOptions{Now: overviewNow})
	defer tt.Close()
	text := tt.Texts()
	for _, want := range []string{"本期额度", "工作", "账号 1", "$300", "$900", "33%", "50%", "$33"} {
		if !slices.Contains(text, want) {
			t.Errorf("%q is missing from %v", want, text)
		}
	}
	name := ledgerNames(v)
	tip := ledgerTip(v.Ledger[1], overviewNow, func(id string) string { return name("claude", id) })
	for _, want := range []string{"按当时的额度读数分到账号", "已付 $100.00，已用是它的 3.0 倍", "近 30 天"} {
		if !strings.Contains(tip, want) {
			t.Errorf("%q is missing from %q", want, tip)
		}
	}
	if tip := ledgerTip(v.Ledger[0], v.Ledger[0].Value.End, func(string) string { return "" }); !strings.Contains(tip, "由这一期的") || !strings.HasSuffix(tip, "多半用在别的电脑上") {
		t.Error(tip)
	}
}

func TestLedgerPicksOneSubscription(t *testing.T) {
	v := ledgerScreen()
	var went []selection
	show := func(v *screen) *ui.Tester {
		tt := ui.NewTesterWith(func() { panel(v, func(s selection) { went = append(went, s) }, func(string) {}) }, 1130, 760, ui.TesterOptions{Now: overviewNow})
		t.Cleanup(tt.Close)
		return tt
	}
	tt := show(v)
	press(t, tt, "上期")
	if len(went) != 1 || went[0].Cycle != 1 {
		t.Fatal(went)
	}
	// The pick shows before the figures arrive: they are the same for all.
	v.Going = &selection{Page: "economics", Subscription: "claude"}
	if v.ledgerPicked() != "claude" {
		t.Fatal(v.ledgerPicked())
	}
	v.Going = &selection{Page: "models", Subscription: "chatgpt"}
	if v.ledgerPicked() != "" {
		t.Fatal(v.ledgerPicked())
	}
	v.Going, v.Select.Subscription = nil, "google-ai-ultra"
	if text := show(v).Texts(); !slices.Contains(text, "本期没有 Google AI Ultra 的用量") {
		t.Fatal(text)
	}
	v.Ledger, v.Select = nil, selection{Page: "economics", Cycle: 1}
	if text := show(v).Texts(); !slices.Contains(text, "上期没有用量") {
		t.Fatal(text)
	}
}

func TestLedgerRequestCoversEverySubscription(t *testing.T) {
	q := screenRequest(selection{Page: "economics", Subscription: "claude", Cycle: 1}, overviewNow)
	if q.Command != "economics" || !q.Desktop || !q.Inferred || q.Cycle != 1 || q.Filter != (index.Filter{Inferred: true}) {
		t.Fatalf("%+v", q)
	}
	goQuery, err := parse(strings.Fields("economics --account work --go-plan go-plus --go-model glm-5.3"), time.Now())
	if err != nil || goQuery.Subscription != "opencode-go" || !slices.Contains(meter.GoModels(goQuery.GoPlan), "glm-5.3") {
		t.Fatal(goQuery, err)
	}
}
