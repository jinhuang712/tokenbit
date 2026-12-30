package pages

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// The window at its first opening and at its smallest.
const (
	WindowWidth  = 1130
	WindowHeight = 760
	leastWidth   = 980
	MinHeight    = 665
	buttonsWide  = 138 // of the three buttons of a window on Windows
	troubleSide  = 32
	troublePad   = 10
	LightsLeft   = 22 // in line with the icons of the sidebar
	LightsTop    = 16
	troubleText  = 14
	waitText     = 16
)

// Narrowest is the least width of the window, whose line at the top also
// holds the buttons of the window on Windows.
func Narrowest(system string) int {
	if system == "windows" {
		return leastWidth + buttonsWide + pnButtonGap - pnPageSide
	}
	return leastWidth
}

// Window holds the reactive state and callbacks that fill the main window.
type Window struct {
	View    *ui.Signal[*Screen]
	Failure *ui.Signal[string]
	Choose  func(Selection)
	Silence func(string)
	Order   *AccountOrder
	Over    []func()
}

type windowFrame struct {
	view  *Screen
	order *accountOrderState
}

// Content fills the window: the page, or the wait for its first figures, and
// under it what went wrong. What over draws lies on the page, clear of that, and
// stays as new figures make the page anew.
func Content(view *ui.Signal[*Screen], failure *ui.Signal[string], choose func(Selection), silence func(string), over ...func()) {
	ContentWindow(Window{View: view, Failure: failure, Choose: choose, Silence: silence, Over: over})
}

// ContentWindow is Content with the accounts in the user's order. They can be
// dragged into another one on the overview.
func ContentWindow(w Window) {
	live := windowFrameReader(w.View, w.Order)
	var lastView *Screen
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(pnBase)).Children(func() {
		ui.Box().Style(s.Width(s.Fill), s.Grow(1), s.Basis(0), s.MinHeight(0)).Children(func() {
			b := newAccountBoard(w.Order)
			showHeld(b, live, func(now windowFrame) {
				drawWindowBody(w, b, now, lastView)
				lastView = now.view
			})
			for _, draw := range w.Over {
				draw()
			}
		})
		ui.Dynamic(func() { renderTrouble(w.Failure.Get()) })
	})
}

// windowFrameReader follows the overview's order while leaving other pages and
// an open time panel untouched.
func windowFrameReader(view *ui.Signal[*Screen], order *AccountOrder) func() windowFrame {
	var last *accountOrderState
	return func() windowFrame {
		v := view.Get()
		if v == nil || order == nil || !pnIsOverview(v.Select.Page) {
			last = nil
			return windowFrame{view: v}
		}
		if !pnTime.shown.Get() || last == nil {
			last = order.snapshot()
		}
		return windowFrame{v, last}
	}
}

func drawWindowBody(w Window, b *accountBoard, now windowFrame, prev *Screen) {
	b.show(now.order)
	if now.view == nil {
		renderWait(w.Failure.Get())
		return
	}
	v := now.view
	if v == prev && pnSide.window == ui.Current() {
		same := *v
		same.Refreshing, same.Refresh = pnSide.refreshing, pnSide.ask
		v = &same
	}
	panelOf(v, w.Choose, w.Silence, b)
}

// renderWait fills the window until there are figures. It moves the window too.
func renderWait(trouble string) {
	pnHandle(ui.Column()).Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(Band), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
		if trouble == "" {
			ui.Row().Style(s.Align(s.Center), s.Gap(troublePad)).Children(func() {
				pnMarkWaking()
				pnText(Say("正在读取本机用量…", "Reading local usage…"), waitText, pnSub)
			})
		}
	})
}

// renderTrouble stands at the foot, clear of the buttons of the window.
func renderTrouble(trouble string) {
	if trouble == "" {
		return
	}
	ui.Row().Style(s.Width(s.Fill), s.Shrink(0), s.Padding(troublePad, troubleSide)).Children(func() {
		pnText(trouble, troubleText, pnWarn)
	})
}
