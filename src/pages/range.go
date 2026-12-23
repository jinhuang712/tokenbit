package pages

import (
	"fmt"
	"slices"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/tokenbit/src/index"
)

// The range that is picked, on the page and in its charts of days.

// ranged reports a page whose figures are for a range that the reader picks.
func (sel Selection) ranged() bool { return pnIsOverview(sel.Page) || sel.Page == "models" }

// usualRange is what a page opens with.
func usualRange(page string) timeRange {
	if page == "models" {
		return lastDays(pnDaysInWeek)
	}
	return timeRange{}
}

// carried is the range that another page opens with: the one picked here, and
// its own usual one if nothing was picked.
func (sel Selection) carried(page string) timeRange {
	if !sel.ranged() || sel.timeRange == usualRange(sel.Page) {
		return usualRange(page)
	}
	return sel.timeRange
}

// chart are the first and the last day of the chart of days.
func (v *Screen) chart() (first, last time.Time) {
	if v.ChartFrom.IsZero() {
		last = index.Midnight(pnNow(v))
		return last.AddDate(0, 0, 1-index.DaysShown), last
	}
	return v.ChartFrom, v.ChartTo
}

// chartName tells the days of the chart in words.
func (v *Screen) chartName() string {
	first, last := v.chart()
	if now := pnNow(v); !last.Equal(index.Midnight(now)) {
		return dateText(first, now) + Say(" 到 ", " to ") + dateText(last, now)
	}
	return fmt.Sprintf(Say("近 %d 天", "Last %d days"), daysBetween(first, last)+1)
}

// span is what the picked range comes to. The figures on their way are not
// waited for, except for a billing period, whose day the index knows.
func (v *Screen) span() span {
	if v.Going != nil && v.Going.ranged() && v.Going.Period != periodMonth {
		return v.Going.at(pnNow(v))
	}
	return span{v.From.In(pnNow(v).Location()), v.Until.In(pnNow(v).Location())}
}

// used sums whole days, which the screen holds for the whole history.
func (v *Screen) used(at span) (total int64, known bool) {
	if !at.whole(pnNow(v)) {
		return 0, false
	}
	for _, day := range v.Days {
		if !day.At.Before(at.from) && day.At.Before(at.until) {
			total += day.Total
		}
	}
	return total, true
}

// ---- in a chart ----

// litDays are the days of a chart that the range covers, up to but without
// to. A framed range also has a ground of its own.
type litDays struct {
	from, to int
	framed   bool
}

// lit finds the range among the days of the chart. Today alone leaves the
// whole chart lit, since its one day is still open.
func (v *Screen) lit() litDays {
	first, last := v.chart()
	n := daysBetween(first, last) + 1
	at := span{v.From.Local(), v.Until.Local()}
	if v.From.IsZero() || pnSameDay(v.From, pnNow(v)) {
		return litDays{to: n}
	}
	from := min(max(daysBetween(first, index.Midnight(at.from)), 0), n-1)
	to := min(max(daysBetween(first, at.lastDay())+1, from+1), n)
	return litDays{from, to, v.Select.framed()}
}

func (l litDays) has(day int) bool { return day >= l.from && day < l.to }

const (
	pnBandAside  = 6  // room of a band beside the first and the last day
	pnBandAbove  = 10 // and above, where the figure of the highest day stands
	pnHandle     = 5
	pnHandleTall = 18
	pnHandleNear = 7 // how far off a handle can still be taken
)

// dayScale places the days of a chart.
type dayScale struct {
	box  ui.Rect // where the days are drawn
	step float32 // between two days
}

func scaleDays(r ui.Rect, days int, height float32) dayScale {
	box := ui.Rect{X: r.X + pnAxisRoom, Y: r.Y, W: r.W - pnAxisRoom - 4, H: height}
	return dayScale{box, (box.W - pnBlock) / float32(max(1, days-1))}
}

func (d dayScale) x(day float32) float32 { return d.box.X + pnBlock/2 + day*d.step }

// day is the one nearest to x.
func (d dayScale) day(x float32, days int) int {
	return min(max(int((x-d.x(0))/d.step+.5), 0), days-1)
}

// edges are the two sides of the days.
func (d dayScale) edges(l litDays) (left, right float32) {
	left = max(d.x(float32(l.from)-.5), d.box.X-pnBandAside)
	right = min(d.x(float32(l.to)-.5), d.box.X+d.box.W+4)
	return left, right
}

// dates are the days with a date under the chart: the first one, and from
// there every week whose date still ends within the chart.
func (d dayScale) dates(days int) []int {
	const room, half = 48, 16
	every := pnDaysInWeek
	for float32(every)*d.step < room {
		every *= 2
	}
	var dates []int
	for i := 0; i < days && (i == 0 || d.x(float32(i))+half <= d.box.X+d.box.W+4); i += every {
		dates = append(dates, i)
	}
	return dates
}

