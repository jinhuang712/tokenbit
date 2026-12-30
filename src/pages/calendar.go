package pages

import (
	"fmt"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/tokenbit/src/index"
)

// The panel that moves one end of the range: the days of a month in the
// colours of the activity, and the half hours of a day.

const (
	pnMonthWeeks  = 6
	pnCellWide    = 26
	pnCellTall    = 24
	pnCellPitchX  = 32
	pnCellPitchY  = 29
	pnMonthWide   = pnDaysInWeek*pnCellPitchX - pnCellPitchX + pnCellWide
	pnMonthHead   = 52 // the name of the month and the weekdays
	pnMonthTall   = pnMonthWeeks*pnCellPitchY - pnCellPitchY + pnCellTall
	pnClockWide   = 58
	pnClockTall   = 24
	pnClockAside  = 10 // for the scroll bar
	pnClocksAbove = 2  // half hours above the picked one
	pnHalfHour    = 30
	pnOutline     = 2.5 // from the days to the line around them
	pnEndIcon     = 14  // of the tabs and of the total
)

func pnEndPanel(v *Screen, nav func(Selection), end rangeEnd) {
	ago := pnTime.ago.Get()
	ui.Column().Style(s.Width(pnMonthWide+2*pnPanelPad+1+pnClockWide), s.Gap(14)).Children(func() {
		pnEndTabs(v, nav, end)
		if ago {
			r, at, now := v.at().timeRange, v.span(), pnNow(v)
			pnCount(pnTime.back, countWords{after: Say("前", "ago")}, func(n int64, unit string) (timeRange, bool) {
				return r.setBack(at, end, n*backSeconds[unit], now)
			}, func(r timeRange) { pnTime.show(v, nav, r) })
		} else {
			ui.Row().Style(s.Width(s.Fill), s.Gap(pnPanelPad)).Children(func() {
				ui.Dynamic(func() { newMonthView(v, end, pnTime.month.Get()).draw(v, nav) })
				ui.Box().Style(s.Width(1), s.Height(s.Fill), s.Background(pnPanelPick))
				pnClocks(v, nav, end)
			})
		}
		pnEndFoot(v, end)
	})
}

// pnEndTabs are the ways to set an end. Only the later one can be now.
func pnEndTabs(v *Screen, nav func(Selection), end rangeEnd) {
	look := map[bool]tabLook{
		true: {s.TextColor(pnInk), s.Background(pnMarkInk)},
		false: {pnTouchInk(pnMute, pnSub, pnInk), s.Of(
			s.Background(pnPanel), s.GroupHover(s.Background(pnPanelPick), pnLitAtOnce), s.GroupPressed(s.Background(pnIcon), pnLitAtOnce), pnFadesAway,
		)},
	}
	ago := pnTime.ago.Get()
	ui.Row().Style(s.Width(s.Fill), s.Gap(22)).Children(func() {
		look[!ago].draw("calendar", Say("具体时间", "Date and time"), func() { pnTime.ago.Set(false) })
		look[ago].draw("history", Say("相对时间", "Time ago"), func() { pnTime.ago.Set(true) })
		if end == rangeUntil {
			look[false].draw("latest", Say("现在", "Now"), func() {
				r := v.span().custom(pnNow(v))
				r.Until = 0
				pnTime.leave(v, nav, r)
			})
		}
	})
}

type tabLook struct{ ink, line s.Attr }

func (l tabLook) draw(icon, name string, tap func()) {
	pnTap(ui.Column().Group().Label(name), tap).Style(s.Gap(6)).Children(func() {
		ui.Row().Style(s.Align(s.Center), s.Gap(6)).Children(func() {
			svgIcon("ui/"+icon, pnEndIcon, pnMute).Style(l.ink)
			pnBold(name, 13, pnMute, true).Style(s.NoWrap(true), l.ink)
		})
		ui.Box().Style(s.Width(s.Fill), s.Height(1.5), l.line)
	})
}

