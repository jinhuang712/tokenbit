package pages

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

type gatedWindow struct {
	*ui.Tester
	gate *Gate
	went []Selection
}

// openWindow shows the overview behind a gate, as the window does, with a logo
// that only moves for a reason.
func openWindow(t *testing.T) *gatedWindow {
	t.Helper()
	stillLogo(t)
	pnFocus = focusKeeper{at: -1}
	w := &gatedWindow{}
	w.gate = NewGate(func(v Selection) { w.went = append(w.went, v) })
	w.mount(t)
	w.arrive(Selection{}, 1)
	return w
}

// mount shows the gate in a window of its own, as the app does each time the
// user opens the window again.
func (w *gatedWindow) mount(t *testing.T) {
	t.Helper()
	w.Tester = ui.NewTesterWith(func() {
		w.gate.Mount(func() {
			ui.Dynamic(func() {
				if v := w.gate.View.Get(); v != nil {
					panel(v, w.gate.Open, func(string) { w.gate.Ask() })
				}
			})
		})
	}, 1130, 760, ui.TesterOptions{Now: overviewNow})
	t.Cleanup(w.Close)
}

// arrive brings figures from the background, told apart by their requests.
func (w *gatedWindow) arrive(sel Selection, requests int64) {
	at := sel.at(overviewNow)
	w.gate.Arrive(charted(&Screen{Select: sel, Found: found("chatgpt", "claude"), Now: overviewNow, From: at.from, Until: at.until, Days: overviewDays(), Total: stats{Requests: requests}}))
	w.Frame()
}

func (w *gatedWindow) shown() int64 { return w.gate.View.Peek().Total.Requests }

func (w *gatedWindow) middle(t *testing.T, name string) ui.Point {
	t.Helper()
	box, ok := w.Find(name)
	if !ok {
		t.Fatal(name, "is not there", w.Texts())
	}
	return ui.Point{X: box.X + box.W/2, Y: box.Y + box.H/2}
}

func TestClickLivesThroughNewFigures(t *testing.T) {
	w := openWindow(t)
	at := w.middle(t, "报告")
	w.Press(at, 0)
	w.arrive(Selection{}, 2)
	w.Release(at)
	if len(w.went) != 1 || w.went[0].Page != "report" {
		t.Fatal("the click was lost", w.went)
	}
}

// Whoever reads a day keeps it as new figures come, with what they say: in the
// tip of a chart, and at the title of the activity.
func TestWhatIsReadLivesThroughNewFigures(t *testing.T) {
	w := openWindow(t)
	sel := Selection{timeRange: lastDays(7)}
	w.gate.Open(sel)
	w.arrive(sel, 1)
	w.Advance(3 * time.Second) // the page has come in
	year, _ := w.Find("近一年活跃度，67 天有用量")
	h := heat{days: pnWholeWeeks(overviewDays())}
	i, sc := len(h.days)-4, h.scale(year.W)
	for name, at := range map[string]ui.Point{
		"a chart":      w.theChart(t, "近 7 天每日用量")(3),
		"the activity": {X: year.X + pnAxisRoom + (float32(i/pnDaysInWeek-sc.skip)+.4)*sc.pitch, Y: year.Y + (float32(i%pnDaysInWeek)+.4)*sc.row},
	} {
		w.MoveTo(at)
		w.Advance(time.Second)
		if text := strings.Join(w.Texts(), " "); !strings.Contains(text, "12/19") || !strings.Contains(text, "没有记录") {
			t.Fatalf("%s does not tell of the day: %s", name, text)
		}
		more := *w.gate.View.Peek()
		more.Days = overviewDays()
		more.Days[len(more.Days)-4].Total = 7e6
		more.Usage = slices.Clone(more.Usage)
		more.Usage[3].Total = 7e6
		w.gate.Arrive(&more)
		w.Advance(gateRest)
		for frame := range 120 {
			if text := strings.Join(w.Texts(), " "); !strings.Contains(text, "12/19") || !strings.Contains(text, "7.0M") {
				t.Fatalf("%s lost the day %d frames after the new figures: %s", name, frame, text)
			}
			w.Frame()
		}
		w.MoveTo(ui.Point{X: 500, Y: 90})
		w.arrive(sel, 1)
		w.Advance(gateRest + time.Second)
	}
}

