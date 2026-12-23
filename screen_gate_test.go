package main

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

type gatedWindow struct {
	*ui.Tester
	gate *screenGate
	went []selection
}

// openWindow shows the overview behind a gate, as the window does.
func openWindow(t *testing.T) *gatedWindow {
	t.Helper()
	pnFocus = focusKeeper{at: -1}
	w := &gatedWindow{}
	w.gate = newScreenGate(func(v selection) { w.went = append(w.went, v) })
	w.mount(t)
	w.arrive(selection{}, 1)
	return w
}

// mount shows the gate in a window of its own, as the app does each time the
// user opens the window again.
func (w *gatedWindow) mount(t *testing.T) {
	t.Helper()
	w.Tester = ui.NewTesterWith(func() {
		w.gate.mount(func() {
			ui.Dynamic(func() {
				if v := w.gate.view.Get(); v != nil {
					panel(v, w.gate.open, func(string) { w.gate.ask() })
				}
			})
		})
	}, 1130, 760, ui.TesterOptions{Now: overviewNow})
	t.Cleanup(w.Close)
}

// arrive brings figures from the background, told apart by their requests.
func (w *gatedWindow) arrive(sel selection, requests int64) {
	w.gate.arrive(&screen{Select: sel, Found: found("chatgpt", "claude"), Now: overviewNow, From: midnight(overviewNow), Until: overviewNow, Days: overviewDays(), Total: stats{Requests: requests}})
	w.Frame()
}

func (w *gatedWindow) shown() int64 { return w.gate.view.Peek().Total.Requests }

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
	w.arrive(selection{}, 2)
	w.Release(at)
	if len(w.went) != 1 || w.went[0].Page != "report" {
		t.Fatal("the click was lost", w.went)
	}
}

func TestFiguresWaitForThePointer(t *testing.T) {
	w := openWindow(t)
	at := w.middle(t, "报告")
	w.MoveTo(at)
	w.arrive(selection{}, 2)
	if w.shown() != 1 {
		t.Fatal("figures replaced the window under the pointer")
	}
	w.Advance(gateRest + time.Second)
	if w.shown() != 2 {
		t.Fatal("figures did not show once the pointer rested")
	}
	w.MoveTo(at)
	w.arrive(selection{}, 3)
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
	claude := selection{Subscription: "claude"}
	w.gate.open(claude)
	w.Frame()
	if v := w.gate.view.Peek(); v.at() != claude || v.Select == claude {
		t.Fatal("the sidebar does not mark where it is going", v.at())
	}
	w.arrive(selection{}, 2)
	if w.gate.view.Peek().at() != claude {
		t.Fatal("figures of the page that was left came back")
	}
	w.arrive(claude, 10)
	w.gate.open(selection{})
	if w.shown() != 2 {
		t.Fatal("a page that was open before did not show at once")
	}
	w.MoveTo(w.middle(t, "报告"))
	w.arrive(selection{}, 3)
	if w.shown() != 3 {
		t.Fatal("the first new figures of a page waited")
	}
	w.arrive(selection{}, 4)
	if w.shown() != 3 {
		t.Fatal("later figures did not wait")
	}
}

func TestActionShowsItsResultAtOnce(t *testing.T) {
	w := openWindow(t)
	w.MoveTo(w.middle(t, "报告"))
	w.gate.ask()
	w.arrive(selection{}, 2)
	if w.shown() != 2 {
		t.Fatal("the result of an action waited")
	}
	w.Advance(gateAnswer + 100*time.Millisecond)
	w.arrive(selection{}, 3)
	if w.shown() != 2 {
		t.Fatal("figures that nobody asked for did not wait")
	}
}

func TestNewWindowForgetsWhatTheClosedOneWaitedFor(t *testing.T) {
	w := openWindow(t)
	w.gate.ask()
	w.MoveTo(w.middle(t, "报告"))
	w.Close()
	w.mount(t)
	w.Frame()
	w.MoveTo(w.middle(t, "报告"))
	w.arrive(selection{}, 2)
	if w.shown() != 2 {
		t.Fatal("the window opened again with old figures")
	}
	w.arrive(selection{}, 3)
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
	w.arrive(selection{}, 2)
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
	for range 4 {
		w.Key(0, ui.KeyTab)
	}
	w.Frame()
	if got := w.focused(); got != "报告" {
		t.Fatalf("Tab led to %q", got)
	}
	w.arrive(selection{}, 2)
	w.Advance(gateLongest)
	if w.shown() != 2 || w.focused() != "报告" {
		t.Fatalf("new figures moved the focus to %q", w.focused())
	}
	w.Key(0, ui.KeyEnter)
	w.arrive(selection{Page: "report"}, 3)
	if len(w.went) != 1 || w.shown() != 3 || w.focused() != "报告" {
		t.Fatalf("went %v, focus on %q", w.went, w.focused())
	}
	w.Key(0, ui.KeyTab)
	w.Frame()
	if got := w.focused(); got != "ChatGPT" {
		t.Fatalf("the next stop is %q", got)
	}
}
