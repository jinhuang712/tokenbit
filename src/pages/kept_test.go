package pages

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

// last is the page that was asked for last.
func (w *gatedWindow) last() Selection { return w.went[len(w.went)-1] }

// goes presses through pages one after the other.
func (w *gatedWindow) goes(t *testing.T, names ...string) {
	t.Helper()
	for _, name := range names {
		w.press(t, name)
	}
}

func openPages(t *testing.T) *gatedWindow {
	t.Helper()
	newTime(t)
	return openWindow(t)
}

// What the reader picked is there again on each page that has it, whatever lies
// between.
func TestThePickedRangeAndPlansHoldOnEveryPage(t *testing.T) {
	week, day := lastDays(7), timeRange{Period: periodYesterday}
	for _, between := range [][]string{{}, {"模型分析"}, {"订阅账本"}, {"报告"}, {"配置"}, {"订阅账本", "报告", "配置"}, {"配置", "模型分析", "配置", "报告"}} {
		w := openPages(t)
		w.goes(t, "近 7 天", "Claude")
		if len(between) > 0 {
			w.goes(t, append(between, "总览")...)
		}
		if got, want := w.last(), (Selection{Subscription: "claude", timeRange: week}); got != want {
			t.Errorf("after %v the overview is %+v, not %+v", between, got, want)
		}
		w.goes(t, "常用时间", "昨天")
		w.goes(t, append(between, "模型分析")...)
		if got, want := w.last(), (Selection{Page: "models", Subscription: "claude", timeRange: day}); got != want {
			t.Errorf("after %v the models are %+v, not %+v", between, got, want)
		}
	}
}

// A page that opened by itself with its usual range chose it for no other.
func TestAnUsualRangeStaysOnItsPage(t *testing.T) {
	w := openPages(t)
	for _, step := range []struct {
		name string
		want timeRange
	}{{"模型分析", lastDays(7)}, {"总览", timeRange{}}, {"报告", timeRange{}}, {"模型分析", lastDays(7)}} {
		if w.press(t, step.name); w.picked() != step.want {
			t.Errorf("%s opens with %v", step.name, w.picked())
		}
	}
	// Today is a choice too, once somebody made it.
	w.goes(t, "今天", "总览", "配置", "模型分析")
	if w.picked() != (timeRange{}) {
		t.Error("the models do not stay with today, but have", w.picked())
	}
}

func TestTheSettingsAreWithoutFilter(t *testing.T) {
	w := openPages(t)
	w.goes(t, "近 7 天", "Claude", "配置")
	if w.last() != (Selection{Page: "config"}) {
		t.Errorf("the settings are asked for as %+v", w.last())
	}
	if w.HasText("清除") {
		t.Error("the settings show a filter that they do not have")
	}
	w.press(t, "ChatGPT") // which shows as the only one
	if want := (Selection{Subscription: "chatgpt", timeRange: lastDays(7)}); w.last() != want {
		t.Errorf("a plan leads to %+v, not to %+v", w.last(), want)
	}
	w.goes(t, "清除", "配置", "总览")
	if want := (Selection{timeRange: lastDays(7)}); w.last() != want {
		t.Errorf("the filter that was cleared is back: %+v", w.last())
	}
}

// Each way to the settings keeps what was picked, also a link on a page.
func TestALinkToTheSettingsLosesNothing(t *testing.T) {
	w := openPages(t)
	w.goes(t, "近 7 天", "Claude")
	// The setup link is offered only when there is a check to turn on.
	ready := *w.gate.View.Peek()
	ready.Found, ready.Profiles = found("claude"), configScreen().Profiles
	w.gate.Arrive(&ready)
	w.Advance(gateRest + gateAnswer)
	w.press(t, "前往「配置」开启自动查询")
	if w.last().Page != "config" {
		t.Fatal("setup did not open")
	}
	w.press(t, "总览")
	if want := (Selection{Subscription: "claude", timeRange: lastDays(7)}); w.last() != want {
		t.Errorf("%+v, not %+v", w.last(), want)
	}
}

func TestTheLedgerAndTheReportStayInTheirPeriod(t *testing.T) {
	w := openPages(t)
	w.goes(t, "报告", "上周", "订阅账本", "上一账期", "总览", "报告")
	if w.last() != (Selection{Page: "report", Week: 1}) {
		t.Errorf("%+v", w.last())
	}
	if w.press(t, "订阅账本"); w.last() != (Selection{Page: "economics", BillingCycle: 1}) {
		t.Errorf("%+v", w.last())
	}
}

// The link to the page that shows changes nothing on it.
func TestTheLinkToTheOpenPageKeepsIt(t *testing.T) {
	for page, sel := range map[string]Selection{
		"总览":   {timeRange: lastDays(30)},
		"模型分析": {Page: "models", View: viewSpeed, Subscription: "claude", timeRange: lastDays(30)},
		"订阅账本": {Page: "economics", BillingCycle: 1, Subscription: "claude"},
		"报告":   {Page: "report", Week: 1},
		"配置":   {Page: "config"},
	} {
		w := openPages(t)
		w.load(sel)
		if w.press(t, page); w.last() != sel {
			t.Errorf("%s leads to %+v, not to %+v", page, w.last(), sel)
		}
	}
}