func TestFiguresWaitForThePointer(t *testing.T) {
	w := openWindow(t)
	at := w.middle(t, "报告")
	w.MoveTo(at)
	w.arrive(Selection{}, 2)
	if w.shown() != 1 {
		t.Fatal("figures replaced the window under the pointer")
	}
	w.Advance(gateRest + time.Second)
	if w.shown() != 2 {
		t.Fatal("figures did not show once the pointer rested")
	}
	w.MoveTo(at)
	w.arrive(Selection{}, 3)
	for range int(gateLongest / time.Second) {
		at.X++
		w.MoveTo(at)
		w.Advance(time.Second)
	}
	if w.shown() != 3 {
		t.Fatal("a pointer that never rests held the figures back")
	}
}

func TestSeenPageShowsAtOnce(t *testing.T) {
	w := openWindow(t)
	claude := Selection{Subscription: "claude"}
	w.gate.Open(claude)
	w.Frame()
	if v := w.gate.View.Peek(); v.at() != claude || v.Select == claude {
		t.Fatal("the sidebar does not mark where it is going", v.at())
	}
	w.arrive(Selection{}, 2)
	if w.gate.View.Peek().at() != claude {
		t.Fatal("figures of the page that was left came back")
	}
	w.arrive(claude, 10)
	w.gate.Open(Selection{})
	if w.shown() != 2 {
		t.Fatal("a page that was open before did not show at once")
	}
	w.MoveTo(w.middle(t, "报告"))
	w.arrive(Selection{}, 3)
	if w.shown() != 3 {
		t.Fatal("the first new figures of a page waited")
	}
	w.arrive(Selection{}, 4)
	if w.shown() != 3 {
		t.Fatal("later figures did not wait")
	}
}

func TestActionShowsItsResultAtOnce(t *testing.T) {
	w := openWindow(t)
	w.MoveTo(w.middle(t, "报告"))
	w.gate.Ask()
	w.arrive(Selection{}, 2)
	if w.shown() != 2 {
		t.Fatal("the result of an action waited")
	}
	w.Advance(gateAnswer + 100*time.Millisecond)
	w.arrive(Selection{}, 3)
	if w.shown() != 2 {
		t.Fatal("figures that nobody asked for did not wait")
	}
}

func TestNewWindowForgetsWhatTheClosedOneWaitedFor(t *testing.T) {
	w := openWindow(t)
	w.gate.Ask()
	w.MoveTo(w.middle(t, "报告"))
	w.Close()
	w.mount(t)
	w.Frame()
	w.MoveTo(w.middle(t, "报告"))
	w.arrive(Selection{}, 2)
	if w.shown() != 2 {
		t.Fatal("the window opened again with old figures")
	}
	w.arrive(Selection{}, 3)
	if w.shown() != 2 {
		t.Fatal("an action of the closed window let figures through")
	}
}

func TestNewFiguresKeepThePlace(t *testing.T) {
	w := openWindow(t)
	w.Resize(980, 320) // shorter than the page
	top := w.middle(t, "活跃度")
	w.Scroll(ui.Point{X: 600, Y: 200}, 0, 60)
	w.Advance(time.Second)
	at := w.middle(t, "活跃度")
	if at == top {
		t.Fatal("the page did not scroll")
	}
	w.arrive(Selection{}, 2)
	w.Advance(gateRest + time.Second)
	if w.shown() != 2 || w.middle(t, "活跃度") != at {
		t.Fatal("the page jumped", w.shown(), at, w.middle(t, "活跃度"))
	}
}

func (w *gatedWindow) focused() string {
	for _, a := range w.AccessAll() {
		if a.Focused {
			return a.Name
		}
	}
	return ""
}

