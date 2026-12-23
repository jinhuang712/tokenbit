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

var overviewNow = time.Date(2026, 12, 22, 16, 15, 0, 0, time.Local)

// left is a current reading of a window with this share remaining.
func left(client, sub, account string, minutes int64, percent float64) Allowance {
	var w meter.Window
	w.Minutes = minutes
	return Allowance{
		Client: client, Subscription: sub, Account: account, Minutes: minutes, Length: windowLength(w),
		Status: "窗口", Origin: "本地日志", AsOf: overviewNow.Add(-time.Minute), Reset: overviewNow.Add(24 * time.Hour), Remaining: &percent,
	}
}

func stale(a Allowance, age time.Duration) Allowance {
	a.Stale, a.AsOf = true, overviewNow.Add(-age)
	return a
}

func TestAccountsGatherWindowsAndHideIdentifiers(t *testing.T) {
	older := stale(left("codex", "chatgpt", "a001", 10080, 85), 6*24*time.Hour)
	first := left("codex", "chatgpt", "b002", 10080, 40)
	first.AsOf = first.AsOf.Add(-time.Hour)
	v := &Screen{Now: overviewNow, Windows: []Allowance{
		older, first,
		left("opencode", "opencode-go", "go", 10080, 57), left("opencode", "opencode-go", "go", 300, 83),
		left("codex", "chatgpt", "b002", 10080, 17),
		{Client: "claude", Subscription: "claude", Status: "没有读数"},
	}}
	got := pnAccounts(v)
	if len(got) != 3 {
		t.Fatal(got)
	}
	// The tightest limit comes first and the old reading last.
	if got[0].id != "b002" || got[1].sub != "opencode-go" || got[2].id != "a001" || !got[2].old() {
		t.Fatal(got)
	}
	if len(got[0].windows) != 1 || *got[0].windows[0].Remaining != 17 {
		t.Fatal("kept an older reading of the same window", got[0].windows)
	}
	if w := got[1].windows; len(w) != 2 || w[0].Minutes != 300 {
		t.Fatal("the shorter window comes first", w)
	}
	// Two accounts take numbers, a single one needs none, an alias wins.
	if got[0].name != "2" || got[2].name != "1" || got[1].name != "" {
		t.Fatal(got[0].name, got[1].name, got[2].name)
	}
	v.Aliases = map[string]string{"b002": "工作"}
	if got = pnAccounts(v); got[0].name != "工作" || got[2].name != "1" {
		t.Fatal(got[0].name, got[2].name)
	}
	v.Select.Subscription = "opencode-go"
	if got = pnAccounts(v); len(got) != 1 || got[0].sub != "opencode-go" {
		t.Fatal(got)
	}
}

func TestPoolsOfOneLoginStayApart(t *testing.T) {
	pool := func(name string, minutes int64, percent float64) Allowance {
		a := left("antigravity-cli", "google-ai-ultra", "agy", minutes, percent)
		a.Pool = name
		return a
	}
	v := &Screen{Now: overviewNow, Windows: []Allowance{
		pool("claude-gpt", 10080, 83), pool("gemini", 10080, 18), pool("claude-gpt", 300, 100), pool("gemini", 300, 95),
	}}
	got := pnAccounts(v)
	if len(got) != 1 {
		t.Fatal(got)
	}
	var shares []float64
	for _, w := range got[0].windows {
		shares = append(shares, *w.Remaining)
	}
	if !slices.Equal(shares, []float64{95, 18, 100, 83}) {
		t.Fatal(shares)
	}
}

