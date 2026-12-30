package pages

import (
	"fmt"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// The range that is picked, on the page and in its charts.

// ranged reports a page whose figures are for a range that the reader picks.
func (sel Selection) ranged() bool { return pnIsOverview(sel.Page) || sel.Page == "models" }

// usualRange is what a page opens with.
func usualRange(page string) timeRange {
	if page == "models" {
		return lastDays(pnDaysInWeek)
	}
	return timeRange{}
}

// chartName tells the range of the charts in words.
func (v *Screen) chartName() string {
	if c := v.Cycle; c != nil && c.Available {
		return v.cycleLabel()
	}
	return v.Select.title(v.covered(), pnNow(v))
}

// title tells a range in words, which is at those times now.
func (r timeRange) title(at span, now time.Time) string {
	switch r.Period {
	case "":
		return Say("今天", "Today")
	case periodYesterday:
		return Say("昨天", "Yesterday")
	case periodQuota:
		if r.Back > 0 {
			return Say("上一轮额度", "Previous quota cycle")
		}
		return Say("本轮额度", "Current quota cycle")
	case periodMonth:
		if r.Back < len(pnCycleNames) {
			return pnCycleNames[r.Back].String()
		}
		return r.name(at, now)
	case periodCustom:
		if r.From >= 0 || !r.running() {
			return r.name(at, now)
		}
		if seconds := -r.From; seconds <= 2*secondsPerDay || seconds%secondsPerDay != 0 {
			return Say("最近 ", "Last ") + Amount(max(1, seconds/secondsPerHour), "小时", "hour")
		}
		return pnLastDays(int(-r.From / secondsPerDay))
	}
	return pnLastDays(r.days())
}

// pnCycleNames are the billing cycles with a name, this one first.
var pnCycleNames = [...]words{{"本账期", "This cycle"}, {"上一账期", "Last cycle"}}

// plotName tells what the charts show in words. That of today goes back over
// the end of yesterday.
func (v *Screen) plotName() string {
	if v.Line.litFrom > 0 {
		return Say("近 24 小时", "Last 24 hours")
	}
	return v.chartName()
}

// about says something of the picked range.
func (v *Screen) about(what string) string { return ofRange(v.chartName(), what) }

// aboutPlot says something of all that the charts show.
func (v *Screen) aboutPlot(what string) string { return ofRange(v.plotName(), what) }

func ofRange(name, what string) string {
	if last := name[len(name)-1]; !inEnglish.Load() && last >= '0' && last <= '9' {
		name += " " // between a figure and a word
	}
	return name + what
}

func pnLastDays(n int) string { return fmt.Sprintf(Say("近 %d 天", "Last %d days"), n) }

// covered is the range that the figures are for.
func (v *Screen) covered() span {
	return span{v.From.In(pnNow(v).Location()), v.Until.In(pnNow(v).Location())}
}

// span is what the picked range comes to. The figures on their way are not
// waited for, except for a billing period, whose day the index knows.
func (v *Screen) span() span {
	if v.Going != nil && v.Going.ranged() && v.Going.Period != periodMonth && v.Going.Period != periodQuota {
		return v.Going.at(pnNow(v))
	}
	return v.covered()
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

const (
	pnBandAside = 6  // room of a band beside the first and the last day
	pnBandAbove = 10 // and above, where the figure of the highest day stands
	pnTickRoom  = 72 // from one label under a chart to the next, at the least
	pnTickLeast = 44 // where the clock changes between two of them
	pnHalfStep  = .5 // from a day to where the next one begins
)

// dayScale places the days of a chart, or its hours.
type dayScale struct {
	box  ui.Rect // where the days are drawn
	left float32 // the place of the first one
	step float32 // between two days
}

// scaleDays spreads the days over the chart. One alone stands in the middle.
func scaleDays(r ui.Rect, days int, height float32) dayScale {
	box := ui.Rect{X: r.X + pnAxisRoom, Y: r.Y, W: r.W - pnAxisRoom - pnPlotRight, H: height}
	d := dayScale{box: box, left: box.X + pnBlock/2, step: (box.W - pnBlock) / float32(max(1, days-1))}
	if days == 1 {
		d.left = box.X + box.W/2
	}
	return d
}

func (d dayScale) x(day float32) float32 { return d.left + day*d.step }

// dawn is where the picked range begins on the chart, halfway between its
// first hour and the one before.
func (d dayScale) dawn(t timeline) float32 { return d.x(float32(t.litFrom) - pnHalfStep) }

// lit draws lines at the strength they have before the picked range and in it.
// They run on from one to the other, so each side is cut off where it ends.
func (d dayScale) lit(p *ui.Painter, t timeline, draw func(strength float32)) {
	if t.litFrom == 0 {
		draw(1)
		return
	}
	dawn, right := d.dawn(t), d.box.X+d.box.W+pnPlotRight
	side := ui.Rect{X: d.box.X - pnAxisRoom, Y: d.box.Y - pnPlotFoot, H: d.box.H + 2*pnPlotFoot}
	before, today := side, side
	before.W = dawn - side.X
	today.X, today.W = dawn, right-dawn
	p.Clip(before, 0, func() { draw(pnDimLine) })
	p.Clip(today, 0, func() { draw(1) })
}

// day is the one nearest to x.
func (d dayScale) day(x float32, days int) int {
	return min(max(int((x-d.x(0))/d.step+.5), 0), days-1)
}

// every is how many hours or days lie between two labels.
func (d dayScale) every(t timeline) int {
	steps := []int{1, 2, pnDaysInWeek}
	if t.hourly {
		steps = []int{1, 2, 3, 6, 12, hoursPerDay}
	}
	for _, n := range steps {
		if float32(n)*d.step >= pnTickRoom {
			return n
		}
	}
	n := steps[len(steps)-1]
	for float32(n)*d.step < pnTickRoom {
		n *= 2
	}
	return n
}

// ticks are the hours or days with a label under the chart: days in even steps
// from the first one, and hours in even steps of the clock.
func (d dayScale) ticks(t timeline) []int {
	if d.step <= 0 {
		return nil
	}
	every := d.every(t)
	var ticks []int
	for i, start := range t.starts {
		due := i%every == 0
		if t.hourly {
			due = start.Hour()%every == 0 || i > 0 && t.beginsDay(i)
		}
		if n := len(ticks); due && (n == 0 || float32(i-ticks[n-1])*d.step >= pnTickLeast) {
			ticks = append(ticks, i)
		}
	}
	return ticks
}

// labelLeft is where a label under a day begins. The last one keeps within the
// chart.
func (d dayScale) labelLeft(day int, width float32) float32 {
	return min(d.x(float32(day))-width/2, d.box.X+d.box.W+4-width)
}

// drawBand lights the ground of the days that are being picked.
func (d dayScale) drawBand(p *ui.Painter, picked stretch) {
	left := max(d.x(float32(picked.from)-pnHalfStep), d.box.X-pnBandAside)
	right := min(d.x(float32(picked.to)-pnHalfStep), d.box.X+d.box.W+4)
	top := d.box.Y - pnBandAbove
	p.Fill(ui.Rect{X: left, Y: top, W: right - left, H: d.box.H + pnBandAbove}, pnBright.Alpha(.05), 0)
	for _, x := range [...]float32{left, right} {
		p.Line(x, top, x, d.box.Y+d.box.H, 1, pnMarkInk.Alpha(.45))
	}
}

// ---- picking in a chart ----

// dayBrush picks hours or days on a chart: a click goes into one, a drag into
// a stretch, and a click on one that stands alone leads back out.
type dayBrush struct {
	line  timeline
	shows func(day int) bool // the chart has a figure there
	cut   func(stretch) (timeRange, bool)
	pick  func(timeRange)
	back  func()
	drag  *ui.Signal[stretch]
	drags *ui.Memo[bool]
	press bool
	from  int // the day that stays while the pointer moves
}

func newDayBrush(v *Screen, shows func(day int) bool, nav func(Selection)) *dayBrush {
	drag := ui.NewSignal(stretch{})
	return &dayBrush{
		line: v.Line, shows: shows, drag: drag,
		drags: ui.NewMemo(func() bool { return drag.Get().to > 0 }),
		cut:   func(days stretch) (timeRange, bool) { return v.Line.cut(days, pnNow(v)) },
		pick:  func(r timeRange) { pnTime.into(v, nav, r) },
		back:  func() { pnTime.out(v, nav) },
	}
}

// ground draws the band of the days being picked under the chart.
func (b *dayBrush) ground(height float32) {
	ui.Dynamic(func() {
		picked := b.drag.Get()
		ui.Box().Style(s.Width(s.Fill), s.Height(s.Fill)).Draw(func(p *ui.Painter, r ui.Rect) {
			if picked.to > 0 {
				scaleDays(r, len(b.line.starts), height).drawBand(p, picked)
			}
		})
	})
}

// on takes the pointer on the strip of a day. Those ahead of now take none,
// and a drag that goes on over them ends at the last one before.
func (b *dayBrush) on(strip ui.Element, day int) {
	if day > b.line.last() {
		return
	}
	days := len(b.line.starts)
	strip.Style(b.cursor(day)).OnPointer(func(ev ui.PointerEvent) {
		if ev.Button != 0 {
			return
		}
		box := strip.LayoutBounds()
		scale := scaleDays(pnStripFrame(box, day, days), days, box.H)
		near := min(scale.day(box.X+ev.X, days), b.line.last())
		switch ev.Kind {
		case ui.PointerPress:
			b.press, b.from = !pnTime.turning(), near
		case ui.PointerMove:
			if b.press && (near != b.from || b.dragged()) {
				b.drag.Set(b.between(near))
			}
		case ui.PointerRelease:
			b.release(near)
		case ui.PointerCancel:
			b.press = false
			b.drag.Set(stretch{})
		}
	})
}

// cursor tells a day that a click leads from, and the picking of a stretch. The
// strip that was pressed keeps the pointer until it is let go, also beyond it.
func (b *dayBrush) cursor(day int) s.Attr {
	rests := s.CursorDefault
	if b.clicks(day) {
		rests = s.CursorPointer
	}
	return s.Cursor(func() s.CursorShape {
		if b.drags.Get() {
			return s.CursorCrosshair
		}
		return rests
	})
}

// clicks reports a day that a click leads from.
func (b *dayBrush) clicks(day int) bool {
	if len(b.line.starts) == 1 {
		return true // back out
	}
	_, ok := b.leads(stretch{day, day + 1})
	return ok
}

// leads is the range that days go to. Those without a figure have none, since
// there would be no chart to come back from.
func (b *dayBrush) leads(days stretch) (timeRange, bool) {
	for day := days.from; day < days.to; day++ {
		if b.shows(day) {
			return b.cut(days)
		}
	}
	return timeRange{}, false
}

func (b *dayBrush) dragged() bool { return b.drag.Peek().to > 0 }

func (b *dayBrush) between(day int) stretch {
	return stretch{min(b.from, day), max(b.from, day) + 1}
}

func (b *dayBrush) release(day int) {
	if !b.press {
		return
	}
	b.press = false
	b.drag.Set(stretch{})
	b.follow(b.between(day))
}

// follow takes a choice from the keyboard or a completed pointer gesture.
func (b *dayBrush) follow(days stretch) {
	if len(b.line.starts) == 1 {
		b.back()
		return
	}
	if r, ok := b.leads(days); ok {
		b.pick(r)
	}
}
