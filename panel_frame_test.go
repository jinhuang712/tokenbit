package main

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

// The window has no title bar, so its free places have to move it, and what
// can be clicked must not.
func TestTheFreePlacesMoveTheWindow(t *testing.T) {
	w := openWindow(t)
	w.SetTitleBar(macButtons.room())
	for i, at := range []ui.Point{{X: 150, Y: 24}, {X: 100, Y: 600}, {X: 700, Y: 24}} {
		w.Press(at, 0)
		w.Release(at)
		if got := w.WindowDrags(); got != i+1 {
			t.Errorf("a press at %v moved the window %d times, not %d", at, got, i+1)
		}
	}
	before := w.WindowDrags()
	for _, name := range []string{"报告", "7 天"} {
		at := w.middle(t, name)
		w.Press(at, 0)
		w.Release(at)
	}
	if got := w.WindowDrags(); got != before || len(w.went) != 2 {
		t.Errorf("the buttons moved the window %d times and led to %v", got-before, w.went)
	}
}

func TestTheLogoLeavesRoomForTheButtonsOfAMac(t *testing.T) {
	w := openWindow(t)
	free := w.middle(t, "Tokenbit").Y
	w.SetTitleBar(macButtons.room())
	if box, _ := w.Find("Tokenbit"); box.Y < macButtons.room().Bottom {
		t.Error("the logo lies under the buttons", box)
	}
	w.SetTitleBar(ui.TitleBar{}) // full screen
	if got := w.middle(t, "Tokenbit").Y; got != free || got != pnBand/2 {
		t.Error("the logo did not go back to the line at the top", got)
	}
}

func TestTroubleStandsClearOfTheButtons(t *testing.T) {
	const trouble = "无法更新本机索引"
	w := openWindow(t)
	for name, view := range map[string]*screen{"with figures": w.gate.view.Peek(), "without": nil} {
		tt := ui.NewTesterWith(func() {
			renderDesktopContent(ui.NewSignal(view), ui.NewSignal(trouble), func(selection) {}, func(string) {})
		}, desktopMinWidth, desktopMinHeight, ui.TesterOptions{Now: overviewNow})
		tt.SetTitleBar(macButtons.room())
		box, ok := tt.Find(trouble)
		if !ok || box.Y < desktopMinHeight-2*desktopPadding || box.Y+box.H > desktopMinHeight {
			t.Error(name, "it is not at the foot of the window", box)
		}
		tt.Close()
	}
}