func (d dayScale) drawBand(p *ui.Painter, l litDays) {
	if !l.framed {
		return
	}
	left, right := d.edges(l)
	top := d.box.Y - pnBandAbove
	p.Fill(ui.Rect{X: left, Y: top, W: right - left, H: d.box.H + pnBandAbove}, pnBright.Alpha(.05), 0)
	for _, x := range [...]float32{left, right} {
		p.Line(x, top, x, d.box.Y+d.box.H, 1, pnMarkInk.Alpha(.45))
		p.Fill(ui.Rect{X: x - pnHandle/2., Y: d.box.Y + (d.box.H-pnHandleTall)/2, W: pnHandle, H: pnHandleTall}, pnMarkInk, 1)
	}
}

// ---- picking in a chart ----

// dayBrush picks days on a chart: a click takes one, a drag a stretch, and a
// drag of a handle moves that side of the band.
type dayBrush struct {
	days  []time.Time
	lit   litDays
	pick  func(first, last time.Time)
	lift  func() // back to the usual range
	drag  *ui.Signal[litDays]
	press bool
	from  int // the day that stays while the pointer moves
}

func newDayBrush(days []time.Time, v *Screen, nav func(Selection)) *dayBrush {
	return &dayBrush{
		days: days, lit: v.lit(), drag: ui.NewSignal(litDays{}),
		pick: func(first, last time.Time) {
			pnTime.once(v, nav, span{first, last.AddDate(0, 0, 1)}.custom(pnNow(v)))
		},
		lift: func() { pnTime.leave(v, nav, usualRange(v.at().Page)) },
	}
}

// ground draws the band under the chart: the days being picked, or else those
// of the range.
func (b *dayBrush) ground(height float32) {
	ui.Dynamic(func() {
		l := b.drag.Get()
		if !l.framed {
			l = b.lit
		}
		ui.Box().Style(s.Width(s.Fill), s.Height(s.Fill)).Draw(func(p *ui.Painter, r ui.Rect) {
			scaleDays(r, len(b.days), height).drawBand(p, l)
		})
	})
}

// on takes the pointer on the strip of a day.
func (b *dayBrush) on(strip ui.Element, day int) {
	strip.OnPointer(func(ev ui.PointerEvent) {
		if ev.Button != 0 {
			return
		}
		box := strip.LayoutBounds()
		scale := scaleDays(pnStripFrame(box, day, len(b.days)), len(b.days), box.H)
		near := scale.day(box.X+ev.X, len(b.days))
		switch ev.Kind {
		case ui.PointerPress:
			b.press, b.from = true, b.anchor(scale, box.X+ev.X, near)
		case ui.PointerMove:
			if b.press && (near != day || b.drag.Peek().framed) {
				b.drag.Set(b.between(near))
			}
		case ui.PointerRelease:
			b.end(near)
		case ui.PointerCancel:
			b.press = false
			b.drag.Set(litDays{})
		}
	})
}

// anchor is the far side of the band when a handle was taken, and else the
// day itself.
func (b *dayBrush) anchor(scale dayScale, x float32, near int) int {
	if !b.lit.framed {
		return near
	}
	left, right := scale.edges(b.lit)
	switch {
	case max(x-left, left-x) <= pnHandleNear:
		return b.lit.to - 1
	case max(x-right, right-x) <= pnHandleNear:
		return b.lit.from
	}
	return near
}

func (b *dayBrush) between(day int) litDays {
	return litDays{min(b.from, day), max(b.from, day) + 1, true}
}

func (b *dayBrush) end(day int) {
	if !b.press {
		return
	}
	b.press = false
	moved := b.drag.Peek().framed
	b.drag.Set(litDays{})
	picked := b.between(day)
	switch {
	case !moved && b.from != day: // a handle that was only clicked
	case !moved && picked == b.lit:
		b.lift()
	default:
		b.pick(b.days[picked.from], b.days[picked.to-1])
	}
}

func dayTimes(points []point) []time.Time {
	out := make([]time.Time, len(points))
	for i, p := range points {
		out[i] = p.At
	}
	return out
}

// within cuts the history to the days of the chart.
func (v *Screen) within() []point {
	first, last := v.chart()
	from := slices.IndexFunc(v.Days, func(d point) bool { return !d.At.Before(first) })
	if from < 0 {
		return nil
	}
	days := v.Days[from:]
	if to := slices.IndexFunc(days, func(d point) bool { return d.At.After(last) }); to >= 0 {
		days = days[:to]
	}
	return days
}
