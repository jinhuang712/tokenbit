package pages

import (
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/tokenbit/src/index"
)

// The window has no title bar, so its free places have to move it, and what
// can be clicked must not. An open hand tells one from the other.
func TestTheFreePlacesMoveTheWindow(t *testing.T) {
	w := openWindow(t)
	w.SetTitleBar(macButtons.room())
	for i, at := range []ui.Point{{X: 150, Y: 24}, {X: 100, Y: 600}, {X: 700, Y: 24}} {
		w.Press(at, 0)
		w.Release(at)
		if got := w.WindowDrags(); got != i+1 || w.Cursor() != s.CursorGrab {
			t.Errorf("a press at %v moved the window %d times, not %d, under %v", at, got, i+1, w.Cursor())
		}
	}
	for _, at := range []ui.Point{{X: 100, Y: 600}, {X: 700, Y: 24}, w.middle(t, "刷新")} {
		w.PressButton(at, 0, 2)
		w.ReleaseButton(at, 0)
	}
	if got := w.TitleBarDoubleClicks(); got != 2 {
		t.Errorf("the system got %d double clicks, not those on the free places", got)
	}
	before := w.WindowDrags()
	for _, name := range []string{"报告", "近 7 天"} {
		at := w.middle(t, name)
		w.Press(at, 0)
		w.Release(at)
		if got := w.Cursor(); got != s.CursorDefault {
			t.Errorf("%s shows %v, not the arrow", name, got)
		}
	}
	if got := w.WindowDrags(); got != before || len(w.went) != 2 {
		t.Errorf("the buttons moved the window %d times and led to %v", got-before, w.went)
	}
}

// The arrow stays over the controls on those places, and in the gaps between
// them.
func TestTheWindowHandLeavesTheControlsAlone(t *testing.T) {
	for system, buttons := range systemButtons {
		w := openWindow(t)
		w.gate.Open(Selection{Subscription: bothPlans})
		w.arrive(Selection{Subscription: bothPlans}, 2)
		w.SetTitleBar(buttons)
		settle(t, w.Tester)
		between := func(one, next string) ui.Point {
			a, _ := w.Find(one)
			b, _ := w.Find(next)
			return ui.Point{X: (a.X + a.W + b.X) / 2, Y: (a.Y + a.H + b.Y) / 2}
		}
		places := map[string]ui.Point{
			"the page": {X: pnSideWidth + 6, Y: 740}, "between the rows": between("ChatGPT", "Claude"), "in the switch": between("今天", "近 7 天"),
		}
		for _, name := range []string{"Tokenbit", "刷新", "报告", "清除", "Claude", "配置", "常用时间", "近 7 天"} {
			places[name] = w.middle(t, name)
		}
		for name, at := range places {
			w.MoveTo(ui.Point{X: 100, Y: 600})
			hand := w.Cursor()
			if w.MoveTo(at); hand != s.CursorGrab || w.Cursor() != s.CursorDefault {
				t.Errorf("%s: %s shows %v, and %v beside it", system, name, w.Cursor(), hand)
			}
		}
	}
}

// The system moves no window in full screen, so the hand goes there and comes
// back, under a pointer that rests.
func TestTheWindowHandRestsInFullScreen(t *testing.T) {
	page := openWindow(t).Tester
	wait := ui.NewTesterWith(func() {
		Content(ui.NewSignal[*Screen](nil), ui.NewSignal(""), func(Selection) {}, func(string) {})
	}, leastWidth, MinHeight, ui.TesterOptions{Now: overviewNow})
	defer wait.Close()
	for _, c := range []struct {
		tt *ui.Tester
		at ui.Point
	}{{page, ui.Point{X: 700, Y: 24}}, {page, ui.Point{X: 100, Y: 600}}, {wait, ui.Point{X: leastWidth / 2, Y: MinHeight / 2}}} {
		drags := c.tt.WindowDrags()
		c.tt.Press(c.at, 0)
		if c.tt.Release(c.at); c.tt.WindowDrags() != drags+1 {
			t.Errorf("a press at %v does not move the window", c.at)
		}
		for system, buttons := range systemButtons {
			for i, want := range []s.CursorShape{s.CursorGrab, s.CursorDefault, s.CursorGrab} {
				c.tt.SetTitleBar([]ui.TitleBar{buttons, {}, buttons}[i])
				if got := c.tt.Cursor(); got != want {
					t.Errorf("%s: %v shows %v at step %d, not %v", system, c.at, got, i, want)
				}
			}
		}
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
	p.Resize(980, 200) // shorter than the chart, which ends the page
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