// pnEndFoot repeats the end that is being set, and what the range comes to.
func pnEndFoot(v *Screen, end rangeEnd) {
	r := v.at().timeRange
	at := v.span()
	name, text := Say("开始时间", "From"), at.from.Format(minuteLayout())
	if end == rangeUntil {
		name, text = Say("结束时间", "Until"), Say("现在", "Now")
		switch {
		case r.running():
		case at.clock(end) == minutesPerDay:
			text = at.lastDay().Format(dayLayout()) + Say(" 24:00", ", 24:00")
		default:
			text = at.until.Format(minuteLayout())
		}
	}
	ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
		pnText(name, 12, pnMute)
		pnDigitsText(text, 13, pnInk, s.Regular)
		ui.Spacer()
		total, known := v.used(at)
		if !known && v.Going == nil {
			total, known = v.Total.Token, true
		}
		if known {
			glyph("token", pnEndIcon, pnIcon)
			pnDigitsText(pnTotal(total), 13, pnInk, s.Medium)
		}
	})
}

// ---- the month ----

// monthView is a month of days around the one that is set.
type monthView struct {
	end        rangeEnd
	at         span
	month, now time.Time
	oldest     time.Time // the first day on record
	first      time.Time // the Monday that the month begins after
	used       map[time.Time]int64
	cuts       []int64
}

func newMonthView(v *Screen, end rangeEnd, offset int) monthView {
	m := monthView{end: end, at: v.span(), now: pnNow(v), used: map[time.Time]int64{}, cuts: pnHeatCuts(pnWholeWeeks(v.Days))}
	day := m.at.day(end)
	m.month = time.Date(day.Year(), day.Month()+time.Month(offset), 1, 0, 0, 0, 0, day.Location())
	m.first = pnMonday(m.month)
	for _, d := range v.Days {
		m.used[d.At] = d.Total
	}
	m.oldest = index.Midnight(m.now)
	if len(v.Days) > 0 {
		m.oldest = v.Days[0].At
	}
	return m
}

func (m monthView) draw(v *Screen, nav func(Selection)) {
	ui.Column().Style(s.Width(pnMonthWide), s.Shrink(0), s.Gap(6)).Children(func() {
		m.drawName()
		ui.Row().Style(s.Width(s.Fill), s.Gap(pnCellPitchX-pnCellWide)).Children(func() {
			for i := range pnDaysInWeek {
				ui.Row().Style(s.Width(pnCellWide), s.Height(18), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
					pnText(pnWeekday(index.MidnightAfter(m.first, i)), 11, pnMute)
				})
			}
		})
		ui.Column().Style(s.Width(pnMonthWide), s.Height(pnMonthTall), s.Gap(pnCellPitchY-pnCellTall)).DrawOver(m.drawOutline).Children(func() {
			for week := range pnMonthWeeks {
				ui.Row().Style(s.Width(s.Fill), s.Gap(pnCellPitchX-pnCellWide)).Children(func() {
					for i := range pnDaysInWeek {
						m.drawDay(index.MidnightAfter(m.first, week*pnDaysInWeek+i), func(day time.Time) {
							r := v.at().setDay(m.at, m.end, day, m.now)
							pnTime.month.Set(0)
							pnTime.toClock(r.at(m.now).clock(m.end))
							pnTime.show(v, nav, r)
						})
					}
				})
			}
		})
	})
}

func (m monthView) drawName() {
	name := m.month.Format(Say("1 月", "January"))
	if m.month.Year() != m.now.Year() {
		name = m.month.Format(Say("2006 年 1 月", "January 2006"))
	}
	turn := func(leads bool, by int) func() {
		if !leads {
			return nil
		}
		return func() { pnTime.month.Set(pnTime.month.Peek() + by) }
	}
	ui.Row().Style(s.Width(s.Fill), s.Height(22), s.Align(s.Center)).Children(func() {
		pnStep("chevron-left", Say("上个月", "Previous month"), turn(m.month.After(m.oldest), -1))
		ui.Spacer()
		pnBold(name, 13, pnInk, true)
		ui.Spacer()
		pnStep("chevron-right", Say("下个月", "Next month"), turn(m.month.AddDate(0, 1, 0).Before(m.now), 1))
	})
}

