package main

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/tokenbit/internal/index"
)

// subscriptionScreen is a subscription with two accounts in its December.
func subscriptionScreen() *screen {
	week, whole, used, share, today := 2175.0, 9632.0, 4125.2, .428, 519.4
	usage := index.Summary{Count: 1000, Priced: 990, Estimate: &used}
	v := &screen{
		Select: selection{Subscription: "claude"}, Now: overviewNow, From: midnight(overviewNow), Until: overviewNow, Days: overviewDays(),
		Total: stats{Token: 1e9, Requests: 10, Priced: 10, USD: &today},
		Windows: []allowance{
			left("claude", "claude", "org-a", 300, 88), left("claude", "claude", "org-a", 10080, 47),
			stale(left("claude", "claude", "org-b", 10080, 59), 12*24*time.Hour),
		},
		Expected: &index.ExpectedValue{
			From: time.Date(2026, 12, 1, 0, 0, 0, 0, time.Local), End: time.Date(2027, 1, 1, 0, 0, 0, 0, time.Local),
			WeekUSD: &week, PeriodUSD: &whole, UsedShare: &share, Used: usage,
			Accounts: []index.AccountValue{
				{Account: "org-a", WeekUSD: 1010.2, LowUSD: 471, HighUSD: 1339, Windows: 2},
				{Account: "org-b", WeekUSD: 1164.8, LowUSD: 1164.8, HighUSD: 1164.8, Windows: 1},
			},
		},
	}
	for i := range 7 {
		usd := float64(700 - 100*i)
		v.Models = append(v.Models, index.ModelRow{Model: fmt.Sprint("claude-", i), Total: int64(7-i) * 1e6, Priced: 1, Nano: int64(usd * 1e9), Estimate: &usd})
	}
	return v
}

func TestSubscriptionLeadsWithItsWorth(t *testing.T) {
	p := openOverview(t, subscriptionScreen())
	// The period keeps its figures while the table follows the range.
	for _, text := range []string{"$9,630", "$4,125", "43%", "$2,170", "账号 1", "每周 $1,010", "账号 2", "每周 $1,160", "12 天前", "$519", "claude-3", "另外 3 个"} {
		if !p.HasText(text) {
			t.Error("missing", text, p.Texts())
		}
	}
	for _, text := range p.Texts() {
		if strings.Contains(text, "org-") || text == "claude-4" || text == "活跃度" {
			t.Error("should not show", text)
		}
	}
	p.Scroll(ui.Point{X: 600, Y: 400}, 0, 400) // the smallest window cuts the table
	p.Advance(time.Second)
	if err := p.Click("另外 3 个"); err != nil {
		t.Fatal(err)
	}
	if got := p.went[len(p.went)-1]; got != (selection{Page: "models", Subscription: "claude"}) {
		t.Errorf("the other models lead to %+v", got)
	}
}

func TestWorthSaysWhatItRestsOn(t *testing.T) {
	v := subscriptionScreen()
	want := "由近 30 天的用量和额度读数推算\n账号 1 每周 $1,010（2 段：$470 到 $1,340）\n账号 2 每周 $1,160\n其他电脑上的用量不在内，会使结果偏低"
	if got := pnWorthTip(v); got != want {
		t.Errorf("%q", got)
	}
	if got := pnElapsed(v.Expected, overviewNow); got != "本期 12/01 到 12/31，时间过了 70%" {
		t.Errorf("%q", got)
	}
	v.Expected.LowerBound = true
	if got := pnWorthTip(v); !strings.Contains(got, "实际更高") {
		t.Errorf("%q", got)
	}
	v.Aliases = map[string]string{"org-a": "工作"}
	if got := pnWorthTip(v); !strings.Contains(got, "\n工作 每周 $1,010") {
		t.Errorf("%q", got)
	}
}

func TestWorthWithoutAnEstimate(t *testing.T) {
	v := subscriptionScreen()
	v.Expected = &index.ExpectedValue{Used: v.Expected.Used}
	if p := openOverview(t, v); !p.HasText("—") || !p.HasText("$4,125") || p.HasText("43%") {
		t.Error(p.Texts())
	}
	v.Expected, v.Models = nil, nil
	if p := openOverview(t, v); p.HasText("本期预期总值") || !p.HasText("这段时间没有用量") {
		t.Error("a narrower filter has no worth of its own", p.Texts())
	}
}

func TestWorthOfAPlanWithPublishedLimits(t *testing.T) {
	month, week, share, local := 100.0, 50.0, .32, .24
	v := subscriptionScreen()
	v.Select.Subscription = "opencode-go"
	v.Expected = &index.ExpectedValue{
		Basis: "published_limits", Models: []string{"deepseek-v4.1-flash"}, From: v.Expected.From, End: v.Expected.End,
		WeekUSD: &week, PeriodUSD: &month, UsedShare: &share, Used: index.Summary{Count: 195, Priced: 195, Estimate: &local},
	}
	p := openOverview(t, v)
	for _, text := range []string{"$100", "$32", "32%", "$50"} {
		if !p.HasText(text) {
			t.Error("missing", text, p.Texts())
		}
	}
	if _, _, tip := pnWorthUsed(v.Expected); !strings.HasSuffix(tip, "这台电脑上记录到 $0.24") {
		t.Errorf("%q", tip)
	}
	if tip := pnWorthTip(v); !strings.Contains(tip, "deepseek-v4.1-flash") {
		t.Errorf("%q", tip)
	}
}

func TestQuotaLinesHoldFourWindows(t *testing.T) {
	account := func(id string, windows int) pnAccount { return pnAccount{id: id, windows: make([]allowance, windows)} }
	lines := pnQuotaLines([]pnAccount{account("a", 1), account("b", 2), account("c", 2), account("d", 2), account("e", 5)})
	var got []string
	for _, line := range lines {
		ids := ""
		for _, a := range line {
			ids += a.id
		}
		got = append(got, ids)
	}
	if fmt.Sprint(got) != "[ab cd e]" {
		t.Fatal(got)
	}
}

func TestSubscriptionRequestBringsItsModels(t *testing.T) {
	if q := screenRequest(selection{Subscription: "claude"}, overviewNow); q.Group != "model" || !q.Inferred {
		t.Fatalf("%+v", q)
	}
	if q := screenRequest(selection{}, overviewNow); q.Group != "" {
		t.Fatalf("%+v", q)
	}
	r := index.Report{Groups: []index.Group{
		{Key: "small", Total: 1}, {Key: "failed"}, {Key: "large", Total: 9},
	}}
	v := toScreen(selection{Subscription: "claude"}, r, overviewNow)
	if len(v.Models) != 2 || v.Models[0].Model != "large" || v.Models[1].Model != "small" {
		t.Fatalf("%+v", v.Models)
	}
	for model, want := range map[string]string{"claude-opus-5-6": "claude", "gpt-6.3-astra": "openai", "gemini-4-neon": "gemini", "deepseek-flash": "deepseek", "antigravity-model-1403": "google-ai-ultra"} {
		if got := modelLogo(model, "google-ai-ultra"); got != want {
			t.Errorf("%s has the logo of %s", model, got)
		}
	}
}
