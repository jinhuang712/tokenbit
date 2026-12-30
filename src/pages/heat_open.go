package pages

import (
	"slices"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/tokenbit/src/index"
)

// A day of the activity leads to its own figures.

// heatSteps are how many days an arrow key goes on by.
var heatSteps = map[ui.Key]int{ui.KeyLeft: -pnDaysInWeek, ui.KeyRight: pnDaysInWeek, ui.KeyUp: -1, ui.KeyDown: 1}

// heatLink opens the days of the activity, by a click or by the keyboard.
type heatLink struct {
	v     *Screen
	nav   func(Selection)
	heat  heat
	chart heatChart
	held  bool      // the pointer is what clicks
	from  time.Time // the day that it was pressed on
}

// dayRange is the range of one day, which is up to now for the one that runs.
func dayRange(day, now time.Time) timeRange {
	if !day.Before(index.Midnight(now)) {
		return timeRange{}
	}
	return span{day, index.MidnightAfter(day, 1)}.custom(now)
}

// leads is the range of a day with use, unless it is the one that shows.
func (l *heatLink) leads(day time.Time) (timeRange, bool) {
	i := slices.IndexFunc(l.heat.days, func(d point) bool { return d.At.Equal(day) })
	if i < 0 || l.heat.days[i].Total == 0 {
		return timeRange{}, false
	}
	now, on := pnNow(l.v), l.v.span()
	if on.whole(now) && on.from.Equal(day) && on.lastDay().Equal(day) {
		return timeRange{}, false
	}
	return dayRange(day, now), true
}

// on has the chart take clicks and the keyboard.
func (l *heatLink) on() {
	chart := pnTap(l.chart.Element, l.open).OnPointer(l.point).OnKey(l.key)
	chart.Description(Say("用方向键选择日期，按回车键查看当天", "Pick a day with the arrow keys, and press Enter to open it"))
	chart.Value(func() string { return heatDayText(l.heat.days, heatDay.Get()) })
	chart.Style(s.Cursor(func() s.CursorShape {
		if _, ok := l.leads(heatDay.Get()); ok {
			return s.CursorPointer
		}
		return s.CursorDefault
	}))
	ui.Watch(chart.FocusVisible, func(on, was bool) {
		switch {
		case was && !on: // the keyboard went on
			l.chart.read(time.Time{})
		case on && heatDay.Peek().IsZero():
			l.chart.read(l.heat.days[len(l.heat.days)-1].At)
		}
	})
}

func (l *heatLink) point(ev ui.PointerEvent) {
	at := l.heat.at(l.chart.LayoutBounds().W, ev.X, ev.Y)
	l.chart.read(at)
	if ev.Kind != ui.PointerPress {
		return
	}
	l.held, l.from = true, at
	if ev.Button != 0 || pnTime.turning() {
		l.from = time.Time{}
	}
}

// open goes to the day that is read. A press that ends on another day than it
// began on opens none.
func (l *heatLink) open() {
	day, held := heatDay.Peek(), l.held
	l.held = false
	if held && !day.Equal(l.from) {
		return
	}
	if r, ok := l.leads(day); ok {
		pnTime.into(l.v, l.nav, r)
	}
}

func (l *heatLink) key(ev ui.KeyEvent) bool {
	l.held = false
	by, ok := heatSteps[ev.Key]
	if !ok || ev.Mods != 0 {
		return false
	}
	l.chart.read(l.heat.step(l.chart.LayoutBounds().W, heatDay.Peek(), by))
	return true
}

// step is the day that many days on from another, as far as the chart shows
// them. It begins with the last one.
func (h heat) step(width float32, from time.Time, by int) time.Time {
	first, last := h.scale(width).skip*pnDaysInWeek, len(h.days)-1
	i := slices.IndexFunc(h.days, func(d point) bool { return d.At.Equal(from) })
	switch to := i + by; {
	case i < first:
		return h.days[last].At
	case to < first || to > last:
		return from
	default:
		return h.days[to].At
	}
}

// heatDayText is a day of the activity in words.
func heatDayText(days []point, at time.Time) string {
	i := slices.IndexFunc(days, func(d point) bool { return d.At.Equal(at) })
	if i < 0 {
		return ""
	}
	used := Say("没有记录", "No records")
	if days[i].Total > 0 {
		used = pnTotal(days[i].Total)
	}
	return heatDayName(at) + " " + used
}