func (m monthView) drawDay(day time.Time, pick func(time.Time)) {
	inside := day.Month() == m.month.Month()
	look := s.Of(s.Width(pnCellWide), s.Height(pnCellTall), s.Align(s.Center), s.Justify(s.Center), s.Radius(2.4))
	label := func(ink s.Color, weight s.Weight) func() {
		return func() { pnDigitsText(fmt.Sprint(day.Day()), 12, ink, weight) }
	}
	if day.After(m.now) || day.Before(m.oldest) {
		ui.Row().Style(look).Children(label(pnOld.Alpha(.6), s.Regular))
		return
	}
	ink, weight, used := pnMute, s.Regular, m.used[day]
	if inside && used > 0 {
		level := pnHeatLevel(used, m.cuts)
		look = s.Of(look, s.Background(pnHeat[level]))
		if ink = pnInk; level >= pnHeatDarkInk {
			ink = pnTrack
		}
	}
	if !day.Before(index.Midnight(m.at.from)) && day.Before(m.at.until) {
		weight = s.Semibold
	}
	about := day.Format(dayLayout()) + Say(" 没有记录", ": no records")
	if used > 0 {
		about = day.Format(dayLayout()) + Say(" ", ": ") + pnTotal(used)
	}
	outline := func(width float32, ink s.Color) s.Attr { return s.Of(s.BorderWidth(width), s.BorderColor(ink)) } // over the colour of its use
	pnTap(ui.Row().Label(about), func() { pick(day) }).Style(look, s.Hover(outline(1, pnMarkInk)), s.Pressed(outline(2, pnBright))).Children(label(ink, weight))
}

// pnHeatDarkInk is the first level that is too light for light figures.
const pnHeatDarkInk = 3

// drawOutline draws one line around the days of the range, as around lines of
// marked text.
func (m monthView) drawOutline(p *ui.Painter, r ui.Rect) {
	from, to := daysBetween(m.first, index.Midnight(m.at.from)), daysBetween(m.first, m.at.lastDay())
	from, to = max(from, 0), min(to, pnMonthWeeks*pnDaysInWeek-1)
	if from > to {
		return
	}
	left := func(i int) float32 { return r.X + float32(i%pnDaysInWeek)*pnCellPitchX - pnOutline }
	right := func(i int) float32 { return r.X + float32(i%pnDaysInWeek)*pnCellPitchX + pnCellWide + pnOutline }
	top := func(i int) float32 { return r.Y + float32(i/pnDaysInWeek)*pnCellPitchY - pnOutline }
	foot := func(i int) float32 { return top(i) + pnCellPitchY }
	first, last := from/pnDaysInWeek, to/pnDaysInWeek
	x0, x1 := left(0), right(pnDaysInWeek-1)
	var line ui.Path
	switch {
	case first == last:
		roundPath(&line, []ui.Point{{X: left(from), Y: top(from)}, {X: right(to), Y: top(from)}, {X: right(to), Y: foot(from)}, {X: left(from), Y: foot(from)}})
	case last == first+1 && right(to) < left(from):
		roundPath(&line, []ui.Point{{X: left(from), Y: top(from)}, {X: x1, Y: top(from)}, {X: x1, Y: foot(from)}, {X: left(from), Y: foot(from)}})
		roundPath(&line, []ui.Point{{X: x0, Y: top(to)}, {X: right(to), Y: top(to)}, {X: right(to), Y: foot(to)}, {X: x0, Y: foot(to)}})
	default:
		roundPath(&line, []ui.Point{
			{X: left(from), Y: top(from)}, {X: x1, Y: top(from)}, {X: x1, Y: top(to)}, {X: right(to), Y: top(to)},
			{X: right(to), Y: foot(to)}, {X: x0, Y: foot(to)}, {X: x0, Y: foot(from)}, {X: left(from), Y: foot(from)},
		})
	}
	p.StrokePath(&line, 1.2, pnBright)
}

