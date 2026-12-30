package pages

import (
	"testing"
	"time"

	"github.com/jinhuang712/tokenbit/src/index"
	"github.com/jinhuang712/tokenbit/src/meter"
)

func cycleScreen(page string, back int) *Screen {
	now := overviewNow
	reset := now.Add(6*24*time.Hour + 35*time.Second)
	start := reset.Add(-7 * 24 * time.Hour)
	used := 27.
	sample := meter.Sample{Subscription: "chatgpt", Account: "b", Client: "codex", Pool: "codex", AsOf: now, Reset: reset, Minutes: weeklyWindowMinutes, Fixed: true, Used: &used}
	w := meter.Forecast([]meter.Sample{sample}, time.Time{}, now)
	c := &index.QuotaCycle{Group: sample.Group(), Subscription: sample.Subscription, Account: sample.Account, Pool: sample.Pool, Minutes: sample.Minutes, Start: start, Reset: reset, Back: back, HasPrevious: true, Available: true}
	until := now
	if back > 0 {
		until = start
		start = start.Add(-7 * 24 * time.Hour)
		c.Start, c.Reset = start, until
	}
	other := w
	other.Account = "a"
	short := w
	short.Minutes, short.Reset = 300, now.Add(2*time.Hour)
	sel := Selection{Page: page, Subscription: "chatgpt", Account: "b", timeRange: quotaRange(c.Group, back)}
	r := index.Report{Cycle: c, Windows: []meter.Window{other, w, short}, Checked: now, Filter: index.Filter{From: &start, Until: &until}, Found: found("chatgpt", "claude")}
	return NewScreen(sel, r, now)
}

func TestQuotaCycleTravel(t *testing.T) {
	newTime(t)
	v := cycleScreen("", 0)
	p := openOverview(t, v)
	check := func(label string, want Selection) {
		t.Helper()
		before := len(p.went)
		if err := p.Click(label); err != nil {
			t.Fatal(err, p.Texts())
		}
		if len(p.went) != before+1 || p.went[before] != want {
			t.Fatalf("%s led to %+v, want %+v", label, p.went[before:], want)
		}
	}
	models := v.Select
	models.Page = "models"
	check("模型分析", models)
	if q := Request(models, v.Now); q.CycleGroup != v.Cycle.Group || q.From != nil || q.TodayChart || q.BillingPeriod {
		t.Fatal(q)
	}
	last := v.Select
	last.Back = 1
	check("上一轮", last)
	cal := v.Select
	cal.timeRange = lastDays(7)
	check("近 7 天", cal)
	check("总览", Selection{})
	check("ChatGPT 1", v.Windows[0].cycleSelection("", ""))
	check("查看本轮 5 小时", v.Windows[2].cycleSelection("", ""))
}

func TestQuotaCycleMenu(t *testing.T) {
	newTime(t)
	v := cycleScreen("", 0)
	v.Select = Selection{}
	v.Cycle = nil
	p := openOverview(t, v)
	if err := p.Click("选择额度周期"); err != nil {
		t.Fatal(err)
	}
	settle(t, p.Tester)
	if err := p.Click("ChatGPT 2 · 本轮 7 天"); err != nil {
		t.Fatal(err, p.Texts())
	}
	if len(p.went) != 1 || p.went[0] != v.Windows[1].cycleSelection("", "") || pnTime.shown.Peek() {
		t.Fatal(p.went)
	}
}

func TestCycleMissingAndReturning(t *testing.T) {
	newTime(t)
	v := cycleScreen("", 1)
	p := openOverview(t, v)
	if err := p.Click("回到本轮"); err != nil || len(p.went) != 1 || p.went[0].Back != 0 {
		t.Fatal(err, p.went)
	}
	v.Cycle.Available = false
	v.From, v.Until = time.Time{}, time.Time{}
	if missing := openOverview(t, v); !missing.HasText("暂时无法确认") || missing.HasText("0001") {
		t.Error(missing.Texts())
	}
}

func TestCycleAtSmallest(t *testing.T) {
	eachLanguage(t, func(bool) {
		for _, page := range []string{"", "models"} {
			for _, back := range []int{0, 1} {
				v := cycleScreen(page, back)
				checkSmallest(t, "quota cycle "+page, v)
			}
		}
	})
}

func TestQuotaMenuKeepsTheWindowInModelAnalysis(t *testing.T) {
	newTime(t)
	v := cycleScreen("models", 0)
	v.Select.View = viewSpeed
	p := openOverview(t, v)
	if err := p.Click("选择额度周期"); err != nil {
		t.Fatal(err)
	}
	settle(t, p.Tester)
	if err := p.Click("ChatGPT 2 · 本轮 5 小时"); err != nil {
		t.Fatal(err)
	}
	if len(p.went) != 1 || p.went[0] != v.Windows[2].cycleSelection("models", viewSpeed) {
		t.Fatal(p.went)
	}
}

func TestOtherPagesOpenTheAccountCycle(t *testing.T) {
	newTime(t)
	for _, v := range []*Screen{ledgerScreen(), reportScreen()} {
		v.Windows = cycleScreen("", 0).Windows
		v.Select.Subscription = "chatgpt"
		p := openOverview(t, v)
		if err := p.Click("选择额度周期"); err != nil {
			t.Fatal(err)
		}
		settle(t, p.Tester)
		if err := p.Click("ChatGPT 2 · 本轮 7 天"); err != nil {
			t.Fatal(err)
		}
		if len(p.went) != 1 || p.went[0] != v.Windows[1].cycleSelection("", "") {
			t.Fatalf("from %s: %+v", v.Select.Page, p.went)
		}
	}
}

