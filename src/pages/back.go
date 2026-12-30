package pages

import (
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// The way back from a part of a range that the reader went into through a chart.

const pnBackIcon = 14

// way leads from a range into a part of it.
type way struct {
	from, to timeRange
	usual    bool // nobody chose the range that it leads from
}

// title names the range that it leads from. Only the index knows the days of an
// earlier billing cycle.
func (w way) title(now time.Time) string {
	if w.from.Period == periodMonth && w.from.Back >= len(pnCycleNames) {
		return Say("更早的账期", "An earlier cycle")
	}
	return w.from.title(w.from.at(now), now)
}

// wayBack is the last way to a range, if a chart led there.
func (t *timePicker) wayBack(r timeRange) (way, bool) {
	ways := t.waysTo(r)
	if len(ways) == 0 {
		return way{}, false
	}
	return ways[len(ways)-1], true
}

// wayInto leads on from a range. The figures of an earlier click may still be on
// their way, and then the way that it took tells whether the range was chosen.
func (t *timePicker) wayInto(from, to timeRange) way {
	for _, one := range t.ways {
		if one.from == from {
			return way{from, to, one.usual}
		}
	}
	return way{from, to, !t.kept.holds(from)}
}

// backOut goes to the range that led to the one that shows or is on its way, or
// else to the usual one of the page.
func (t *timePicker) backOut(v *Screen, nav func(Selection)) {
	on := v.at()
	last, ok := t.wayBack(on.timeRange)
	if !ok {
		t.kept.drop()
		t.through(v, nav, usualRange(on.Page), nil)
		return
	}
	if last.usual {
		t.kept.drop()
	} else {
		t.kept.pick(last.from)
	}
	ways := t.waysTo(on.timeRange)
	t.through(v, nav, last.from, ways[:len(ways)-1])
}

// pnBack leads one step back out of the chart. Without such a step there is
// nothing, and the keyboard keeps its place.
func pnBack(v *Screen, nav func(Selection)) {
	on := v.at().timeRange
	last, ok := pnTime.wayBack(on)
	if !ok {
		pnFocus.skip()
		return
	}
	name := Say("返回：", "Back: ") + last.title(pnNow(v))
	row := ui.Row().Group().Label(name).Tooltip(name)
	pnTap(row, func() {
		if pnTime.turning() {
			return // the second press of a double click
		}
		if row.FocusVisible() && len(pnTime.waysTo(on)) == 1 {
			pnFocus.pass() // to the time, since this was the last step
		}
		pnTime.backOut(v, nav)
	})
	row.Style(s.Width(pnBarHeight), s.Height(pnBarHeight), s.Shrink(0), s.Align(s.Center), s.Justify(s.Center), s.Radius(pnRadius), pnTouchOn(pnTrack), pnNoHandle).Children(func() {
		svgIcon("ui/chevron-left", pnBackIcon, pnIconLit).Style(pnGroupInk(pnIconLit, pnInk))
	})
}