func TestResetText(t *testing.T) {
	for _, tc := range []struct {
		in   time.Duration
		want string
	}{
		{-time.Minute, ""},
		{30 * time.Second, "1 分钟后重置"},
		{45 * time.Minute, "45 分钟后重置"},
		{time.Hour, "1 小时后重置"},
		{119 * time.Minute, "1 小时 59 分后重置"},
		{2 * time.Hour, "2 小时后重置"},
		{121 * time.Minute, "今天 18:16重置"},
		{20 * time.Hour, "明天 12:15重置"},
		{6 * 24 * time.Hour, "12/28 16:15重置"},
	} {
		if got := pnResetText(overviewNow.Add(tc.in), overviewNow).String(); got != tc.want {
			t.Errorf("%v: %q, want %q", tc.in, got, tc.want)
		}
	}
	if got := pnResetText(time.Time{}, overviewNow).String(); got != "" {
		t.Fatal(got)
	}
	for in, want := range map[time.Duration]string{-time.Minute: "随时可能用完", 21 * time.Minute: "21 分钟后可能用完", 26 * time.Hour: "明天 18:15可能用完", 50 * time.Hour: "12/24可能用完"} {
		if got := pnExhaustText(overviewNow.Add(in), overviewNow).String(); got != want {
			t.Errorf("%v: %q, want %q", in, got, want)
		}
	}
	for age, want := range map[time.Duration]string{0: "刚刚", 59 * time.Minute: "59 分钟前", 10 * time.Hour: "10 小时前", 12 * 24 * time.Hour: "12 天前"} {
		if got := pnAgo(overviewNow.Add(-age), overviewNow); got != want {
			t.Errorf("%v: %q, want %q", age, got, want)
		}
	}
}

func TestSmoothStaysBetweenDays(t *testing.T) {
	x, y := []float32{0, 10, 20, 30, 40}, []float32{100, 20, 60, 60, 5}
	c := newSmooth(x, y)
	for i := range len(x) - 1 {
		low, high := min(y[i], y[i+1]), max(y[i], y[i+1])
		for f := float32(0); f <= 1; f += .05 {
			if v := c.at(i, f); v < low-.01 || v > high+.01 {
				t.Fatalf("between days %d and %d at %.2f: %.2f is outside %v to %v", i, i+1, f, v, low, high)
			}
		}
		if c.at(i, 0) != y[i] {
			t.Fatal("the curve misses day", i)
		}
	}
}

func TestSmallToolsAreNamed(t *testing.T) {
	days := overviewDays()
	last := &days[len(days)-2]
	last.Tools[toolOpenCode], last.Total = 300, last.Total+300
	if got := pnDayTip(*last).text(); !strings.HasSuffix(got, "\nOpenCode  300") || !strings.Contains(got, "\nClaude  ") {
		t.Fatalf("%q", got)
	}
	if got := pnDayTip(point{At: overviewNow}).text(); got != "12/22  没有记录" {
		t.Fatalf("%q", got)
	}
	v := &Screen{Now: overviewNow, From: index.Midnight(overviewNow), Until: overviewNow, Days: days}
	p := openOverview(t, v)
	if err := p.Hover("OpenCode  近 30 天 300"); err != nil {
		t.Fatal("a small tool has no key:", err)
	}
}

func TestScaleAndHeat(t *testing.T) {
	for _, tc := range []struct {
		top        int64
		ceil, tick float64
	}{{1450e6, 1.5e9, .5e9}, {1e9, 1e9, .5e9}, {2.2e9, 3e9, 1e9}, {8e6, 1e7, 5e6}, {0, 1, .5}} {
		if ceil, tick := pnCeil(tc.top); ceil != tc.ceil || tick != tc.tick {
			t.Errorf("%d: %v by %v", tc.top, ceil, tick)
		}
	}
	days := overviewDays()
	weeks := pnWholeWeeks(days)
	if weeks[0].At.Weekday() != time.Monday || len(weeks) != (pnHeatWeeks-1)*pnDaysInWeek+2 {
		t.Fatal(weeks[0].At, len(weeks))
	}
	var names []string
	for _, m := range pnMonthMarks(weeks) {
		names = append(names, m.name)
	}
	if !slices.Equal(names, []string{"1月", "2月", "3月", "4月", "5月", "6月", "7月", "8月", "9月", "10月", "11月", "12月"}) {
		t.Fatal(names)
	}
	cuts := pnHeatCuts([]point{{Total: 1}, {Total: 2}, {Total: 3}, {Total: 4}, {Total: 5000}, {}})
	if low, high := pnHeatLevel(1, cuts), pnHeatLevel(5000, cuts); low != 0 || high != len(pnHeat)-1 {
		t.Fatal(low, high, cuts)
	}
}

// overviewSpan is the twelve weeks of days that the overview charts.
const overviewSpan = 84

