package main

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const (
	// pnBand is the line at the top of the window. The window has no title bar:
	// its buttons stand on this line, at the left on a Mac and at the right on
	// Windows, beside the time and the switches of the page.
	pnBand      = 48
	pnPageSide  = 28
	pnPageTop   = 12
	pnPageFoot  = 24
	pnLogoLift  = 8  // draws the logo toward the buttons above it
	pnButtonGap = 16 // from the page to the buttons of the window
)

// pnButtons is the room that the buttons of the window take on the line. It is
// zero in full screen.
func pnButtons() ui.Reader[ui.TitleBar] { return ui.Current().TitleBar() }

// pnPage keeps its head on the line and lets the rest scroll below, since what
// scrolls must not pass under the buttons.
func pnPage(name string, head, body func()) {
	buttons := pnButtons()
	ui.Column().Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Height(s.Fill)).Children(func() {
		ui.Row().DragWindow().Style(s.Width(s.Fill), s.Height(pnBand), s.Shrink(0), s.Align(s.Center), s.Dynamic(func() s.Attr {
			return s.Padding(0, max(pnPageSide, buttons.Get().Right+pnButtonGap), 0, pnPageSide)
		})).Children(head)
		ui.ScrollView().TrackScroll(pnScroll.of(name)).Style(s.Grow(1), s.Basis(0), s.MinHeight(0), s.Width(s.Fill)).Children(func() {
			ui.Column().Style(s.Width(s.Fill), s.Padding(pnPageTop, pnPageSide, pnPageFoot, pnPageSide), pnMoves.enter()).Children(body)
		})
	})
}

// pnButtonRoom keeps the top of the sidebar free where the buttons stand there.
func pnButtonRoom() {
	buttons := pnButtons()
	ui.Box().Style(s.Shrink(0), s.Dynamic(func() s.Attr {
		if buttons.Get().Left > 0 {
			return s.Height(pnBand - pnLogoLift)
		}
		return s.Height(0)
	}))
}
