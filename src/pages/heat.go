package pages

import (
	"fmt"
	"slices"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/tokenbit/src/index"
)

// A year of activity, a column for each week from Monday and a small square
// for each day. A day without use is a dot, and a day with use grows out of
// one.

const (
	pnHeatWeeks  = 52   // at the most; a narrow window has fewer
	pnHeatPitch  = 15.7 // at the least; the squares grow with the window
	pnHeatTall   = 28   // the most from row to row
	pnHeatApart  = 3
	pnHeatDot    = 3
	pnHeatRound  = 1.6
	pnHeatLift   = 3 // how much a square grows under the pointer
	pnHeatWave   = 620 * time.Millisecond
	pnBeatTime   = 900 * time.Millisecond
	pnBeatReach  = 9 // how far the ring of today goes out
	pnDaysInWeek = 7
)

// heatDay is the day under the pointer, zero for none. New figures make the
// chart anew under the pointer, so it is kept outside.
var heatDay = ui.NewSignal(time.Time{})

// pnActivity only tells of its days.
func pnActivity(v *Screen) { pnActivityNav(v, nil) }

// pnActivityNav is the activity whose days with use lead to their figures.
func pnActivityNav(v *Screen, nav func(Selection)) {
	days := pnWholeWeeks(v.Days)
	if len(days) == 0 {
		return
	}
	used, streak := heatFacts(days)
	h := newHeat(days)
	ui.Column().Style(s.Width(s.Fill), s.Shrink(0), s.Gap(14)).Children(func() {
		pnPlotTitle("activity", Say("活跃度", "Activity"), func() {
			ui.Spacer()
			ui.Dynamic(func() { pnHeatReading(days, heatDay.Get(), used, streak) })
		})
		chart := newHeatChart(h, used)
		if nav != nil {
			(&heatLink{v: v, nav: nav, heat: h, chart: chart}).on()
		}
	})
}

// heatChart is where the days are drawn, and read one at a time.
type heatChart struct{ ui.Element }

func newHeatChart(h heat, used int) heatChart {
	chart := heatChart{ui.Box().Style(s.Width(s.Fill)).Measure(func(width, _ float32) (w, t float32) { return width, h.scale(width).height() + pnPlotFoot })}
	chart.Label(Say("近一年活跃度，", "Activity of the last year: ") + usedDays(used)).Draw(h.draw)
	chart.OnPointerMove(func(x, y float32) { chart.read(h.at(chart.LayoutBounds().W, x, y)) })
	chart.OnHover(func(in bool) {
		if !in {
			chart.read(time.Time{})
		}
	})
	return chart
}

// read tells of a day, or of the whole year for none.
func (c heatChart) read(day time.Time) {
	if !day.Equal(heatDay.Peek()) {
		heatDay.Set(day)
		c.Repaint()
	}
}

func heatDayName(at time.Time) string { return at.Format(dayLayout()) + " " + pnWeekdayName(at) }

func usedDays(n int) string { return Amount(int64(n), "天有用量", "active day") }

// heatFacts counts the days with use, and those in a row up to now. A day
// that has only begun does not end the row.
func heatFacts(days []point) (used, streak int) {
	for i, d := range days {
		switch {
		case d.Total > 0:
			used++
			streak++
		case i < len(days)-1:
			streak = 0
		}
	}
	return used, streak
}

// pnHeatReading stands at the end of the title: the day under the pointer,
// or else what the year comes to.
func pnHeatReading(days []point, at time.Time, used, streak int) {
	row := ui.Row().Style(s.Height(22), s.Align(s.Center), s.Gap(8), s.Shrink(0))
	i := slices.IndexFunc(days, func(d point) bool { return d.At.Equal(at) })
	if i < 0 {
		row.Children(func() {
			pnHeatFact("calendar", words{"活跃", ""}, used, words{"天", "active days"})
			pnSpaceAside(10)
			pnHeatFact("bolt", words{"连续", ""}, streak, words{"天", "in a row"})
		})
		return
	}
	d := days[i]
	row.Children(func() {
		pnText(heatDayName(d.At), 12, pnMute).Style(s.FontFeatures(pnDigits))
		if d.Total == 0 {
			pnText(Say("没有记录", "No records"), 12, pnMute)
			return
		}
		pnDigitsText(pnTotal(d.Total), 13, pnInk, s.Medium)
		tools := pnToolsBySize(d)
		for _, tool := range tools {
			pnSpaceAside(2)
			ui.Box().Style(s.Width(8), s.Height(8), s.Radius(1), s.Background(tool.tone))
			if len(tools) == 1 { // its figure stands there already
				pnText(tool.name, 12, pnSub)
				return
			}
			pnDigitsText(pnTotal(tool.total), 12, pnSub, s.Regular)
		}
	})
}

