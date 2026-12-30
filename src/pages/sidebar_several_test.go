package pages

import (
	"slices"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const (
	bothPlans  Subs = "chatgpt,claude"
	threePlans Subs = "chatgpt,claude,google-ai-ultra"
	everyPlan  Subs = "chatgpt,claude,google-ai-ultra,opencode-go"
)

var planNames = []string{"ChatGPT", "Claude", "Google AI Ultra", "OpenCode Go"}

func TestClicksPickSeveralPlans(t *testing.T) {
	week, speed := timeRange{Period: "7d"}, Selection{Page: "models", View: viewSpeed, Period: periodMonth}
	speed.Subscription = "claude"
	faster := speed
	faster.Subscription = bothPlans
	for _, c := range []struct {
		name  string
		from  Selection
		click string
		want  Selection
	}{
		{"the first", Selection{timeRange: week}, "Claude", Selection{Subscription: "claude", timeRange: week}},
		{"switch plans", Selection{Subscription: "claude", timeRange: week}, "ChatGPT", Selection{Subscription: "chatgpt", timeRange: week}},
		{"switch back", Selection{Subscription: "chatgpt"}, "Claude", Selection{Subscription: "claude"}},
		{"a second speed", speed, "ChatGPT", faster},
		{"a second in the ledger", Selection{Page: "economics", BillingCycle: 1, Subscription: "claude"}, "ChatGPT", Selection{Page: "economics", BillingCycle: 1, Subscription: bothPlans}},
		{"a second in the report", Selection{Page: "report", Week: 1, Subscription: "claude"}, "ChatGPT", Selection{Page: "report", Week: 1, Subscription: bothPlans}},
		{"from the settings", Selection{Page: "config"}, "ChatGPT", Selection{Subscription: "chatgpt"}},
		{"the overview has no combined detail", Selection{Subscription: bothPlans, timeRange: week}, "总览", Selection{timeRange: week}},
		{"return from several plans", Selection{Page: "report", Subscription: bothPlans}, "总览", Selection{}},
		{"the models take them along", Selection{Subscription: bothPlans}, "模型分析", Selection{Page: "models", Subscription: bothPlans, timeRange: usualRange("models")}},
		{"clear the overview", Selection{Subscription: bothPlans, timeRange: week}, "清除", Selection{timeRange: week}},
		{"clear the models", faster, "清除", Selection{Page: "models", View: viewSpeed, timeRange: speed.timeRange}},
		{"clear the ledger", Selection{Page: "economics", BillingCycle: 1, Subscription: threePlans}, "清除", Selection{Page: "economics", BillingCycle: 1}},
		{"clear the report", Selection{Page: "report", Week: 1, Subscription: everyPlan}, "清除", Selection{Page: "report", Week: 1}},
	} {
		p := openOverview(t, sidebarScreen(c.from))
		if err := p.Click(c.click); err != nil {
			t.Fatal(c.name, err)
		}
		if len(p.went) != 1 || p.went[0] != c.want {
			t.Errorf("%s: went to %+v, want %+v", c.name, p.went, c.want)
		}
	}
}

func TestThePlansStandUnderTheirHead(t *testing.T) {
	for _, said := range []struct {
		english                      bool
		head, lift, report, overview string
	}{{false, "按订阅筛选", "清除", "报告", "总览"}, {true, "Filter by plan", "Clear", "Report", "Overview"}} {
		inEnglish.Store(said.english)
		t.Cleanup(func() { inEnglish.Store(false) })
		for picked, lifts := range map[Subs]bool{"": false, "chatgpt": true, bothPlans: true, everyPlan: true} {
			w := openSidebar(t, Selection{Subscription: picked})
			head, ok := w.Find(said.head)
			first, above := rowIn(t, w.Tester, "ChatGPT").box, rowIn(t, w.Tester, said.report).box
			if !ok || head.X != first.X+pnNavPad {
				t.Fatalf("%q: the head is at %v, the rows at %v", picked, head, first)
			}
			top := head.Center().Y - pnSubHeadTall/2
			if over, under := top-above.Y-above.H, first.Y-top-pnSubHeadTall; over != pnSideSection || under != pnSubHeadGap {
				t.Errorf("%q: %v above the head and %v below it", picked, over, under)
			}
			lift, ok := w.Find(said.lift)
			if ok != lifts {
				t.Errorf("%q: what lifts them all shows: %v", picked, ok)
			}
			if ok && (lift.X+lift.W != first.X+first.W-pnNavPad || lift.Center().Y != head.Center().Y) {
				t.Errorf("%q: %v is not in line with the ends of the rows %v and with the head %v", picked, lift, first, head)
			}
			checkTexts(t, "the sidebar with "+string(picked), w.Tester, ui.TitleBar{})
		}
	}
	v := sidebarScreen(Selection{})
	v.Found, v.Windows = nil, nil
	if w := openPage(t, v); w.HasExactText("Filter by plan") {
		t.Error("there is a head without a plan")
	}
}

// around are the inks of a text and of what it lies on.
func around(tt *ui.Tester, box ui.Rect) sidebarRow { return sidebarRow{tt.Image(), box} }

func TestWhatLiftsThemAllLightsUp(t *testing.T) {
	w := openSidebar(t, Selection{Subscription: bothPlans})
	box, _ := w.Find("清除")
	box.Y, box.H = box.Center().Y-pnSubHeadTall/2, pnSubHeadTall
	look := func(when string, ground, ink, not s.Color) {
		t.Helper()
		inks := around(w.Tester, box).inks(0, box.W)
		if !hasNear(inks, plain(ground)) || !hasNear(inks, plain(ink)) || hasNear(inks, plain(not)) {
			t.Error("it does not look as it should", when)
		}
	}
	look("at rest", pnBase, pnMute, pnInk)
	w.MoveTo(box.Center())
	w.Advance(2 * pnSoftTime)
	look("under the pointer", pnCard, pnInk, pnBase)
	w.MoveTo(away)
	settle(t, w.Tester)
	look("once the pointer left", pnBase, pnMute, pnInk)
}

func TestSeveralPickedPlansLookPicked(t *testing.T) {
	for _, c := range []struct {
		sel    Selection
		page   string
		picked []string
	}{
		{Selection{Subscription: bothPlans}, "总览", planNames[:2]},
		{Selection{Subscription: threePlans}, "总览", planNames[:3]},
		{Selection{Subscription: everyPlan}, "总览", planNames},
		{Selection{Page: "models", Subscription: bothPlans}, "模型分析", planNames[:2]},
		{Selection{Page: "economics", Subscription: bothPlans}, "订阅账本", planNames[:2]},
		{Selection{Page: "report", Subscription: bothPlans}, "报告", planNames[:2]},
	} {
		w := openSidebar(t, c.sel)
		for _, name := range []string{"总览", "模型分析", "订阅账本", "报告"} {
			if lit := rowIn(t, w.Tester, name).name()[plain(pnInk)] > 0; lit != (name == c.page) {
				t.Errorf("%+v: %s is lit: %v", c.sel, name, lit)
			}
		}
		for i, name := range planNames {
			row, ground, ink := rowIn(t, w.Tester, name), pnBase, pnMute
			if slices.Contains(c.picked, name) {
				ground, ink = pnSelect, pnInk
			}
			if !row.lies(ground) || row.name()[plain(ink)] == 0 {
				t.Errorf("%+v: %s does not look as it should", c.sel, name)
			}
			if i == 0 {
				continue
			}
			before := rowIn(t, w.Tester, planNames[i-1]).box
			if apart := row.box.Y - before.Y - before.H; apart != pnSubGap {
				t.Errorf("%s is %v below %s", name, apart, planNames[i-1])
			}
			between := row.img.RGBAAt(int(row.box.Center().X*sidebarScale), int((row.box.Y-pnSubGap/2.)*sidebarScale))
			if !near(between, plain(pnBase)) {
				t.Errorf("%+v: %s runs into %s", c.sel, name, planNames[i-1])
			}
		}
	}
}

func TestEachOfSeveralPlansKeepsItsOwnWarning(t *testing.T) {
	w := openSidebar(t, Selection{Subscription: "claude,google-ai-ultra"})
	for _, plan := range []struct{ name, other string }{{"Claude", "Google AI Ultra"}, {"Google AI Ultra", "Claude"}} {
		if err := w.Hover(plan.name); err != nil {
			t.Fatal(err)
		}
		w.Advance(3 * pnSoftTime)
		on, off := rowIn(t, w.Tester, plan.name), rowIn(t, w.Tester, plan.other)
		if !on.lies(pnRaise) || !on.rests(plan.name == "Google AI Ultra") {
			t.Error(plan.name, "changes its warning under the pointer")
		}
		if !off.lies(pnSelect) || !off.rests(plan.other == "Google AI Ultra") {
			t.Error(plan.other, "is not calm beside it")
		}
	}
}

func TestOneOfSeveralPlansSaysSo(t *testing.T) {
	for _, said := range []struct {
		english    bool
		risk, tip  string
		count, one int
	}{
		{false, "额度可能提前用完", "已选 2 个订阅，再次点击移除此项", 2, 1},
		{true, "The quota may run out early", "One of 2 selected plans; click again to remove", 2, 1},
	} {
		inEnglish.Store(said.english)
		t.Cleanup(func() { inEnglish.Store(false) })
		calm, risky := pnSubItem{sub: "claude"}, pnSubItem{sub: "google-ai-ultra", risk: true}
		if got := calm.pickedTip(said.count); got != said.tip {
			t.Errorf("%q", got)
		}
		if got := risky.pickedTip(said.count); got != said.risk+"\n"+said.tip {
			t.Errorf("%q", got)
		}
		if calm.pickedTip(said.one) == said.tip {
			t.Error("a single one speaks of several")
		}
		w := openSidebar(t, Selection{Subscription: "claude,google-ai-ultra"})
		if err := w.Hover("Google AI Ultra"); err != nil {
			t.Fatal(err)
		}
		w.Advance(time.Second)
		if !w.HasExactText(said.risk + "\n" + said.tip) {
			t.Errorf("the row does not say it: %q", w.Texts())
		}
	}
}

func TestPickedPlansAreListedOneByOne(t *testing.T) {
	v := &Screen{Select: Selection{Subscription: "claude,old-one"}, Found: found("chatgpt", "claude")}
	var got []string
	for _, it := range pnSubs(v) {
		got = append(got, it.sub)
	}
	if !slices.Equal(got, []string{"chatgpt", "claude", "old-one"}) {
		t.Errorf("%q", got)
	}
}

// The keyboard passes what lifts them all on its way to the plans, and stays on
// its row as that comes and goes.
func TestTheKeyboardStaysOnItsPlan(t *testing.T) {
	w := openSidebarWindow(t)
	enter := func(want Subs) {
		t.Helper()
		before := len(w.went)
		w.Key(0, ui.KeyEnter)
		if len(w.went) != before+1 || w.went[before] != (Selection{Subscription: want}) {
			t.Fatalf("led to %+v, want %q", w.went[before:], want)
		}
		w.bring(w.went[before])
		w.Advance(2 * pnSoftTime)
	}
	step := func(mods ui.Modifiers, want string) {
		t.Helper()
		w.Key(mods, ui.KeyTab)
		w.Frame()
		if got := w.focused(); got != want {
			t.Fatalf("the next stop is %q, not %q", got, want)
		}
	}
	for _, stop := range []string{"刷新", "总览", "模型分析", "订阅账本", "报告", "ChatGPT"} {
		step(0, stop)
	}
	enter("chatgpt")
	step(0, "Claude")
	enter("claude") // switch without moving focus
	if w.focused() != "Claude" {
		t.Error("the ring left the plan")
	}
	enter("") // and goes again
	enter("claude")
	step(ui.Shift, "ChatGPT")
	step(ui.Shift, "清除全部订阅筛选")
	step(ui.Shift, "报告")
	step(0, "清除全部订阅筛选")
	enter("") // the word itself, which is gone now
	if got := w.focused(); got != "ChatGPT" {
		t.Errorf("the keyboard is on %q", got)
	}
	enter("chatgpt")
	if w.focused() != "ChatGPT" {
		t.Error("the ring did not come along")
	}
}

// A click leaves no ring behind on a plan that nobody asked for.
func TestAClickThatLiftsThemAllMovesNoFocus(t *testing.T) {
	w := openSidebarWindow(t)
	w.gate.Open(Selection{Subscription: bothPlans})
	w.bring(Selection{Subscription: bothPlans})
	settle(t, w.Tester)
	box, _ := w.Find("清除")
	w.ClickAt(box.Center())
	w.bring(Selection{})
	settle(t, w.Tester)
	if got := w.focused(); got != "" || w.went[len(w.went)-1] != (Selection{}) {
		t.Errorf("%q has the focus after %+v", got, w.went)
	}
}

// Several plans are the overview with other figures, and one has its own page.
func TestSeveralPlansStayOnTheOverview(t *testing.T) {
	for picked, same := range map[Subs]bool{"": true, bothPlans: true, everyPlan: true, "claude": false} {
		if got := (Selection{Subscription: picked}).moving() == (Selection{}).moving(); got != same {
			t.Errorf("%q is the same page: %v", picked, got)
		}
	}
	w := openPage(t, sidebarScreen(Selection{}))
	for _, step := range []struct {
		to    Subs
		turns bool
	}{{bothPlans, false}, {threePlans, false}, {"", false}, {"claude", true}, {bothPlans, true}} {
		w.view.Set(sidebarScreen(Selection{Subscription: step.to}))
		w.Frame()
		if turns := pnMoves.in.Peek() < 1; turns != step.turns {
			t.Errorf("going to %q the page comes in anew: %v", step.to, turns)
		}
		settle(t, w.Tester)
	}
}
