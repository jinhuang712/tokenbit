package pages

import (
	"fmt"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestADestinationOpensItsSubscriptionAlone(t *testing.T) {
	for _, c := range []struct {
		to   Destination
		want Selection
	}{
		{Destination{Subscription: "chatgpt", Account: "a", Pool: "codex", Minutes: 300}, Selection{Subscription: "chatgpt", Account: "a", timeRange: lastDays(7)}},
		{Destination{Subscription: "chatgpt"}, Selection{Subscription: "chatgpt"}},
		{Destination{}, Selection{}},
		{Destination{Account: "a", Minutes: 300}, Selection{}},
		{Destination{Subscription: "chatgpt,claude"}, Selection{}}, // which is no name
	} {
		if got := c.to.Selection(); got != c.want {
			t.Errorf("%+v opens %+v, not %+v", c.to, got, c.want)
		}
	}
}

func TestADestinationKnowsItsAccountAndItsWindow(t *testing.T) {
	window := left("codex", "chatgpt", "a", 300, 40)
	window.Pool = "codex"
	other := func(change func(*Allowance)) Allowance { a := window; change(&a); return a }
	to := windowDestination(window)
	if !to.HasWindow(window) || !to.HasWindow(stale(window, 1)) || !to.HasAccount("chatgpt", "a") {
		t.Error("the window is not found, or only as it was read")
	}
	for name, a := range map[string]Allowance{
		"subscription": other(func(a *Allowance) { a.Subscription = "claude" }), "account": other(func(a *Allowance) { a.Account = "b" }),
		"pool": other(func(a *Allowance) { a.Pool = "spark" }), "length": other(func(a *Allowance) { a.Minutes = 10080 }),
	} {
		if to.HasWindow(a) {
			t.Error("a window of another", name, "passes for it")
		}
	}
	account := Destination{Subscription: "chatgpt", Account: "a"}
	if account.HasWindow(window) || !account.HasAccount("chatgpt", "a") || (Destination{}).HasAccount("", "") || (Destination{}).HasWindow(Allowance{}) {
		t.Error("an account has no window of its own, and nothing is found without a name")
	}
}

// openLed is the main window on a page that is filtered already.
func openLed(t *testing.T, sel Selection) *gatedWindow {
	t.Helper()
	w := openWindow(t)
	t.Cleanup(w.gate.Unlead)
	w.gate.Open(sel)
	w.arrive(sel, 2)
	w.went = nil
	return w
}

// Whatever page and filter were open, the user comes to the subscription, and
// the window is told apart only there and until they go on.
func TestTheWindowIsLedPastItsOldFilter(t *testing.T) {
	was := Selection{Page: "models", Subscription: "claude", timeRange: lastDays(7)}
	w := openLed(t, was)
	to := Destination{Subscription: "chatgpt", Account: "a", Pool: "codex", Minutes: 300}
	turn := Led(was).Turn
	pnTime.shown.Set(true) // the panel over the old page
	w.gate.Lead(to)
	w.Frame()
	if len(w.went) != 1 || w.went[0] != to.Selection() || pnTime.shown.Peek() {
		t.Fatal("led to", w.went)
	}
	if v := w.gate.View.Peek(); v.at() != to.Selection() || Led(v.Select).Destination != (Destination{}) {
		t.Fatal("the old page passes for the new one", v.Select, Led(v.Select))
	}
	w.arrive(to.Selection(), 3)
	if at := Led(w.gate.View.Peek().Select); w.shown() != 3 || at.Destination != to || at.Turn != turn+1 {
		t.Fatalf("arrived at %+v", at)
	}
	w.gate.Lead(to)
	if at := Led(to.Selection()); at.Destination != to || at.Turn != turn+2 {
		t.Errorf("the second way to the same place is %+v", at)
	}
	w.gate.Unlead()
	w.gate.Open(to.Selection())
	if at := Led(to.Selection()); at.Destination != (Destination{}) {
		t.Errorf("%+v stays after the user went on", at)
	}
	w.gate.Lead(Destination{})
	if last := w.went[len(w.went)-1]; last != (Selection{}) || Led(last).Destination != (Destination{}) {
		t.Errorf("an unknown destination leads to %+v, and marks %+v", last, Led(last))
	}
}

// The page may still be scrolled as the user left it, also the one that shows.
func TestTheWindowIsLedToTheTopOfThePage(t *testing.T) {
	forgetScroll(t)
	to := Destination{Subscription: "chatgpt", Account: "a", Minutes: 300}
	w := openLed(t, to.Selection())
	w.Resize(WindowWidth, 155)
	place := pnScroll.shown.place
	down := func() {
		w.Scroll(ui.Point{X: 600, Y: 105}, 0, 300)
		settle(t, w.Tester)
		if place.Y() == 0 {
			t.Fatal("the page does not scroll")
		}
	}
	down()
	w.gate.Lead(to)
	settle(t, w.Tester)
	if place.Y() != 0 {
		t.Error("the page that shows stays at", place.Y())
	}
	down()
	w.gate.Open(Selection{Page: "report"})
	w.arrive(Selection{Page: "report"}, 3)
	w.gate.Lead(to)
	w.arrive(to.Selection(), 4)
	settle(t, w.Tester)
	if y := pnScroll.shown.place.Y(); y != 0 {
		t.Error("the page comes back at", y)
	}
}

// Even a window below the fold is revealed, once. A missing window
// highlights the account without changing any of the totals.
func TestNoticeRevealsOneWindowOnce(t *testing.T) {
	forgetScroll(t)
	var limits []Allowance
	for n := range 20 {
		for _, minutes := range []int64{300, 10080} {
			limits = append(limits, left("codex", "chatgpt", "main", minutes, float64(n+50)))
		}
	}
	for i := range limits {
		limits[i].Pool = fmt.Sprintf("pool-%02d", i/2)
		limits[i].Status = limits[i].Pool + " " + limits[i].Length
	}
	v := figuredScreen(limits)
	target := windowDestination(limits[len(limits)-1])
	v.Select = target.Selection()
	gate := NewGate(func(Selection) {})
	t.Cleanup(gate.Unlead)
	gate.Lead(target)
	w := openIn(t, v, func(v *Screen) { panel(v, func(Selection) {}, func(string) {}) }, ui.Rect{W: WindowWidth, H: 360})
	label := Say("定位到的额度", "Selected quota")
	check := func() ui.Rect {
		box, ok := w.Find(label)
		if !ok || box.Y < 0 || box.Y+box.H > 360 || pnScroll.shown.place.Y() <= 0 {
			t.Fatalf("target not in view: %v, scroll %v", box, pnScroll.shown.place.Y())
		}
		return box
	}
	first := check()
	actual, _ := w.Find(pnWindowLabel(limits[len(limits)-1], v.Now))
	if !first.Contains(actual.Center()) {
		t.Fatalf("marked %v instead of %v", first, actual)
	}
	w.Scroll(ui.Point{X: 600, Y: 200}, 0, -10000)
	settle(t, w.Tester)
	changed := *v
	w.view.Set(&changed)
	settle(t, w.Tester)
	if y := pnScroll.shown.place.Y(); y != 0 {
		t.Errorf("refresh scrolled to %g", y)
	}
	target.Minutes = 60
	gate.Lead(target)
	settle(t, w.Tester)
	if next, ok := w.Find(label); !ok || next.H <= first.H {
		t.Errorf("account %v not taller than one cell %v", next, first)
	}
	gate.Unlead()
	settle(t, w.Tester)
	if _, ok := w.Find(label); ok {
		t.Error("mark survived navigation")
	}
}