func pnHeatFact(icon string, before words, n int, after words) {
	glyph(icon, 13, pnIcon)
	ui.Row().Style(s.Align(s.Baseline), s.Gap(4)).Children(func() {
		if before.String() != "" {
			pnText(before.String(), 12, pnMute)
		}
		pnDigitsText(fmt.Sprint(n), 12.5, pnSub, s.Medium)
		pnText(after.String(), 12, pnMute)
	})
}

// heat is the activity of the days, with the tone of each, and how far each
// has grown out of its dot.
type heat struct {
	days   []point
	levels []*move
	grown  []*move
	beat   *move
}

func newHeat(days []point) heat {
	h := heat{days: days}
	cuts, last := pnHeatCuts(days), len(days)-1
	first := max(slices.IndexFunc(days, func(d point) bool { return d.Total > 0 }), 0)
	for i, d := range days {
		level, whole := float32(0), float32(0)
		if d.Total > 0 {
			level, whole = float32(pnHeatLevel(d.Total, cuts)), 1
		}
		name := d.At.Format(time.DateOnly)
		h.levels = append(h.levels, pnMoves.to("heat "+name, level, level))
		grown := pnMoves.to("grown "+name, 0, whole)
		if grown.began.IsZero() && grown.from == 0 {
			grown.wait = heatWait(i-first, last-first)
		}
		h.grown = append(h.grown, grown)
	}
	h.beat = pnMoves.beat("today", fmt.Sprint(days[last].Total), pnHeatWave+pnMoveTime/2).over(pnBeatTime)
	return h
}

// heatWait has the squares grow one after the other, from the first day with
// use to the last.
func heatWait(i, last int) time.Duration {
	return pnHeatWave * time.Duration(max(i, 0)) / time.Duration(max(last, 1))
}

// heatScale places the weeks that fit into a width, the last one at its end.
type heatScale struct {
	weeks, skip int
	pitch, row  float32 // from week to week, and from day to day
}

func (sc heatScale) height() float32 { return pnDaysInWeek*sc.row - pnHeatApart }

func (h heat) scale(width float32) heatScale {
	all := (len(h.days) + pnDaysInWeek - 1) / pnDaysInWeek
	width -= pnAxisRoom
	weeks := min(max(int((width+pnHeatApart)/pnHeatPitch), 1), all)
	pitch := (width + pnHeatApart) / float32(weeks)
	return heatScale{weeks: weeks, skip: all - weeks, pitch: pitch, row: min(pitch, pnHeatTall)}
}

// at is the day at a place in the chart.
func (h heat) at(width, x, y float32) time.Time {
	sc := h.scale(width)
	x -= pnAxisRoom - pnHeatApart/2.
	y += pnHeatApart / 2.
	week, day := int(x/sc.pitch), int(y/sc.row)
	i := (week+sc.skip)*pnDaysInWeek + day
	if x < 0 || y < 0 || week >= sc.weeks || day >= pnDaysInWeek || i >= len(h.days) {
		return time.Time{}
	}
	return h.days[i].At
}

func (h heat) draw(p *ui.Painter, r ui.Rect) {
	sc := h.scale(r.W)
	left := r.X + pnAxisRoom
	block := ui.Rect{W: sc.pitch - pnHeatApart, H: sc.row - pnHeatApart}
	place := func(col, row float32) ui.Rect {
		block.X, block.Y = left+col*sc.pitch, r.Y+row*sc.row
		return block
	}
	ring := h.pointed(p, sc)
	for i := sc.skip * pnDaysInWeek; i < len(h.days); i++ {
		col, row := float32(i/pnDaysInWeek-sc.skip), float32(i%pnDaysInWeek)
		box, grown := place(col, row), h.grown[i].now(p)
		if grown < 1 {
			p.Fill(centred(box, pnHeatDot, pnHeatDot), pnOff.Alpha(1-grown), pnBlockRound)
		}
		if grown == 0 {
			continue
		}
		lift := pnHeatLift * ring.near(col, row)
		w, t := pnHeatDot+(box.W-pnHeatDot)*grown+lift, pnHeatDot+(box.H-pnHeatDot)*grown+lift
		p.Fill(centred(box, w, t), pnHeatTone(h.levels[i].now(p)).Alpha(min(2*grown, 1)), pnHeatRound)
	}
	if ring.on > 0 {
		box := place(ring.col, ring.row)
		p.Border(centred(box, box.W+pnHeatLift+3, box.H+pnHeatLift+3), pnBright.Alpha(.85*ring.on), 1, pnHeatRound+1.4)
	}
	h.drawBeat(p, place(float32((len(h.days)-1)/pnDaysInWeek-sc.skip), float32((len(h.days)-1)%pnDaysInWeek)))
	for i := 0; i < pnDaysInWeek-1; i += 2 { // every other day has its name
		label := pnPlotLabel(p, pnWeekdayName(h.days[i].At))
		p.Text(label, r.X, r.Y+float32(i)*sc.row+(block.H-label.Height)/2, pnMute)
	}
	for _, m := range pnMonthMarks(h.days[sc.skip*pnDaysInWeek:]) {
		p.Text(pnPlotLabel(p, m.name), left+float32(m.week)*sc.pitch, r.Y+sc.height()+9, pnMute)
	}
}

