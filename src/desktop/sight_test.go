package desktop

import (
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/tokenbit/src/index"
	"github.com/jinhuang712/tokenbit/src/pages"
)

// sightWait stands for unseenRest, which passes when the test says so.
type sightWait struct{ due []func() }

func (w *sightWait) later(fn func()) func() {
	w.due = append(w.due, fn)
	return func() {} // the time was up already, which is the harder case
}

func (w *sightWait) pass() {
	due := w.due
	w.due = nil
	for _, fn := range due {
		fn()
	}
}

func watchSight() (*sight, *sightWait, *[]bool) {
	var told []bool
	wait := &sightWait{}
	s := newSight(func(away bool) { told = append(told, away) })
	s.later = wait.later
	return s, wait, &told
}

func TestACoveredWindowRestsAfterAWhile(t *testing.T) {
	s, wait, told := watchSight()
	s.set(false)
	s.brought()
	s.brought()
	if len(wait.due) != 1 || !slices.Equal(*told, []bool{false}) {
		t.Fatal("a window that was just covered goes on, with one wait", len(wait.due), *told)
	}
	wait.pass()
	if !slices.Equal(*told, []bool{false, true}) {
		t.Fatal("nobody looks at a window that stays covered", *told)
	}
	s.brought()
	wait.pass()
	s.drew()
	s.drew()
	if !slices.Equal(*told, []bool{false, true, false}) {
		t.Fatal("the figures come back at once, and once", *told)
	}
}

func TestALookBackKeepsTheWindowGoing(t *testing.T) {
	s, wait, told := watchSight()
	s.set(false)
	s.brought()
	s.drew()
	wait.pass()
	if !slices.Equal(*told, []bool{false}) {
		t.Fatal("the wait goes on after the window shows again", *told)
	}
	s.brought()
	wait.pass()
	if !slices.Equal(*told, []bool{false, true}) {
		t.Fatal("the next time it is covered counts anew", *told)
	}
}

func TestTheFirstWordAlwaysReachesTheLoop(t *testing.T) {
	for _, away := range []bool{false, true} { // with the window, and at login without it
		s, _, told := watchSight()
		s.set(away)
		if !slices.Equal(*told, []bool{away}) {
			t.Fatal("the loop does not know how the app starts", away, *told)
		}
	}
}

func TestMinimizingACoveredWindowRestsAtOnce(t *testing.T) {
	s, wait, told := watchSight()
	s.set(false)
	s.brought()
	s.set(true)
	wait.pass()
	if !slices.Equal(*told, []bool{false, true}) {
		t.Fatal("a minimized window waits for nothing", *told)
	}
}

// Each screen that the window shows is drawn, also one with the same figures.
// Else the app would rest under the eyes of the user.
func TestTheMainWindowDrawsWhatItIsBrought(t *testing.T) {
	d, now := startDesk(t, t.TempDir()), time.Now()
	onMain(func() {
		wait := &sightWait{}
		var told []bool
		d.sight.later, d.sight.tell = wait.later, func(away bool) { told = append(told, away) }
		tt := ui.NewTester(d.view, pages.WindowWidth, pages.WindowHeight)
		for range 3 {
			d.gate.View.Set(pages.NewScreen(pages.Selection{}, index.Report{}, now))
			tt.Frame()
			if d.sight.cancel != nil {
				t.Fatal("the window waits although it was drawn")
			}
		}
		if wait.pass(); len(told) != 0 {
			t.Error("the window was in sight all the time", told)
		}
		d.gate.View.Set(pages.NewScreen(pages.Selection{}, index.Report{}, now))
		if d.sight.cancel == nil {
			t.Error("new figures do not wait for their frame")
		}
		wait.pass()
		tt.Frame()
		if !slices.Equal(told, []bool{true, false}) {
			t.Error("figures that nobody saw, and then somebody", told)
		}
	})
}