func TestCycleSurvivesOtherClocksButNotOtherFilters(t *testing.T) {
	sel := cycleScreen("", 1).Select
	k := keeper{}
	k.note(sel)
	for _, page := range []string{"economics", "report", "config"} {
		to := k.page(sel, page)
		if to.CycleGroup != "" || to.Account != "" || to.Back != 0 {
			t.Fatal(to)
		}
		k.note(to)
		if got := k.page(to, ""); got != sel {
			t.Fatalf("%s: %+v", page, got)
		}
	}
	models := k.page(sel, "models")
	k.note(models)
	models.View = viewSpeed
	q := Request(models, overviewNow)
	if q.CycleGroup != sel.CycleGroup || q.CycleBack != 1 || !q.Speeds {
		t.Fatal(q)
	}
	report := k.page(models, "report")
	report.Subscription = "claude"
	k.note(report)
	if got := k.page(report, "models"); got.Account != "" || got.CycleGroup != "" || got.Subscription != "claude" {
		t.Fatal(got)
	}
}

func TestCycleDayAndCalendarAreDistinct(t *testing.T) {
	v := cycleScreen("", 0)
	if v.From.Second() != 35 || !v.Line.at.from.Equal(v.From) || v.Select.todayChart() {
		t.Fatal(v.From, v.Line)
	}
	w := v.Windows[1]
	if d := windowDestination(w); d.Selection() != v.Select {
		t.Fatal(d)
	}
	if v.planRange(AccountKey{w.Subscription, w.Account}, Selection{}) != v.Select.timeRange {
		t.Error("weekly default")
	}
	for i := range v.Windows {
		v.Windows[i].Reset = overviewNow
	}
	if v.planRange(AccountKey{w.Subscription, w.Account}, Selection{}) != lastDays(7) {
		t.Error("expired default")
	}
	if got := v.cycleChoices(); len(got) != 2 || got[0].cycleBack() != 1 {
		t.Fatal(got)
	}
}

func TestAccountFallbackDoesNotChooseCalendarForNextAccount(t *testing.T) {
	newTime(t)
	v := cycleScreen("", 0)
	v.Select.Account = "a"
	v.Select.timeRange = lastDays(7)
	v.Windows[0].Reset = overviewNow
	v.Cycle = nil
	k := pnTime.kept
	k.note(v.Select)
	key := AccountKey{"chatgpt", "b"}
	if got := v.choosePlan(v.Select, key); got.CycleGroup != v.Windows[1].CycleGroup {
		t.Fatal(got)
	}
	k.pick(lastDays(7))
	if got := v.choosePlan(v.Select, key); got.Period != "7d" {
		t.Fatal(got)
	}
}

func TestPaceUsesTheSameObservedStartAsUsage(t *testing.T) {
	now := time.Date(2026, 2, 14, 12, 0, 0, 0, time.Local)
	w := left("opencode", "opencode-go", "one", 31*minutesPerDay, 68)
	w.Fixed, w.Monthly, w.AsOf = true, true, now
	w.Start, w.Reset = now.AddDate(0, 0, -14), now.AddDate(0, 0, 14)
	if q, ok := w.pace(now); !ok || q.target != 50 {
		t.Fatal(q)
	}
	w.Refill = meter.Reset{At: w.Start, After: 10}
	if q, ok := w.pace(now); !ok || q.target != 55 {
		t.Fatal(q)
	}
}

func TestNoSeriesCannotQueryAllUsage(t *testing.T) {
	v := Selection{Page: "models", Period: periodQuota}
	if q := Request(v, overviewNow); q.Command != "windows" {
		t.Fatal(q)
	}
}

func TestIdleWindowOffersOnlyItsRecordedHistory(t *testing.T) {
	v := cycleScreen("", 0)
	w := v.Windows[2]
	old := &index.QuotaCycle{Group: w.CycleGroup, Back: 1, Available: true, Start: overviewNow.Add(-6 * time.Hour), Reset: overviewNow.Add(-time.Hour)}
	w.Reset = time.Time{}
	w.attachCycle(meter.Window{}, old, nil)
	v.Windows = []Allowance{w}
	choices := v.cycleChoices()
	if len(choices) != 1 || choices[0].cycleBack() != 1 || windowDestination(w).Selection().Back != 1 || !w.Reset.IsZero() {
		t.Fatal(choices)
	}
	if got := v.defaultCycle(nil); got.Period != "7d" {
		t.Fatal(got)
	}
}

func TestOverviewSquareOpensCycle(t *testing.T) {
	newTime(t)
	v := cycleScreen("", 0)
	v.Select = Selection{}
	v.Cycle = nil
	v.Windows = v.Windows[1:2]
	p := openOverview(t, v)
	if err := p.Click("查看本轮 7 天"); err != nil {
		t.Fatal(err)
	}
	if len(p.went) != 1 || p.went[0] != v.Windows[0].cycleSelection("", "") {
		t.Fatal(p.went)
	}
}
