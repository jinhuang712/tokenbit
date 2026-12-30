package pages

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestPlanPagePaceAndSwitching(t *testing.T) {
	v := planScreen()
	p := openOverview(t, v)
	for _, label := range []string{"ChatGPT 1", "ChatGPT 2", "按时间均摊", "实际已用", "4.8%", "未来 24 小时建议用量", "预计用完"} {
		if !p.HasExactText(label) {
			t.Error("missing", label, p.Texts())
		}
	}
	if p.HasExactText("87") || p.HasExactText("ChatGPT") {
		t.Error("another account or a parent plan", p.Texts())
	}
	for _, label := range []string{"多选", "完成", "清除", "已选 2 个订阅"} {
		if p.HasExactText(label) {
			t.Errorf("account page still shows %s", label)
		}
	}
}

func TestAccountClicksAlwaysReplace(t *testing.T) {
	v := planScreen()
	p := openOverview(t, v)
	for _, mods := range []ui.Modifiers{0, ui.Cmd, ui.Ctrl, ui.Shift} {
		p.HoldModifiers(mods)
		for _, c := range []struct{ row, sub, id string }{
			{"ChatGPT 1", "chatgpt", "a"}, {"Claude 1", "claude", "org-a"}, {"ChatGPT 2", "chatgpt", "b"}, {"总览", "", ""},
		} {
			if err := p.Click(c.row); err != nil {
				t.Fatal(err)
			}
			want := Selection{Subscription: Subs(c.sub), Account: c.id, timeRange: v.Select.timeRange}
			if got := p.went[len(p.went)-1]; got != want {
				t.Errorf("%s with %v led to %+v", c.row, mods, got)
			}
		}
	}
}

func TestAccountSelectionAcrossPlanFilters(t *testing.T) {
	v := planScreen()
	k := keeper{}
	k.note(v.Select)
	for _, page := range []string{"models", "economics", "report", "config"} {
		other := k.page(v.Select, page)
		if other.Account != "" || page != "config" && other.Subscription != "chatgpt" {
			t.Fatal(other)
		}
		k.note(other)
		v.Going = &other
		if got := v.resolvePlan(k.page(other, "")); got != v.Select {
			t.Fatal(got)
		}
	}
}

func TestAServiceFilterNeverOpensMergedAccounts(t *testing.T) {
	for _, sub := range []Subs{"chatgpt", bothPlans} {
		v := planScreen()
		v.Select = Selection{Page: "report", Subscription: sub}
		p := openOverview(t, v)
		if err := p.Click("总览"); err != nil {
			t.Fatal(err)
		}
		if got := p.went[len(p.went)-1]; got.Account != "" || got.Subscription.Any() {
			t.Fatal(got)
		}
	}
}

func TestNewlyDiscoveredAccountsRequireTheirOwnQuery(t *testing.T) {
	for _, n := range []int{1, 2} {
		w := openWindow(t)
		v := planScreen()
		v.Select.Account = ""
		v.Windows = []Allowance{left("codex", "chatgpt", "a", weeklyWindowMinutes, 87)}
		if n == 2 {
			v.Windows = append(v.Windows, left("codex", "chatgpt", "b", weeklyWindowMinutes, 31))
		}
		w.gate.Open(v.Select)
		w.gate.Arrive(v)
		want := v.Select
		if n == 1 {
			want.Account = "a"
		} else {
			want.Subscription = ""
		}
		if w.last() != want || w.gate.seen[v.Select] != nil {
			t.Fatalf("%d accounts: wrong target or cached combined results: %+v", n, w.last())
		}
	}
}

func TestOverviewPreservesAnalysisFilters(t *testing.T) {
	for _, sub := range []Subs{"chatgpt", bothPlans} {
		v := planScreen()
		v.Select = Selection{Page: "models", Subscription: sub, timeRange: lastDays(7)}
		k := keeper{}
		k.note(v.Select)
		home := v.resolvePlan(k.page(v.Select, ""))
		if home.Subscription.Any() || home.Account != "" {
			t.Fatal(home)
		}
		k.note(home)
		for _, page := range []string{"models", "economics", "report"} {
			if other := k.page(home, page); other.Subscription != sub || other.Account != "" {
				t.Fatal(other)
			}
		}
	}
}

func TestOverviewLeavesAPlanWithNoKnownAccount(t *testing.T) {
	v := planScreen()
	v.Select = Selection{Subscription: "opencode-go", timeRange: lastDays(7)}
	p := openOverview(t, v)
	if err := p.Click("总览"); err != nil {
		t.Fatal(err)
	}
	if got := p.went[len(p.went)-1]; got != (Selection{timeRange: lastDays(7)}) {
		t.Fatal(got)
	}
}
