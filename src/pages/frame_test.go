package pages

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/tokenbit/src/index"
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
	if got := w.middle(t, "Tokenbit").Y; got != free || got != Band/2 {
		t.Error("the logo did not go back to the line at the top", got)
	}
}

func TestTroubleStandsClearOfTheButtons(t *testing.T) {
	const trouble = "无法更新本地索引"
	w := openWindow(t)
	for name, view := range map[string]*Screen{"with figures": w.gate.View.Peek(), "without": nil} {
		tt := ui.NewTesterWith(func() {
			Content(ui.NewSignal(view), ui.NewSignal(trouble), func(Selection) {}, func(string) {})
		}, leastWidth, MinHeight, ui.TesterOptions{Now: overviewNow})
		tt.SetTitleBar(macButtons.room())
		box, ok := tt.Find(trouble)
		if !ok || box.Y < MinHeight-2*troubleSide || box.Y+box.H > MinHeight {
			t.Error(name, "it is not at the foot of the window", box)
		}
		tt.Close()
	}
}

// What goes up under the head fades there, and nowhere else.
func TestThePageFadesUnderItsHead(t *testing.T) {
	p := openOverview(t, &Screen{Now: overviewNow, From: index.Midnight(overviewNow), Until: overviewNow, Days: overviewDays()})
	p.Advance(3 * time.Second)
	drawn := func(y int) (ink int) {
		img := p.Image()
		ground := img.RGBAAt(600, 1)
		for x := 250; x < 940; x++ {
			if c := img.RGBAAt(x, y); max(c.G, ground.G)-min(c.G, ground.G) > 6 {
				ink++
			}
		}
		return ink
	}
	chart, _ := p.Find("近一年活跃度，67 天有用量")
	row := int(chart.Y) + 1
	if drawn(row) == 0 {
		t.Fatal("there is no block at", row)
	}
	p.Resize(980, 240) // shorter than what is below the chart
	p.Scroll(ui.Point{X: 600, Y: 150}, 0, chart.Y-Band+1)
	p.MoveTo(ui.Point{X: 100, Y: 150}) // a day under the pointer would show its tip
	p.Advance(3 * time.Second)
	if at, _ := p.Find("近一年活跃度，67 天有用量"); at.Y != Band-1 {
		t.Fatal("the chart is at", at.Y)
	}
	if n := drawn(Band); n != 0 {
		t.Error("the page ends at a hard edge", n)
	}
	if n := drawn(Band + pnHeadFade + 14); n == 0 {
		t.Error("the page is gone below the fade")
	}
}
