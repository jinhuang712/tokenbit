package main

import (
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestGlanceLeavesOutWhatIsNoLongerSo(t *testing.T) {
	ended := stale(left("claude-desktop", "claude", "one", 300, 100), 16*time.Hour)
	ended.Reset = time.Time{}
	kept := stale(left("claude-desktop", "claude", "one", 10080, 47), 16*time.Hour)
	reset := left("codex", "chatgpt", "a", 300, 1)
	reset.Reset = overviewNow.Add(-time.Minute)
	v := &screen{Now: overviewNow, Windows: []allowance{
		ended, kept, reset, left("codex", "chatgpt", "a", 10080, 8),
		stale(left("codex", "chatgpt", "b", 10080, 85), 6*24*time.Hour),
	}}
	got := glanceAccounts(pnAccounts(v), overviewNow)
	if len(got) != 2 || got[0].sub != "chatgpt" || got[1].sub != "claude" {
		t.Fatal(got)
	}
	for _, a := range got {
		if len(a.windows) != 1 || a.windows[0].Minutes != 10080 {
			t.Fatal("kept a window that has started again", a.windows)
		}
	}
}

func TestGlanceShowsQuotaTodayAndTheWayIn(t *testing.T) {
	pool := func(name string, minutes int64, percent float64) allowance {
		a := left("antigravity-cli", "google-ai-ultra", "agy", minutes, percent)
		a.Pool = name
		return a
	}
	risk := left("codex", "chatgpt", "a", 10080, 8)
	risk.Risk, risk.Exhaust = true, overviewNow.Add(14*time.Hour)
	usd := 971.4
	v := &screen{
		Now: overviewNow, Total: stats{Token: 1_853_180_461, Requests: 10, Priced: 9, USD: &usd},
		Windows: []allowance{risk, pool("gemini", 300, 88), pool("gemini", 10080, 11), pool("claude-gpt", 300, 100), pool("claude-gpt", 10080, 83)},
	}
	opened := 0
	tt := ui.NewTesterWith(func() { glance(v, "", func() { opened++ }) }, glanceWidth, 480, ui.TesterOptions{Now: overviewNow})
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
		v             *screen
		trouble, want string
	}{
		{want: "正在读取本机用量…"},
		{v: &screen{Now: overviewNow}, want: "一天内没有额度读数"},
		{trouble: "无法更新", want: "无法更新"},
	} {
		tt := ui.NewTesterWith(func() { glance(c.v, c.trouble, func() {}) }, glanceWidth, 120, ui.TesterOptions{Now: overviewNow})
		if texts := tt.Texts(); !slices.Contains(texts, c.want) || !slices.Contains(texts, "打开") {
			t.Error(texts)
		}
		tt.Close()
	}
}