// overviewDays is one tool's use, a day apart and ending today.
func overviewDays() []point {
	today := index.Midnight(overviewNow)
	out := make([]point, overviewSpan)
	for i := range out {
		total := int64(i%5) * 1e8
		out[i] = point{At: today.AddDate(0, 0, i-overviewSpan+1), Total: total, Tools: [toolKinds]int64{toolClaude: total}}
	}
	return out
}

type overviewPage struct {
	*ui.Tester
	went  []Selection
	muted []string
}

func openOverview(t *testing.T, v *Screen) *overviewPage {
	t.Helper()
	p := &overviewPage{}
	p.Tester = ui.NewTesterWith(func() {
		panel(v, func(sel Selection) { p.went = append(p.went, sel) }, func(key string) { p.muted = append(p.muted, key) })
	}, 980, 665, ui.TesterOptions{Now: v.Now})
	p.Advance(100 * time.Millisecond)
	t.Cleanup(p.Close)
	return p
}

func TestOverviewShowsFiguresAndSwitchesRange(t *testing.T) {
	usd, hit := 5280.07, .982
	v := &Screen{
		Found: found("claude", "chatgpt"),
		Now:   overviewNow, From: index.Midnight(overviewNow), Until: overviewNow, Days: overviewDays(),
		Total:   stats{Token: 16_715_192_378, Output: 71_500_129, Requests: 100, Priced: 60, USD: &usd, Hit: &hit},
		Windows: []Allowance{left("codex", "chatgpt", "b00000000002", 10080, 17), stale(left("codex", "chatgpt", "a00000000001", 10080, 85), 48*time.Hour)},
	}
	p := openOverview(t, v)
	for _, text := range []string{"16.72B", "$5,280", "98.2%", "71.5M", "12/22", "现在", "2 天前"} {
		if !p.HasText(text) {
			t.Error("missing", text, p.Texts())
		}
	}
	for _, text := range p.Texts() {
		if strings.Contains(text, "b002") || strings.Contains(text, "a001") {
			t.Error("shows an account identifier:", text)
		}
	}
	if p.HasText("记录不完整") {
		t.Error("reports a gap that is not there")
	}
	for _, step := range []struct {
		click string
		want  Selection
	}{
		{"7 天", Selection{Period: "7d"}},
		{"账期", Selection{Period: "month"}},
		{"Claude", Selection{Subscription: "claude"}},
		{"报告", Selection{Page: "report"}},
		{"配置", Selection{Page: "config"}},
	} {
		if err := p.Click(step.click); err != nil {
			t.Fatal(err)
		}
		if got := p.went[len(p.went)-1]; got != step.want {
			t.Errorf("%s went to %+v", step.click, got)
		}
	}
}

func TestSubscriptionSaysWhatWasInferred(t *testing.T) {
	v := &Screen{Now: overviewNow, From: index.Midnight(overviewNow), Until: overviewNow, Days: overviewDays(), Total: stats{Requests: 1000, Unbound: 1000}}
	if p := openOverview(t, v); p.HasText("按工具推断") {
		t.Fatal("without a subscription nothing is inferred", p.Texts())
	}
	v.Select.Subscription = "claude"
	for unbound, want := range map[int64]string{1000: "全部按工具推断", 999: "99% 按工具推断", 380: "38% 按工具推断", 1: "1% 按工具推断"} {
		v.Total.Unbound = unbound
		if p := openOverview(t, v); !p.HasText(want) {
			t.Error(want, p.Texts())
		}
	}
	v.Total.Unbound = 0
	if p := openOverview(t, v); p.HasText("按工具推断") {
		t.Fatal(p.Texts())
	}
}

func TestOverviewStates(t *testing.T) {
	v := &Screen{Now: overviewNow, From: index.Midnight(overviewNow), Until: overviewNow, Notice: "来源记录有 2 处缺口"}
	if p := openOverview(t, v); !p.HasText("近 30 天没有用量记录") || !p.HasText("还没有额度读数") || !p.HasText("记录不完整") {
		t.Fatal(p.Texts())
	}
	v.Select.Subscription = "claude"
	if p := openOverview(t, v); !p.HasText("近 30 天没有 Claude 的用量") {
		t.Fatal(p.Texts())
	}
	v.Select.Subscription = ""
	risk := left("codex", "chatgpt", "one", 10080, 9)
	risk.Risk, risk.Key, risk.Exhaust = true, "alert", overviewNow.Add(26*time.Hour)
	v.Windows = []Allowance{risk}
	p := openOverview(t, v)
	if !p.HasText("可能用完") || !p.HasText("18:15") {
		t.Fatal(p.Texts())
	}
	if err := p.Click("静音这次提醒"); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(p.muted, []string{"alert"}) {
		t.Fatal(p.muted)
	}
}

