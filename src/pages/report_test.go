package pages

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/tokenbit/src/index"
)

func change(before, now float64) index.Change { return index.Change{Before: &before, Now: &now} }

// reportScreen is a Tuesday afternoon: two days of this week beside a whole
// week before it.
func reportScreen() *Screen {
	speed, quotaUsed := 48.4, 53.
	monday := time.Date(2026, 12, 21, 0, 0, 0, 0, time.Local)
	usd, was := 450.0, 100.0
	v := &Screen{
		Select: Selection{Page: "report"}, Now: overviewNow, From: monday, Until: overviewNow, Checked: overviewNow,
		Total: stats{Token: 5_000_000, Requests: 50, Priced: 49, USD: &usd}, Previous: stats{Token: 1_000_000, Requests: 9, Priced: 9, USD: &was},
	}
	v.Weekly = &index.Weekly{
		Models: []index.WeekModel{
			{Model: "claude-fable-5-2", Tokens: change(900_000, 0)},
			{Model: "gpt-6.3-astra", Tokens: change(0, 3_000_000), Speed: index.Change{Now: &speed}},
			{Model: "gemini-4-neon", Tokens: change(100_000, 1_000_000), Speed: change(170, 153)},
			{Model: "small", Tokens: change(0, 10)},
		},
		Subscriptions: []index.WeekSubscription{
			{Subscription: "chatgpt", USD: change(20, 300), Quota: change(64, 98)},
			{Subscription: "claude", USD: change(80, 150), Partial: true, PartialNow: true, Quota: index.Change{Now: &quotaUsed}},
			{Subscription: "opencode-go", USD: change(0, .24)},
		},
		Speed: change(137, 102), Quota: change(64, 98), Refusals: change(6, 1),
		Days: []index.WeekDay{
			{Day: monday.AddDate(0, 0, -7), USD: map[string]float64{"claude": 60}},
			{Day: monday.AddDate(0, 0, -2), USD: map[string]float64{"claude": 20, "chatgpt": 20}},
			{Day: monday, USD: map[string]float64{"chatgpt": 200}},
			{Day: monday.AddDate(0, 0, 1), USD: map[string]float64{"chatgpt": 100, "claude": 150}},
		},
	}
	return v
}

func reportTester(t *testing.T, v *Screen) *ui.Tester {
	t.Helper()
	tt := ui.NewTesterWith(func() { panel(v, func(Selection) {}, func(string) {}) }, 1130, 760, ui.TesterOptions{Now: overviewNow})
	t.Cleanup(tt.Close)
	return tt
}

func TestReportSetsBothWeeksSideBySide(t *testing.T) {
	rows := reportRows(reportScreen())
	var got []string
	for _, r := range rows {
		got = append(got, strings.Join([]string{r.name, r.before, r.now + r.more, r.change}, " "))
		for _, p := range r.parts {
			got = append(got, "  "+strings.Join([]string{p.name, p.before, p.now + p.more, p.change}, " "))
		}
	}
	want := []string{
		"用量 1.0M 5.0M 5 倍", "  gpt-6.3-astra — 3.0M 新增", "  gemini-4-neon 100.0K 1.0M 10 倍", "  claude-fable-5-2 900.0K — −100%",
		"等价估值 $100 $450+ —", "  ChatGPT $20 $300 15 倍", "  Claude $80 $150+ —",
		"平均速度 137 102 −26%", "  gpt-6.3-astra — 48 —", "  gemini-4-neon 170 153 −10%",
		"每周额度 64% 98% +34 个百分点", "  ChatGPT 64% 98% +34 个百分点", "  Claude — 53% —",
		"触发限额 6 次 1 次 −5",
	}
	if !slices.Equal(got, want) {
		t.Fatalf("\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestReportChangeInWords(t *testing.T) {
	for _, c := range []struct {
		before, now float64
		want        string
	}{{0, 0, "—"}, {0, 5, "新增"}, {5, 0, "−100%"}, {1000, 1, "−99.9%"}, {1e6, 1, "−99.9%"}, {100, 100.2, "0%"}, {100, 399, "+299%"}, {100, 400, "4 倍"}} {
		if got := percentText(c.before, c.now); got != c.want {
			t.Errorf("%v to %v: %q, want %q", c.before, c.now, got, c.want)
		}
	}
}

func TestReportDays(t *testing.T) {
	v := reportScreen()
	week := newWeekDays(v)
	if len(week.days) != 2 || week.days[1].Total != 25_000 || week.before[0].total != 6000 || week.before[5].total != 4000 || week.top() != 25_000 {
		t.Fatalf("%+v", week)
	}
	if tip := weekDayTip(week, v.From, 1).text(); tip != "周二  12/15  12/22\nClaude  —  $150\nChatGPT  —  $100\n合计  —  $250" {
		t.Error(tip)
	}
	if tip := weekDayTip(week, v.From, 5).text(); tip != "周六  12/19  12/26\nClaude  $20  —\nChatGPT  $20  —\n合计  $40  —" {
		t.Error(tip)
	}
}

func TestReportWithoutAWeekBefore(t *testing.T) {
	speed := 48.4
	v := reportScreen()
	v.Previous = stats{}
	w := v.Weekly
	w.Models, w.Subscriptions, w.Days = w.Models[1:2], w.Subscriptions[:1], w.Days[2:]
	w.Subscriptions[0].USD, w.Speed, w.Refusals = change(0, 450), index.Change{Now: &speed}, index.Change{}
	text := reportTester(t, v).Texts()
	if !slices.Contains(text, "新增") || !slices.Contains(text, "上周同期") || slices.Contains(text, "触发限额") {
		t.Fatal(text)
	}
	// Neither week has anything: the page says so instead of drawing zeros.
	*v.Weekly = index.Weekly{}
	v.Total, v.Select.Week = stats{}, 1
	if text := reportTester(t, v).Texts(); !slices.Contains(text, "这两周没有可计价的用量") || !slices.Contains(text, "前一周") {
		t.Fatal(text)
	}
	v.Weekly = nil
	reportTester(t, v)
}

func TestReportSwitchesTheWeek(t *testing.T) {
	v := reportScreen()
	var went Selection
	tt := ui.NewTesterWith(func() { panel(v, func(s Selection) { went = s }, func(string) {}) }, 1130, 760, ui.TesterOptions{Now: overviewNow})
	defer tt.Close()
	press(t, tt, "上周")
	if went.Page != "report" || went.Week != 1 {
		t.Fatal(went)
	}
}

// A week before 13 September is the day that begins at one in Chile.
func TestReportDaysWithoutAMidnight(t *testing.T) {
	inZone(t, "America/Santiago")
	monday := time.Date(2026, 9, 7, 0, 0, 0, 0, time.Local)
	if tip := weekDayTip(weekDays{}, monday, 6); tip.columns != [2]string{"09/06", "09/13"} {
		t.Error(tip.columns)
	}
}