// roundPath joins the corners to a closed line with small rounds. A corner
// that the line does not turn at is left out.
func roundPath(line *ui.Path, corners []ui.Point) {
	const round = 2.4
	var turns []ui.Point
	for i, at := range corners {
		if at != corners[(i+1)%len(corners)] {
			turns = append(turns, at)
		}
	}
	toward := func(a, b ui.Point) ui.Point {
		dx, dy := b.X-a.X, b.Y-a.Y
		length := max(dx, -dx) + max(dy, -dy) // the sides are level or upright
		return ui.Point{X: a.X + dx/length*round, Y: a.Y + dy/length*round}
	}
	for i, at := range turns {
		before, after := turns[(i+len(turns)-1)%len(turns)], turns[(i+1)%len(turns)]
		in, out := toward(at, before), toward(at, after)
		if i == 0 {
			line.MoveTo(in.X, in.Y)
		} else {
			line.LineTo(in.X, in.Y)
		}
		line.QuadTo(at.X, at.Y, out.X, out.Y)
	}
	line.Close()
}

// ---- the half hours ----

// toClock scrolls the half hours to a time.
func (t *timePicker) toClock(minutes int) {
	t.clocks = ui.NewScrollState()
	t.clocks.ScrollTo(0, float32(max(0, minutes/pnHalfHour-pnClocksAbove)*pnClockTall))
}

// clockRow is a half hour that an end can move to, or the time it is at.
type clockRow struct {
	name string
	on   bool
	to   timeRange
	open bool // it does not lead past the other end
}

// clockRows are the half hours of the day that an end is in, up to now.
func clockRows(r timeRange, at span, end rangeEnd, now time.Time) []clockRow {
	var out []clockRow
	day, picked, first := at.day(end), at.clock(end), 0
	if end == rangeUntil {
		first = pnHalfHour
		if r.running() {
			picked = -1
		}
	}
	for minutes := first; minutes < first+minutesPerDay; minutes += pnHalfHour {
		moment := clockOn(day, minutes)
		if !moment.Before(now) {
			if end == rangeUntil {
				out = append(out, clockRow{Say("现在", "Now"), r.running(), r.setClock(at, end, now, now), true})
			}
			break
		}
		open := moment.Before(at.until)
		if end == rangeUntil {
			open = at.from.Before(moment)
		}
		name := fmt.Sprintf("%02d:%02d", minutes/minutesPerHour, minutes%minutesPerHour)
		out = append(out, clockRow{name, minutes == picked, r.setClock(at, end, moment, now), open})
	}
	return out
}

func pnClocks(v *Screen, nav func(Selection), end rangeEnd) {
	rows := clockRows(v.at().timeRange, v.span(), end, pnNow(v))
	ui.ScrollView().TrackScroll(pnTime.clocks).Style(s.Width(pnClockWide), s.Height(pnMonthTall+pnMonthHead)).Children(func() {
		ui.Column().Style(s.Width(pnClockWide - pnClockAside)).Children(func() {
			for _, row := range rows {
				row.draw(func() { pnTime.show(v, nav, row.to) })
			}
		})
	})
}

func (c clockRow) draw(tap func()) {
	look := s.Of(s.Width(s.Fill), s.Height(pnClockTall), s.Shrink(0), s.Align(s.Center), s.Justify(s.Center), s.Radius(2.4))
	switch {
	case c.on:
		ui.Row().Style(look, s.Background(pnMarkInk)).Children(func() { pnDigitsText(c.name, 12, pnTrack, s.Semibold) })
	case !c.open:
		ui.Row().Style(look).Children(func() { pnDigitsText(c.name, 12, pnOld.Alpha(.6), s.Regular) })
	default:
		pnTap(ui.Row().Label(c.name), tap).Style(look, pnTouch(pnPanelPick)).Children(func() { pnDigitsText(c.name, 12, pnSub, s.Regular) })
	}
}
