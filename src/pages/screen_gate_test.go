package pages

import (
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/tokenbit/src/index"
)

type gatedWindow struct {
	*ui.Tester
	gate *Gate
	went []Selection
}

// openWindow shows the overview behind a gate, as the window does.
func openWindow(t *testing.T) *gatedWindow {
	t.Helper()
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
	w.gate.Arrive(&Screen{Select: sel, Found: found("chatgpt", "claude"), Now: overviewNow, From: index.Midnight(overviewNow), Until: overviewNow, Days: overviewDays(), Total: stats{Requests: requests}})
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
	w.Advance(3 * time.Second) // the page has come in
	year, _ := w.Find("近一年活跃度，67 天有用量")
	h := heat{days: pnWholeWeeks(overviewDays())}
	i, sc := len(h.days)-4, h.scale(year.W)
	for name, at := range map[string]ui.Point{
		"a chart":      {X: 1000, Y: 275},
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
		w.gate.Arrive(&more)
		w.Advance(gateRest)
		for frame := range 120 {
			if text := strings.Join(w.Texts(), " "); !strings.Contains(text, "12/19") || !strings.Contains(text, "7.0M") {
				t.Fatalf("%s lost the day %d frames after the new figures: %s", name, frame, text)
			}
			w.Frame()
		}
		w.MoveTo(ui.Point{X: 500, Y: 90})
		w.arrive(Selection{}, 1)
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
	for range 4 {
		w.Key(0, ui.KeyTab)
	}
	w.Frame()
	if got := w.focused(); got != "报告" {
		t.Fatalf("Tab led to %q", got)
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