// A share read before a reset says nothing about the window that runs now, on
// no page.
func TestAWindowThatHasStartedAgainShowsNoShare(t *testing.T) {
	short := stale(left("codex", "chatgpt", "one", 300, 84), 16*time.Hour)
	short.Reset = overviewNow.Add(-12 * time.Hour)
	unreported := short
	unreported.Reset = time.Time{}
	for _, one := range []Allowance{short, unreported} {
		v := &Screen{Now: overviewNow, From: index.Midnight(overviewNow), Until: overviewNow, Windows: []Allowance{one, stale(left("codex", "chatgpt", "one", 10080, 3), 16*time.Hour)}}
		for _, sub := range []string{"", "chatgpt"} {
			v.Select.Subscription = sub
			p := openOverview(t, v)
			if !p.HasText("已重置") || !p.HasText("—") || !p.HasText("3") || p.HasText("84") {
				t.Error(sub, p.Texts())
			}
			if _, ok := p.AccessNamed("窗口 已重置，16 小时前读过"); !ok {
				t.Error("it is not read out", sub)
			}
		}
	}
}

// The chart has the same year of days, however far the records go back.
func TestWeeksBeginOnAMonday(t *testing.T) {
	today := index.Midnight(overviewNow)
	for _, back := range []int{0, 200, 358, 900} {
		var days []point
		for i := back; i >= 0; i-- {
			days = append(days, point{At: today.AddDate(0, 0, -i), Total: int64(back - i + 1)})
		}
		got := pnWholeWeeks(days)
		if got[0].At.Weekday() != time.Monday || len(got) != (pnHeatWeeks-1)*pnDaysInWeek+2 || !got[len(got)-1].At.Equal(today) {
			t.Errorf("%d days back: %d days from %v", back, len(got), got[0].At)
		}
		for i, d := range got {
			if !d.At.Equal(got[0].At.AddDate(0, 0, i)) || d.At.Before(days[0].At) != (d.Total == 0) {
				t.Fatal(back, "days", i, d)
			}
		}
	}
	if got := pnWholeWeeks(nil); got != nil {
		t.Fatal(got)
	}
}

// The overview is one page: its parts stand one below the other over the
// whole width, and all but its head go up together.
func TestOverviewIsOneLongPage(t *testing.T) {
	quota := left("claude", "claude", "one", 300, 40)
	p := openOverview(t, &Screen{Now: overviewNow, From: index.Midnight(overviewNow), Until: overviewNow, Days: overviewDays(), Windows: []Allowance{quota}})
	p.Advance(3 * time.Second) // it has come in
	parts := []string{"等价估值", "每日用量", "活跃度", "订阅额度"}
	places := func() (at []float32) {
		for _, name := range parts {
			box, ok := p.Find(name)
			if !ok {
				t.Fatal("no", name)
			}
			at = append(at, box.Y)
		}
		return at
	}
	before := places()
	if !slices.IsSorted(before) || len(slices.Compact(slices.Clone(before))) != len(parts) {
		t.Fatal("two parts share a line", before)
	}
	charts := 0
	for _, a := range p.AccessAll() {
		if strings.HasPrefix(a.Name, "近 30 天每日用量") || a.Name == "近一年活跃度，67 天有用量" {
			charts++
			if box, _ := p.Find(a.Name); box.X+box.W != 980-pnPageSide || box.W != 712 {
				t.Error("it does not fill the line:", a.Name, box)
			}
		}
	}
	if charts != 2 {
		t.Fatal("not the two charts, but", charts)
	}
	head, _ := p.Find("今天")
	const up = 20
	p.Scroll(ui.Point{X: 600, Y: 400}, 0, up)
	p.Advance(time.Second)
	for i, y := range places() {
		if y != before[i]-up {
			t.Errorf("%s went from %v to %v", parts[i], before[i], y)
		}
	}
	if now, _ := p.Find("今天"); now != head {
		t.Error("the head moved", head, now)
	}
}