// The keyboard keeps its place while the figures change and while it leads
// from page to page.
func TestKeyboardKeepsItsPlace(t *testing.T) {
	w := openWindow(t)
	for _, stop := range []string{"刷新", "总览", "模型分析", "订阅账本", "报告"} {
		w.Key(0, ui.KeyTab)
		w.Frame()
		if got := w.focused(); got != stop {
			t.Fatalf("Tab led to %q, not to %q", got, stop)
		}
	}
	w.arrive(Selection{}, 2)
	w.Advance(gateLongest)
	if w.shown() != 2 || w.focused() != "报告" {
		t.Fatalf("new figures moved the focus to %q", w.focused())
	}
	w.Key(0, ui.KeyEnter)
	w.arrive(Selection{Page: "report"}, 3)
	if len(w.went) != 1 || w.shown() != 3 || w.focused() != "报告" {
		t.Fatalf("went %v, focus on %q", w.went, w.focused())
	}
	w.Key(0, ui.KeyTab)
	w.Frame()
	if got := w.focused(); got != "ChatGPT" {
		t.Fatalf("the next stop is %q", got)
	}
}

// bring has a screen of the background tell whether a refresh runs.
func (w *gatedWindow) bring(sel Selection, requests int64, refreshing bool) {
	w.gate.Arrive(&Screen{Select: sel, Now: overviewNow, Days: overviewDays(), Total: stats{Requests: requests}, Refreshing: refreshing})
	w.Frame()
}

// A refresh that starts or ends while the pointer is busy updates the sidebar
// right away and holds the page rebuild until the pointer rests.
func TestARefreshUpdatesSidebarWhilePointerIsBusy(t *testing.T) {
	w := openWindow(t)
	w.bring(Selection{}, 1, false)
	at := w.middle(t, "刷新")
	reads := func() { // the pointer moves a little all the time
		for range 4 {
			at.X++
			w.MoveTo(at)
			at.X--
			w.MoveTo(at)
			w.Advance(gateAnswer / 3)
		}
	}
	reads()
	w.bring(Selection{}, 1, true)
	if !pnRefreshing.Peek() || !pnSide.sync.turns(pnSide.window.Now()) {
		t.Fatal("the sidebar does not tell of the begin")
	}
	if w.gate.View.Peek().Refreshing {
		t.Fatal("the page was rebuilt under a moving pointer")
	}
	reads()
	w.bring(Selection{}, 2, true)
	if w.shown() != 1 {
		t.Fatal("figures on the way to its end do not wait")
	}
	w.bring(Selection{}, 3, false)
	w.lands(t)
	if w.shown() != 1 {
		t.Fatal("the page was rebuilt under a moving pointer at the end")
	}
	w.Advance(gateRest + time.Second)
	if v := w.gate.View.Peek(); v.Refreshing || w.shown() != 3 {
		t.Fatal("the figures did not show once the pointer rested", w.shown(), v.Refreshing)
	}
}

// Refresh completion between press and release lands the sidebar without
// dropping the click, even during the answer window of an earlier action.
func TestClickLivesThroughRefreshCompletion(t *testing.T) {
	w := openWindow(t)
	v := &Screen{Now: overviewNow, Days: overviewDays(), Total: stats{Requests: 1}, Refreshing: true, Refresh: func() {}}
	w.gate.Arrive(v)
	w.Frame()
	w.gate.Ask()
	at := w.middle(t, "报告")
	w.Press(at, 0)
	w.bring(Selection{}, 2, false)
	if pnSide.refreshing || pnRefreshing.Peek() || pnSide.sync.lands.IsZero() {
		t.Fatal("the sidebar did not begin landing")
	}
	if w.shown() != 1 {
		t.Fatal("the page was rebuilt during a press")
	}
	w.Release(at)
	if len(w.went) != 1 || w.went[0].Page != "report" {
		t.Fatal("the click was lost", w.went)
	}
}

