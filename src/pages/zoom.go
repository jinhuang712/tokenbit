package pages

import (
	"fmt"
	"math"
	"slices"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// DefaultZoomPercent shows the pages at the size they are drawn for.
const DefaultZoomPercent = 100

// zoomSteps are the zooms of the window, in percent, as browsers have them.
var zoomSteps = []int{80, 90, DefaultZoomPercent, 110, 125, 150, 175, 200}

// NormalizeZoomPercent is the step nearest to a zoom, the smaller of two as
// near, and the default one for what is no zoom.
func NormalizeZoomPercent(pct int) int {
	if pct <= 0 {
		return DefaultZoomPercent
	}
	first, last := zoomSteps[0], zoomSteps[len(zoomSteps)-1]
	pct = min(max(pct, first), last)
	near := first
	for _, step := range zoomSteps {
		if abs(step-pct) < abs(near-pct) {
			near = step
		}
	}
	return near
}

// StepZoomPercent is the next larger step for dir above zero, the next smaller
// one below it, and the same at either end.
func StepZoomPercent(cur, dir int) int {
	at := slices.Index(zoomSteps, NormalizeZoomPercent(cur))
	switch {
	case dir > 0:
		at++
	case dir < 0:
		at--
	}
	return zoomSteps[min(max(at, 0), len(zoomSteps)-1)]
}

// ZoomFactor is a zoom in percent as the window takes it.
func ZoomFactor(pct int) float32 { return float32(pct) / 100 }

// MinWindowSize is the smallest window that shows the pages whole at a zoom.
// The buttons of a window on Windows do not zoom with them.
func MinWindowSize(system string, zoom float32) (width, height int) {
	if zoom <= 0 || math.IsNaN(float64(zoom)) {
		zoom = 1
	}
	height = zoomed(MinHeight, zoom)
	if system == "windows" {
		return zoomed(leastWidth+pnButtonGap-pnPageSide, zoom) + buttonsWide, height
	}
	return zoomed(leastWidth, zoom), height
}

// zoomed rounds up what is more than a rounding error above a whole point.
func zoomed(side int, zoom float32) int {
	const slack = 1e-3
	return int(math.Ceil(float64(side)*float64(zoom) - slack))
}

func abs(n int) int { return max(n, -n) }

// ---- the note of a zoom ----

const (
	pnZoomAside = 24 // from the corner of the page
	pnZoomPadX  = 12
	pnZoomPadY  = 8
	pnZoomText  = 13
)

// ZoomLimit says whether a zoom went as far as it can.
type ZoomLimit uint8

// The limits that a step of the zoom may meet.
const (
	ZoomFree  ZoomLimit = iota // it went where the user asked
	ZoomMost                   // no larger step has room
	ZoomLeast                  // there is no smaller step
)

// ZoomNotice is what the window says after the user zoomed it. The zero one
// says nothing.
type ZoomNotice struct {
	Percent int // as the window shows it, which may be less than asked for
	Limit   ZoomLimit
}

func (n ZoomNotice) text() string {
	percent := fmt.Sprintf("%d%%", n.Percent)
	switch n.Limit {
	case ZoomFree:
		return percent
	case ZoomMost:
		return percent + " · " + Say("最大", "Max")
	case ZoomLeast:
		return percent + " · " + Say("最小", "Min")
	}
	return percent
}

// pnFadesOut has something stand at once, and fade as it goes.
var pnFadesOut = s.Of(
	ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: pnSoftTime}, Opacity: true}),
	s.Exit(s.Opacity(0)),
)

// ZoomHUD shows a notice in the corner of the page while there is one. It takes
// no click, no scroll and no focus from what is under it.
func ZoomHUD(notice *ui.Signal[ZoomNotice]) {
	ui.Show(func() bool { return notice.Get() != ZoomNotice{} }, func() {
		ui.Row().IgnoreInput(true).Style(
			s.Position(s.Absolute), s.Right(pnZoomAside), s.Bottom(pnZoomAside), s.Padding(pnZoomPadY, pnZoomPadX),
			s.Radius(pnRadius), s.Background(pnRaise), pnFadesOut,
		).Children(func() {
			pnFigureInk(ui.Text(func() string { return notice.Get().text() }), pnZoomText, pnInk)
		})
	})
}
