package pages

import (
	"bytes"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// stillLogo keeps the logo from rippling by itself, for tests of what else
// moves, and lets go of what an earlier window left in the sidebar.
func stillLogo(t *testing.T) {
	t.Helper()
	was := pnIdleMark
	pnIdleMark, *pnSide = false, sideMotion{}
	t.Cleanup(func() { pnIdleMark, *pnSide = was, sideMotion{} })
}

// settle lets everything come to rest, and fails if something never does.
func settle(t *testing.T, tt *ui.Tester) {
	t.Helper()
	tt.Advance(2 * time.Second) // the ring of today is the last to go
	if tt.Animating() || tt.FrameRequested() {
		t.Fatal("the window keeps moving")
	}
}

func TestNothingMovesWithoutNewFigures(t *testing.T) {
	w := openWindow(t)
	if !w.Animating() && !w.FrameRequested() {
		t.Error("the page did not come in")
	}
	settle(t, w.Tester)
	w.arrive(Selection{}, 1)
	w.Frame()
	if w.Animating() || w.FrameRequested() {
		t.Error("the same figures move again")
	}
	before := w.Image()
	w.arrive(Selection{}, 1)
	if !bytes.Equal(before.Pix, w.Image().Pix) {
		t.Error("the same figures look different for a moment")
	}
}

func TestNewFiguresMoveAndArrive(t *testing.T) {
	w := openWindow(t)
	settle(t, w.Tester)
	before := w.Image()
	w.arrive(Selection{Period: "7d"}, 2)
	w.gate.want = Selection{Period: "7d"}
	w.arrive(Selection{Period: "7d"}, 2)
	if !w.Animating() && !w.FrameRequested() {
		t.Error("another range does not move")
	}
	settle(t, w.Tester)
	if bytes.Equal(before.Pix, w.Image().Pix) {
		t.Error("another range looks the same")
	}
}

func TestDigitsRollOnlyToNewFigures(t *testing.T) {
	c := ui.NewSignal("111.5M")
	tt := ui.NewTester(func() {
		pnMoves.turn("a page")
		ui.Dynamic(func() { pnMoves.text("token", c.Get()) })
	}, 200, 40)
	defer tt.Close()
	settle(t, tt)
	c.Set("765.3M")
	tt.Frame()
	tt.Frame()
	if !tt.HasExactText("765.3M") || !tt.Animating() {
		t.Error("the new figure does not roll in", tt.Texts())
	}
	settle(t, tt)
	c.Set("765.3M")
	tt.Frame()
	if tt.Animating() {
		t.Error("the same figure rolls again")
	}
}

func TestLessMotionShowsThePageAtOnce(t *testing.T) {
	w := openWindow(t)
	settle(t, w.Tester)
	want := w.Image()
	w = &gatedWindow{gate: w.gate}
	w.mount(t)
	w.SetReduceMotion(true)
	w.arrive(Selection{}, 1)
	w.Advance(pnTurnTime + 50*time.Millisecond) // the page still fades in
	if !bytes.Equal(want.Pix, w.Image().Pix) {
		t.Error("the chart still moves")
	}
}

func TestARowFadesWhenThePointerLeaves(t *testing.T) {
	w := openWindow(t)
	settle(t, w.Tester)
	dark := w.Image()
	w.MoveTo(w.middle(t, "报告"))
	w.Frame()
	if w.Animating() || bytes.Equal(dark.Pix, w.Image().Pix) {
		t.Error("the row is not lit at once")
	}
	w.MoveTo(ui.Point{X: 700, Y: 740})
	if !w.Animating() {
		t.Error("the row does not fade")
	}
	settle(t, w.Tester)
	if !bytes.Equal(dark.Pix, w.Image().Pix) {
		t.Error("the row stays lit")
	}
}

func TestTheRowUnderThePointerStaysLit(t *testing.T) {
	w := openWindow(t)
	w.MoveTo(w.middle(t, "报告"))
	settle(t, w.Tester)
	lit := w.Image()
	w.gate.Ask()
	w.arrive(Selection{}, 1)
	if !bytes.Equal(lit.Pix, w.Image().Pix) {
		t.Error("new figures make the row under the pointer blink")
	}
}
