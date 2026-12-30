package pages

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const (
	// Band is the line at the top of the window. The window has no title bar:
	// its buttons stand on this line, at the left on a Mac and at the right on
	// Windows, beside the time and the switches of the page.
	Band        = 48
	pnPageSide  = 28
	pnPageMax   = 1040 // what a page spreads over, centered in a wider window
	pnConfigMax = 862  // the same for the settings, whose rows have less to show
	pnPageTop   = 12
	pnTallStart = 920 // a window taller than this leaves more room above a page
	pnTallStep  = 20  // of its height for each point of that room
	pnTopExtra  = 12  // the most of it
	pnPageFoot  = 24
	pnLogoLift  = 8  // draws the logo toward the buttons above it
	pnButtonGap = 16 // from the page to the buttons of the window
	pnHeadFade  = 20 // over which a page fades out below its head
)

// pnButtons is the room that the buttons of the window take on the line. It is
// zero in full screen.
func pnButtons() ui.Reader[ui.TitleBar] { return ui.Current().TitleBar() }

// pnHandle has a free place move the window, and the pointer tell so by an open
// hand. What stands on it shows the hand too, unless it is pnNoHandle. In full
// screen, where the system does not move the window, the arrow stays.
func pnHandle(place ui.Element) ui.Element {
	buttons := pnButtons()
	return place.DragWindow().Style(s.Cursor(func() s.CursorShape {
		if buttons.Get() == (ui.TitleBar{}) {
			return s.CursorDefault
		}
		return s.CursorGrab
	}))
}

// pnNoHandle keeps the arrow over the controls on such a place, and in the gaps
// between them, where the hand would only flicker.
var pnNoHandle = s.Cursor(s.CursorDefault)

// pnUnderHead lets a page fade out as it goes up under its head.
var pnUnderHead = ui.GradientFill(ui.LinearGradient{From: pnBase, To: pnBase.Alpha(0), Angle: 180})

// pnPage keeps its head on the line and lets the rest scroll below, since what
// scrolls must not pass under the buttons.
func pnPage(name string, head, body func()) { pnPageLimit(name, pnPageMax, head, body) }

// pnPageLimit is a page no wider than limit. The head and the body end in line.
// Their margins are part of the page: they scroll it, and move the window.
func pnPageLimit(name string, limit float32, head, body func()) {
	window := ui.Current()
	buttons, size, place := pnButtons(), window.Size(), pnScroll.of(name)
	gutter := func() float32 { return pnGutter(size.Get().Width, limit) }
	ui.Column().Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Height(s.Fill)).Children(func() {
		pnHandle(ui.Row()).Style(s.Width(s.Fill), s.Shrink(0), s.Align(s.Center), s.Dynamic(func() s.Attr {
			side, taken := gutter(), buttons.Get()
			return s.Of(s.Height(max(Band, taken.Height)), s.Padding(0, max(side, taken.Right+pnButtonGap), 0, side))
		})).Children(head)
		ui.ZStack().Style(s.Grow(1), s.Basis(0), s.MinHeight(0), s.Width(s.Fill)).Children(func() {
			view := ui.ScrollView().TrackScroll(place).Style(s.Width(s.Fill), s.Height(s.Fill))
			pnScroll.shown = scrollView{view, place}
			view.Children(func() {
				ui.Column().Style(s.Width(s.Fill), s.Dynamic(func() s.Attr {
					side := gutter()
					return s.Padding(pnTopPad(size.Get().Height, window.Zoom()), side, pnPageFoot, side)
				}), pnMoves.enter()).Children(body)
			})
			ui.Box().Style(s.Position(s.Absolute), s.Top(0), s.Left(0), s.Right(0), s.Height(pnHeadFade), pnUnderHead, s.Dynamic(func() s.Attr { return s.Opacity(min(max(place.Y(), 0)/pnHeadFade, 1)) })).
				IgnoreInput(true) // or what is dragged there would not scroll the page
		})
	})
}

// pnGutter is the margin at each side of a page in a window that wide.
func pnGutter(window, limit float32) float32 {
	return max(pnPageSide, (window-pnSideWidth-limit)/2)
}

// pnTopPad is the room above a page of that height at a zoom. A window counts as
// tall only if it is both in points of the page and in its own: a small one
// that is zoomed out is not, nor is a large one whose page has little room.
func pnTopPad(height, zoom float32) float32 {
	if zoom <= 0 {
		zoom = 1
	}
	tall := min(height, height*zoom)
	return pnPageTop + min(max((tall-pnTallStart)/pnTallStep, 0), pnTopExtra)
}

// pnButtonRoom keeps the top of the sidebar free where the buttons stand there.
// They keep their size while the page zooms, and so does the room.
func pnButtonRoom() {
	buttons, window := pnButtons(), ui.Current()
	ui.Box().Style(s.Shrink(0), s.Dynamic(func() s.Attr {
		taken, zoom := buttons.Get(), window.Zoom()
		if taken.Left <= 0 {
			return s.Height(0)
		}
		if zoom <= 0 {
			zoom = 1
		}
		return s.Height(max(taken.Bottom, (Band-pnLogoLift)/zoom))
	}))
}