// A range is no part of a page without one, which would be asked for anew with
// each and show old figures.
func TestAPageWithoutARangeIsTheSameForAll(t *testing.T) {
	w := openPages(t)
	w.goes(t, "近 7 天", "报告", "总览", "账期", "报告", "总览", "今天", "报告", "配置", "总览", "近 7 天", "配置")
	kept := map[string]int{}
	for sel := range w.gate.seen {
		kept[sel.Page]++
	}
	if kept["report"] != 1 || kept["config"] != 1 || kept[""] != 3 {
		t.Error("the pages are kept as", kept)
	}
}

// The window opens again on the page that it had, and with what was picked. A
// window of another gate knows nothing of it.
func TestAWindowOpensAgainWithWhatWasPicked(t *testing.T) {
	w := openPages(t)
	w.goes(t, "近 7 天", "Claude", "报告")
	w.Close()
	w.gate.Forget()
	w.mount(t)
	w.Frame()
	if w.press(t, "总览"); w.last() != (Selection{Subscription: "claude", timeRange: lastDays(7)}) {
		t.Errorf("%+v", w.last())
	}
	other := openWindow(t)
	other.load(Selection{Page: "report"})
	if other.press(t, "总览"); other.last() != (Selection{}) {
		t.Errorf("another window has %+v", other.last())
	}
	p := openOverview(t, sidebarScreen(Selection{Page: "report"}))
	if err := p.Click("总览"); err != nil || p.went[0] != (Selection{}) {
		t.Errorf("a window without a gate has %+v, %v", p.went, err)
	}
}

// The filter tells how many it has and can be cleared from the first one on.
func TestTheFilterCountsAndClears(t *testing.T) {
	for _, said := range []struct {
		english             bool
		head, clear, counts string
	}{{false, "按订阅筛选", "清除", "已选 1 个"}, {true, "Filter by plan", "Clear", "1 selected"}} {
		inEnglish.Store(said.english)
		t.Cleanup(func() { inEnglish.Store(false) })
		for _, page := range []string{"", "models", "economics", "report"} {
			p := openOverview(t, sidebarScreen(Selection{Page: page, Subscription: "claude"}))
			if !p.HasExactText(said.head) || !p.HasExactText(said.counts) {
				t.Errorf("%q does not tell of its filter: %q", page, p.Texts())
			}
			if err := p.Click(said.clear); err != nil || len(p.went) != 1 || p.went[0] != (Selection{Page: page}) {
				t.Errorf("%q is cleared to %+v, %v", page, p.went, err)
			}
		}
		if p := openOverview(t, sidebarScreen(Selection{})); p.HasExactText(said.clear) || p.HasText(said.counts) {
			t.Error("there is something to clear without a filter")
		}
	}
}

// A screen reader hears a page as the one that is open, and a plan as pressed.
func TestPagesAndFiltersAreReadOutApart(t *testing.T) {
	w := openSidebar(t, Selection{Page: "models", Subscription: "claude"})
	for name, want := range map[string]struct{ page, picked bool }{
		"总览": {}, "模型分析": {page: true}, "报告": {}, "ChatGPT": {}, "Claude": {picked: true},
	} {
		a, ok := w.AccessByRole(ui.RoleButton, name)
		if !ok || (a.Current == ui.CurrentPage) != want.page || a.Checked != want.picked {
			t.Errorf("%s is read out as %+v", name, a)
		}
	}
}

// The square of a plan is full while it filters, and empty beside that.
func TestTheSquareOfAPlanTellsWhetherItFilters(t *testing.T) {
	w := openSidebar(t, Selection{Page: "models", Subscription: bothPlans})
	for i, name := range planNames {
		inks, picked := rowIn(t, w.Tester, name).mark(), i < 2
		if full := inks[plain(pnMarkInk)] > 0; full != picked || inks[plain(pnArrow)] > 0 == picked {
			t.Errorf("%s has a full square: %v", name, full)
		}
	}
	if rowIn(t, w.Tester, "模型分析").mark()[plain(pnMarkInk)] > 0 {
		t.Error("the link to a page has a square")
	}
}

// Leaving a detail and explicitly clearing a service filter are different
// actions when no accounts have yet been identified.
func TestClearServiceFilterBeforeFirstReading(t *testing.T) {
	for _, action := range []string{"清除", "Claude"} {
		w := openPages(t)
		w.goes(t, "Claude", action, "模型分析")
		if got := w.last(); got.Subscription.Any() || got.Account != "" {
			t.Errorf("%s left a service filter on Models: %+v", action, got)
		}
	}
}
