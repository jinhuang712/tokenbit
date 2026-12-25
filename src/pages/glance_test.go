package pages

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/tokenbit/src/quota"
)

func TestGlanceKeepsTheAccountsReadWithinADay(t *testing.T) {
	ended := stale(left("claude-desktop", "claude", "one", 300, 100), 16*time.Hour)
	ended.Reset = time.Time{}
	kept := stale(left("claude-desktop", "claude", "one", 10080, 47), 16*time.Hour)
	reset := left("codex", "chatgpt", "a", 300, 1)
	reset.Reset = overviewNow.Add(-time.Minute)
	v := &Screen{Now: overviewNow, Windows: []Allowance{
		ended, kept, reset, left("codex", "chatgpt", "a", 10080, 8),
		stale(left("codex", "chatgpt", "b", 10080, 85), 6*24*time.Hour),
	}}
	got := glanceAccounts(pnAccounts(v), overviewNow)
	if len(got) != 2 || got[0].sub != "chatgpt" || got[1].sub != "claude" {
		t.Fatal(got)
	}
	for _, a := range got {
		if len(a.windows) != 2 || !a.windows[0].Ended || a.windows[1].Ended {
			t.Fatal("a window that has started again keeps its place", a.windows)
		}
	}
	v.Windows = []Allowance{ended}
	if got = glanceAccounts(pnAccounts(v), overviewNow); len(got) != 0 {
		t.Fatal("kept an account of which nothing is known", got)
	}
}

func TestGlanceSaysWhyAReadingIsOld(t *testing.T) {
	ended := stale(left("claude-desktop", "claude", "one", 300, 100), 21*time.Hour)
	ended.Reset = time.Time{}
	v := &Screen{Now: overviewNow, Windows: []Allowance{ended, stale(left("claude-desktop", "claude", "one", 10080, 23), 21*time.Hour)}}
	check := func(code string) quota.State {
		return quota.State{Client: "claude", Subscription: "claude", Enabled: true, Code: code}
	}
	for _, tc := range []struct {
		states []quota.State
		want   string
	}{
		{nil, "未开启额度查询"},
		{[]quota.State{check("relay_missing")}, "状态栏尚未接入 Tokenbit"},
		{[]quota.State{check("relay_stale")}, "等待 Claude Code 的下一次回复"},
	} {
		v.Quota = tc.states
		tt := ui.NewTesterWith(func() { Glance(v, "", func() {}) }, GlanceWidth, 200, ui.TesterOptions{Now: overviewNow})
		texts := tt.Texts()
		for _, want := range []string{"5h", "—", "已重置", "7d", "23", tc.want} {
			if !slices.Contains(texts, want) {
				t.Errorf("no %q in %q", want, texts)
			}
		}
		if slices.Contains(texts, "100") {
			t.Error("the share of a window that has ended is unknown", texts)
		}
		tt.Close()
	}
}

func TestGlanceShowsQuotaTodayAndTheWayIn(t *testing.T) {
	pool := func(name string, minutes int64, percent float64) Allowance {
		a := left("antigravity-cli", "google-ai-ultra", "agy", minutes, percent)
		a.Pool = name
		return a
	}
	risk := left("codex", "chatgpt", "a", 10080, 8)
	risk.Risk, risk.Exhaust = true, overviewNow.Add(14*time.Hour)
	usd := 971.4
	v := &Screen{
		Now: overviewNow, Total: stats{Token: 1_853_180_461, Requests: 10, Priced: 9, USD: &usd},
		Windows: []Allowance{risk, pool("gemini", 300, 88), pool("gemini", 10080, 11), pool("claude-gpt", 300, 100), pool("claude-gpt", 10080, 83)},
	}
	opened := 0
	tt := ui.NewTesterWith(func() { Glance(v, "", func() { opened++ }) }, GlanceWidth, 480, ui.TesterOptions{Now: overviewNow})
	t.Cleanup(tt.Close)
	texts := tt.Texts()
	for _, want := range []string{"ChatGPT", "8", "Google AI Ultra", "88", "11", "100", "83", "今天", "1.85B", "$971", "+"} {
		if !slices.Contains(texts, want) {
			t.Errorf("no %q in %q", want, texts)
		}
	}
	if slices.Contains(texts, "重置") || slices.Contains(texts, "用完") {
		t.Error("the clock and the hourglass say that already", texts)
	}
	if err := tt.Click("打开"); err != nil || opened != 1 {
		t.Fatal("the way in does nothing", err)
	}
}

func TestGlanceSaysWhyItIsEmpty(t *testing.T) {
	for _, c := range []struct {
		v             *Screen
		trouble, want string
	}{
		{want: "正在读取本机用量…"},
		{v: &Screen{Now: overviewNow}, want: "24 小时内没有额度数据"},
		{trouble: "无法更新", want: "无法更新"},
	} {
		tt := ui.NewTesterWith(func() { Glance(c.v, c.trouble, func() {}) }, GlanceWidth, 120, ui.TesterOptions{Now: overviewNow})
		if texts := tt.Texts(); !slices.Contains(texts, c.want) || !slices.Contains(texts, "打开") {
			t.Error(texts)
		}
		tt.Close()
	}
}

// The panel is made anew under a resting pointer too, and keeps its tip.
func TestThePanelKeepsItsTip(t *testing.T) {
	used := func(left float64) *Screen {
		return &Screen{Now: overviewNow, Windows: []Allowance{{
			Subscription: "chatgpt", Account: "a", Pool: "codex", Minutes: 300, Remaining: &left,
			AsOf: overviewNow.Add(-time.Minute), Reset: overviewNow.Add(time.Hour), Origin: "a source",
		}}}
	}
	view := ui.NewSignal(used(40))
	tt := ui.NewTesterWith(func() {
		ui.Dynamic(func() { Glance(view.Get(), "", func() {}) })
	}, GlanceWidth, 200, ui.TesterOptions{Now: overviewNow})
	defer tt.Close()
	tt.Advance(time.Second)
	at, ok := tt.Find("40")
	if !ok {
		t.Fatal(tt.Texts())
	}
	tt.MoveTo(ui.Point{X: at.X + at.W/2, Y: at.Y + at.H/2})
	tt.Advance(time.Second)
	tip := func() bool { return strings.Contains(strings.Join(tt.Texts(), " "), "a source · ") }
	if !tip() {
		t.Fatal("no tip", tt.Texts())
	}
	view.Set(used(39))
	for frame := range 60 {
		tt.Frame()
		if !tip() {
			t.Fatal("the tip went at frame", frame, tt.Texts())
		}
	}
}
