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

// Content fills the window: the page, or the wait for its first figures, and
// under it what went wrong.
func Content(view *ui.Signal[*Screen], failure *ui.Signal[string], choose func(Selection), silence func(string)) {
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(pnBase)).Children(func() {
		ui.Box().Style(s.Width(s.Fill), s.Grow(1), s.Basis(0), s.MinHeight(0)).Children(func() {
			ui.Dynamic(func() {
				if v := view.Get(); v != nil {
					panel(v, choose, silence)
				} else {
					renderWait(failure.Get())
				}
			})
		})
		ui.Dynamic(func() { renderTrouble(failure.Get()) })
	})
}

// renderWait fills the window until there are figures. It moves the window too.
func renderWait(trouble string) {
	ui.Column().DragWindow().Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(Band), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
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