// drawBeat sends a ring out from today when its use has grown.
func (h heat) drawBeat(p *ui.Painter, box ui.Rect) {
	if h.days[len(h.days)-1].Total == 0 {
		return
	}
	if out := h.beat.now(p); out > 0 && out < 1 {
		p.Border(centred(box, box.W+2*pnBeatReach*out, box.H+2*pnBeatReach*out), pnBright.Alpha(.7*(1-out)), 1, pnHeatRound+pnBeatReach*out/3)
	}
}

// heatRing marks the day under the pointer. It glides from day to day.
type heatRing struct{ col, row, on float32 }

func (h heat) pointed(p *ui.Painter, sc heatScale) heatRing {
	i := slices.IndexFunc(h.days, func(d point) bool { return d.At.Equal(heatDay.Peek()) })
	on := pnMoves.at["ring"]
	if i < sc.skip*pnDaysInWeek {
		if on == nil {
			return heatRing{}
		}
		on = pnMoves.to("ring", 0, 0).over(pnSoftTime)
		return heatRing{pnMoves.at["ring x"].now(p), pnMoves.at["ring y"].now(p), on.now(p)}
	}
	col, row := float32(i/pnDaysInWeek-sc.skip), float32(i%pnDaysInWeek)
	if on == nil || on.shown == 0 {
		pnMoves.jump("ring x", col)
		pnMoves.jump("ring y", row)
	}
	x, y := pnMoves.to("ring x", col, col).over(pnSoftTime), pnMoves.to("ring y", row, row).over(pnSoftTime)
	return heatRing{x.now(p), y.now(p), pnMoves.to("ring", 0, 1).over(pnSoftTime).now(p)}
}

// near is how much of the lift a day takes: all of it under the ring, and
// none from the next day on.
func (r heatRing) near(col, row float32) float32 {
	dx, dy := max(col-r.col, r.col-col), max(row-r.row, r.row-row)
	return r.on * max(1-max(dx, dy), 0)
}

func centred(in ui.Rect, w, h float32) ui.Rect {
	return ui.Rect{X: in.X + (in.W-w)/2, Y: in.Y + (in.H-h)/2, W: w, H: h}
}

// pnWholeWeeks keeps the year that the chart shows, from a Monday to the last
// day. The days before the first record come out empty.
func pnWholeWeeks(days []point) []point {
	if len(days) == 0 {
		return nil
	}
	first := index.MidnightAfter(pnMonday(days[len(days)-1].At), -pnDaysInWeek*(pnHeatWeeks-1))
	missing := daysBetween(first, days[0].At)
	if missing <= 0 {
		return days[-missing:]
	}
	out := make([]point, 0, missing+len(days))
	for i := range missing {
		out = append(out, point{At: index.MidnightAfter(first, i)})
	}
	return append(out, days...)
}

// pnMonday is the first day of the week of a day.
func pnMonday(at time.Time) time.Time {
	return index.MidnightAfter(at, -(int(at.Weekday())+pnDaysInWeek-1)%pnDaysInWeek)
}

// pnHeatCuts splits the days that have a record into five even groups, so one
// extreme day does not flatten the rest.
func pnHeatCuts(days []point) []int64 {
	var totals []int64
	for _, d := range days {
		if d.Total > 0 {
			totals = append(totals, d.Total)
		}
	}
	if len(totals) == 0 {
		return nil
	}
	slices.Sort(totals)
	cuts := make([]int64, len(pnHeat)-1)
	for i := range cuts {
		cuts[i] = totals[(i+1)*len(totals)/len(pnHeat)]
	}
	return cuts
}

func pnHeatLevel(total int64, cuts []int64) int {
	level := 0
	for _, c := range cuts {
		if total >= c {
			level++
		}
	}
	return level
}

// pnHeatTone is a tone of the scale or one between two of them.
func pnHeatTone(level float32) s.Color {
	low := int(max(level, 0))
	return pnHeat[low].Mix(pnHeat[min(low+1, len(pnHeat)-1)], max(level, 0)-float32(low))
}

type monthMark struct {
	week int
	name string
}

// pnMonthMarks names a month under the first week that is mostly in it. A
// name that would run into the next one gives way to it.
func pnMonthMarks(days []point) []monthMark {
	const thursday, apart = 3, 2
	var out []monthMark
	var month time.Month
	for i := thursday; i < len(days); i += pnDaysInWeek {
		at := days[i].At
		if at.Month() == month {
			continue
		}
		month = at.Month()
		if n := len(out); n > 0 && i/pnDaysInWeek-out[n-1].week < apart {
			out = out[:n-1]
		}
		out = append(out, monthMark{week: i / pnDaysInWeek, name: at.Format(Say("1月", "Jan"))})
	}
	return out
}