// A page that was open before shows again as it was, but for the refresh.
func TestASeenPageKnowsOfTheRefresh(t *testing.T) {
	w := openWindow(t)
	claude, chatgpt := Selection{Subscription: "claude"}, Selection{Subscription: "chatgpt"}
	runs := func(sel Selection, want bool) {
		t.Helper()
		w.gate.Open(sel)
		w.Frame()
		if v := w.gate.View.Peek(); v.at() != sel || v.Refreshing != want {
			t.Fatalf("%+v shows a refresh: %v", v.at(), v.Refreshing)
		}
	}
	w.bring(Selection{}, 1, true)
	runs(claude, true)
	w.bring(claude, 2, true)
	runs(Selection{}, true)
	w.bring(Selection{}, 3, false) // it is over
	runs(claude, false)
	runs(chatgpt, false)
	w.bring(chatgpt, 4, true) // the next one
	runs(Selection{}, true)
	runs(claude, true)
	runs(chatgpt, true)
	if w.gate.View.Peek() != w.gate.seen[chatgpt] {
		t.Fatal("a page that knows of the refresh is copied")
	}
	if w.gate.seen[Selection{}].Refreshing {
		t.Fatal("the page that was kept changed too")
	}
}

func TestARefreshShowsItsResultAtOnce(t *testing.T) {
	w := openWindow(t)
	asked := 0
	v := &Screen{Now: overviewNow, Days: overviewDays(), Refresh: func() { asked++ }}
	w.gate.Arrive(v)
	w.MoveTo(w.middle(t, "报告"))
	v.Refresh()
	w.bring(Selection{}, 7, false)
	if asked != 1 || w.shown() != 7 {
		t.Fatal("what the user asked for waits", asked, w.shown())
	}
}

// What refreshed in a window that was closed is unknown to the next one.
func TestANewWindowForgetsTheRefresh(t *testing.T) {
	w := openWindow(t)
	w.bring(Selection{}, 1, true)
	w.Close()
	w.gate.Forget()
	if w.gate.refreshing {
		t.Fatal("the refresh outlives its window")
	}
	w.mount(t)
	w.Frame()
	if w.gate.View.Peek().Refreshing || pnSide.sync.turns(pnSide.window.Now()) {
		t.Fatal("the button turns for the window that was closed")
	}
}

// openBusyPanel is a page whose panel of the time is open while a refresh runs.
func openBusyPanel(t *testing.T) *gatedWindow {
	t.Helper()
	w := openRange(t, Selection{})
	w.bring(Selection{}, 1, true)
	pnTime.shown.Set(true)
	w.Frame()
	if !w.gate.held {
		t.Fatal("the panel is not open", w.Texts())
	}
	return w
}

// lands has the button and the logo come to rest, under a page that stays.
func (w *gatedWindow) lands(t *testing.T) {
	t.Helper()
	if pnSide.sync.lands.IsZero() || pnSide.refreshing || pnRefreshing.Peek() {
		t.Fatal("the button goes on turning")
	}
	w.Advance(2 * time.Second)
	if now := pnSide.window.Now(); !pnSide.sync.rests(now) || pnSide.hops.pace != paceIdle {
		t.Fatal("the sidebar does not come to rest")
	}
}

// The user picks a time while a refresh ends. The button tells of it, and the
// panel stays as it is.
func TestARefreshLeavesTheOpenPanelAlone(t *testing.T) {
	w := openBusyPanel(t)
	was := pnStanding.now
	w.gate.Ask() // as the click on the button did
	w.bring(Selection{}, 7, false)
	if w.shown() != 1 || pnStanding.now != was || !pnTime.shown.Peek() {
		t.Fatal("the end of the refresh made the panel anew")
	}
	w.lands(t)
	w.bring(Selection{}, 7, true)
	if w.shown() != 1 || !pnSide.sync.turns(pnSide.window.Now()) || !pnRefreshing.Peek() {
		t.Fatal("the button does not tell of the next refresh")
	}
	w.bring(Selection{}, 8, false)
	w.lands(t)
	w.Advance(gateLongest)
	if w.shown() != 1 || pnStanding.now != was || !pnTime.shown.Peek() {
		t.Fatal("the panel does not stay open")
	}
	pnTime.shown.Set(false)
	w.bring(Selection{}, 9, false)
	if w.shown() != 1 {
		t.Fatal("figures skipped the wait right after the panel closed", w.shown())
	}
	w.Advance(gateRest + time.Second)
	if v := w.gate.View.Peek(); w.shown() != 9 || v.Refreshing || !pnSide.sync.rests(pnSide.window.Now()) {
		t.Fatal("the figures do not show once the panel closed", w.shown(), v.Refreshing)
	}
}

