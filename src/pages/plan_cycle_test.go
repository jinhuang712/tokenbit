package pages

import (
	"slices"
	"testing"

	"github.com/jinhuang712/tokenbit/src/index"
)

// The page of a plan goes from what is left now over its billing cycle to the
// range that is picked.
func TestAPlanGoesFromNowToItsCycleToTheRange(t *testing.T) {
	eachLanguage(t, func(bool) {
		v := charted(subscriptionScreen())
		tt := openAt(t, v, WindowWidth, 1440, 1)
		var at []float32
		for _, name := range []string{
			Say("当前额度", "Current quotas"), Say("账期价值", "Cycle value"), Say("整期等价估值", "Est. API value, full"),
			worthGrounds(v.Expected, overviewNow),
			usageScope(v), v.usageTitle(), "claude-0",
		} {
			box, ok := tt.Find(name)
			if !ok {
				t.Fatalf("no %q in %q", name, tt.Texts())
			}
			at = append(at, box.Y)
		}
		if !slices.IsSorted(at) || len(slices.Compact(slices.Clone(at))) != len(at) {
			t.Error("the parts stand at", at)
		}
		dates, _ := tt.Find(cycleText(v.Expected, v.billing("claude", v.Expected)))
		if title, _ := tt.Find(Say("账期价值", "Cycle value")); !nearPt(dates.Center().Y, title.Center().Y) {
			t.Error("the days of the cycle are not beside its title", dates, title)
		}
	})
}

// Below the figures of a cycle stands that they are no spending, and what they
// rest on.
func TestTheWorthOfACycleIsNoSpending(t *testing.T) {
	forgetScroll(t)
	p := openOverview(t, subscriptionScreen())
	if !p.HasText("按 API 价格折算") || p.HasText("实付金额见") || p.HasText("前往「订阅账本」") {
		t.Error(p.Texts())
	}
	if err := p.Click("订阅账本"); err != nil {
		t.Fatal(err)
	}
	if len(p.went) != 1 || p.went[0].Page != "economics" || p.went[0].Subscription != "claude" {
		t.Errorf("sidebar leads to %+v", p.went)
	}
}

func TestTheGroundsOfAWorth(t *testing.T) {
	worth, week, share := 100.0, 50.0, .3
	limits := func(e *index.ExpectedValue) {
		e.Basis, e.PeriodUSD, e.WeekUSD, e.UsedShare = "published_limits", &worth, &week, &share
	}
	for name, c := range map[string]struct {
		change func(e *index.ExpectedValue)
		zh, en string
	}{
		"readings": {func(*index.ExpectedValue) {}, "近 30 天的 3 个时段 · 仅计本机用量", "3 periods in 30 days · local usage only"},
		"a part inferred": {func(e *index.ExpectedValue) { e.Used.Unassigned = 380 },
			"近 30 天的 3 个时段 · 仅计本机用量 · 38% 的请求按工具推断归属", "3 periods in 30 days · local usage only · 38% of requests assigned by tool"},
		"all inferred": {func(e *index.ExpectedValue) { e.Used.Unassigned = e.Used.Count }, "近 30 天的 3 个时段 · 仅计本机用量 · 订阅归属按工具推断", "3 periods in 30 days · local usage only · plan inferred from tool"},
		"no price": {func(e *index.ExpectedValue) { e.LowerBound = true },
			"近 30 天的 3 个时段 · 仅计本机用量 · 现有数据只能估算下限", "3 periods in 30 days · local usage only · lower bound only"},
		"exceeded": {func(e *index.ExpectedValue) { e.UsedShare = nil },
			"近 30 天的 3 个时段 · 仅计本机用量 · 已用超过估值", "3 periods in 30 days · local usage only · usage exceeds estimate"},
		"nothing": {func(e *index.ExpectedValue) { e.PeriodUSD = nil },
			"暂无法估算整期：缺少同一时段的额度数据和本机用量", "estimate needs matching quota and usage data"},
		"limits": {limits, "依据官方公布的上限 · 仅计本机用量", "published limits · local usage only"},
		"limits and a month": {func(e *index.ExpectedValue) { limits(e); e.QuotaMonth = true },
			"依据官方上限和月用量", "official limits and monthly reading"},
	} {
		v := subscriptionScreen()
		c.change(v.Expected)
		eachLanguage(t, func(bool) {
			want := Say("按 API 价格折算 · ", "At API prices · ") + Say(c.zh, c.en)
			if got := worthGrounds(v.Expected, overviewNow); got != want {
				t.Errorf("%s: %q, not %q", name, got, want)
			}
			checkSmallest(t, name, v)
			if p := openOverview(t, v); !p.HasExactText(want) {
				t.Errorf("%s does not show: %q", name, p.Texts())
			}
		})
	}
}