// The reader of the logs fails while a refresh runs: nothing will ever end it.
func TestAFailureEndsTheRefresh(t *testing.T) {
	w := openWindow(t)
	asked := 0
	bring := func(sel Selection) {
		w.gate.Arrive(&Screen{Select: sel, Now: overviewNow, Days: overviewDays(), Refreshing: true, Refresh: func() { asked++ }})
		w.Frame()
	}
	claude := Selection{Subscription: "claude"}
	w.gate.Open(claude)
	bring(claude)
	w.gate.Open(Selection{})
	bring(Selection{})
	w.gate.Fail()
	w.Frame()
	w.lands(t)
	for _, sel := range []Selection{{}, claude, {Page: "report"}} { // on show, seen before and new
		w.gate.Open(sel)
		w.Frame()
		if v := w.gate.View.Peek(); v.at() != sel || v.Refreshing || v.Refresh != nil {
			t.Fatalf("%+v still refreshes", v.at())
		}
		if err := w.Click("刷新"); err != nil {
			t.Fatal(err)
		}
		if asked != 0 || !pnSide.sync.rests(pnSide.window.Now()) {
			t.Fatal("the button asks where nothing answers", asked)
		}
	}
	w.Close()
	w.gate.Fail() // and once more without a window
}

// A click that is not answered yet does not keep the button turning after a
// failure.
func TestAFailureEndsAClick(t *testing.T) {
	w := openWindow(t)
	w.gate.Arrive(&Screen{Now: overviewNow, Days: overviewDays(), Refresh: func() {}})
	w.Frame()
	if err := w.Click("刷新"); err != nil {
		t.Fatal(err)
	}
	before := pnSide.sync.lands
	w.gate.Fail()
	if !pnSide.sync.lands.Before(before) {
		t.Fatal("the button turns as long as if it waited for an answer")
	}
	w.lands(t)
}

func TestAFailureLeavesTheOpenPanelAlone(t *testing.T) {
	w := openBusyPanel(t)
	was := pnStanding.now
	w.gate.Fail()
	w.lands(t)
	if pnStanding.now != was || !pnTime.shown.Peek() {
		t.Fatal("the failure made the panel anew")
	}
	pnTime.shown.Set(false)
	w.Advance(gateRest + time.Second)
	if v := w.gate.View.Peek(); v.Refreshing || v.Refresh != nil || pnStanding.now == was {
		t.Fatal("the page still refreshes once the panel closed")
	}
}

func TestAFailureBeforeTheFirstFigures(t *testing.T) {
	gate := NewGate(func(Selection) {})
	gate.Fail()
	if gate.View.Peek() != nil {
		t.Fatal("there is a page without figures")
	}
}

func TestAFailureStaysOffAcrossPagesAndWindows(t *testing.T) {
	w := openBusyPanel(t)
	w.gate.Fail()
	w.lands(t)
	w.gate.Open(Selection{Page: "report"})
	w.Frame()
	if v := w.gate.View.Peek(); v.Refreshing || v.Refresh != nil {
		t.Fatal("a new page brought Refresh back after a failure")
	}

	w = openBusyPanel(t)
	w.Close()
	w.gate.Forget()
	w.gate.Fail()
	w.mount(t)
	w.Frame()
	if v := w.gate.View.Peek(); v.Refreshing || v.Refresh != nil {
		t.Fatal("a reopened window brought Refresh back after a failure")
	}
}
