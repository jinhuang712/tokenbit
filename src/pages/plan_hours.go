package pages

import (
	"fmt"
	"slices"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/tokenbit/src/index"
)

// The hours of one subscription: a row for each day of the range, the newest
// first, with a block for each hour of the clock and the sums of the day. The
// hour that is read shows its own figures in the place of those sums.

const (
	pnHoursHead   = 44
	pnHoursRow    = 34
	pnHoursFoot   = 34
	pnHoursDate   = 88
	pnHoursColumn = 94 // of each figure; the blocks take what is left
	pnHoursBlock  = 18 // height of a block
	pnHoursApart  = 2
	pnHoursMarks  = 6   // hours from one mark above the blocks to the next
	pnHoursLeast  = .28 // of the tone, in the hours with the least use
	pnHoursAhead  = .4  // of a block that the range does not reach

	usageBucket = 15 * time.Minute // which the usage comes by
)

var planHourColumns = [...]struct {
	icon string
	modelColumn
}{{"token", tokenColumn}, {"request", requestColumn}, {"output", outputColumn}, {"cache", cacheColumn}}

// planHour is what an hour of the clock used. It has no time where the range
// does not reach it, or where the clock skips it.
type planHour struct {
	at  time.Time
	sum index.Summary
}

type planDay struct {
	at    time.Time
	hours [hoursPerDay]planHour
	sum   index.Summary
}

// planDays are the days of a range, the newest first.
func planDays(at span, groups []index.Group) []planDay {
	used := usedByHour(at, groups)
	var days []planDay
	for day := at.lastDay(); !day.Before(index.Midnight(at.from)); day = index.MidnightAfter(day, -1) {
		days = append(days, newPlanDay(day, at, used))
	}
	return days
}

// usedByHour sorts the usage of a range into the hours of the clock. The usage
// may go back further, as that of today does into yesterday. An hour that the
// clock goes through twice is one.
func usedByHour(at span, groups []index.Group) map[time.Time][]index.ModelRow {
	used := map[time.Time][]index.ModelRow{}
	for _, g := range groups {
		if last := g.Last.Local(); last.Add(usageBucket).After(at.from) && last.Before(at.until) {
			hour := clockOn(index.Midnight(last), last.Hour()*minutesPerHour)
			used[hour] = append(used[hour], index.ModelRow{Summary: g.Summary})
		}
	}
	return used
}

// newPlanDay adds up a day and its hours, as far as the range reaches them.
func newPlanDay(day time.Time, at span, used map[time.Time][]index.ModelRow) planDay {
	d := planDay{at: day}
	var all []index.ModelRow
	for i := range d.hours {
		start := clockOn(day, i*minutesPerHour)
		reached := start.Before(at.until) && start.Add(time.Hour).After(at.from)
		if rows := used[start]; start.Hour() == i && (reached || len(rows) > 0) {
			d.hours[i] = planHour{start, sumModels(rows)}
			all = append(all, rows...)
		}
	}
	d.sum = sumModels(all)
	return d
}

// reads is the hour of the day that begins at a time, or -1.
func (d planDay) reads(at time.Time) int {
	return slices.IndexFunc(d.hours[:], func(h planHour) bool { return !at.IsZero() && h.at.Equal(at) })
}

// from is the first hour with a time from one on, forward or back.
func (d planDay) from(hour, by int) time.Time {
	for ; hour >= 0 && hour < len(d.hours); hour += by {
		if at := d.hours[hour].at; !at.IsZero() {
			return at
		}
	}
	return time.Time{}
}

// near is the last hour up to one, or else the first after it.
func (d planDay) near(hour int) time.Time {
	if at := d.from(hour, -1); !at.IsZero() {
		return at
	}
	return d.from(hour, 1)
}

// planHours is the table that is being made.
type planHours struct {
	now  time.Time
	days []planDay
	cuts []int64
	tone s.Color
	hour int // that was read last, which another day begins with
}

func newPlanHours(v *Screen, groups []index.Group) *planHours {
	p := &planHours{
		now: pnNow(v), days: planDays(span{v.From.Local(), v.Until.Local()}, groups),
		tone: subscriptionTone(v.Select.Subscription.One()), hour: hoursPerDay - 1,
	}
	var hours []point
	for _, d := range p.days {
		for _, h := range d.hours {
			hours = append(hours, point{Total: h.sum.Total})
		}
	}
	p.cuts = pnHeatCuts(hours)
	return p
}

// pnPlanHours shows the usage of the range by quarter hour as a row of hours
// for each day.
func pnPlanHours(v *Screen, groups []index.Group) {
	if v.From.IsZero() {
		return
	}
	p := newPlanHours(v, groups)
	ui.Column().Style(s.Width(s.Fill), s.Shrink(0)).Children(func() {
		p.drawHead(v.Total)
		pnSpace(6)
		ui.Box().Style(s.Width(s.Fill), s.Height(1), s.Shrink(0), s.Background(pnRule))
		pnSpace(4)
		ui.Column().Role(ui.RoleGroup).Label(v.about(Say("每小时用量", ": hourly usage"))).
			Description(Say("用左右方向键查看每小时，用上下方向键切换日期", "Read the hours with the left and right arrow keys, and change the day with up and down")).
			FocusGroup(ui.Vertical).Style(s.Width(s.Fill), s.Shrink(0)).Children(func() {
			for _, d := range p.days {
				p.drawDay(d)
			}
		})
		p.drawLegend()
	})
}

// planHourLine is a row of the table: the date, the blocks, and the figures.
func planHourLine(height float32, align s.Attr, date, blocks, figures func()) {
	ui.Row().Style(s.Width(s.Fill), s.Height(height), s.Shrink(0), align).Children(func() {
		ui.Row().Style(s.Width(pnHoursDate), s.Shrink(0)).Children(date)
		ui.Row().Style(s.Grow(1), s.Basis(0), s.MinWidth(0)).Children(blocks)
		ui.Row().Style(s.Shrink(0)).Children(figures)
	})
}

func (p *planHours) drawHead(t stats) {
	planHourLine(pnHoursHead, s.Align(s.End), func() {
		pnText(Say("日期", "Date"), 12, pnMute)
	}, func() {
		ui.Box().Style(s.Width(s.Fill), s.Height(16)).Draw(drawHourMarks)
	}, func() {
		pnMoves.line("plan hours", func() {
			for _, c := range planHourColumns {
				ui.Column().Style(s.Width(pnHoursColumn), s.Shrink(0), s.Align(s.End), s.Gap(2)).Children(func() {
					ui.Row().Style(s.Height(18), s.Align(s.Center), s.Gap(5)).Children(pnColumnName(c.icon, c.name.String()))
					pnDigitsText(pnFigureText(t, c.sum(t)), 16, pnInk, s.Medium)
				})
			}
		})
	})
}

// hourPitch is how far the blocks of two hours are apart in a row that wide.
func hourPitch(width float32) float32 { return (width + pnHoursApart) / hoursPerDay }

func drawHourMarks(p *ui.Painter, r ui.Rect) {
	for hour := 0; hour <= hoursPerDay; hour += pnHoursMarks {
		label := pnPlotLabel(p, fmt.Sprintf("%02d", hour))
		x := float32(hour)*hourPitch(r.W) - pnHoursApart/2. - label.Width/2
		p.Text(label, r.X+min(max(x, 0), r.W-label.Width), r.Y+(r.H-label.Height)/2, pnMute)
	}
}

func (p *planHours) drawDay(d planDay) {
	hour := ui.NewMemo(func() int { return d.reads(heatDay.Get()) })
	row := pnRowGround(func() {
		planHourLine(pnHoursRow, s.Align(s.Center), func() {
			ui.Dynamic(func() { p.drawDate(d, hour.Get()) })
		}, func() {
			p.drawBlocks(d, hour)
		}, func() {
			ui.Dynamic(func() { drawHourFigures(d, hour.Get()) })
		})
	})
	row.Role(ui.RoleGroup).Label(joinWords(p.names(d))).Value(func() string { return planHourText(d, hour.Get()) })
	row.FocusBind(pnReader.focus, d.at).OnKey(func(ev ui.KeyEvent) bool {
		by := map[ui.Key]int{ui.KeyLeft: -1, ui.KeyRight: 1}[ev.Key]
		if by == 0 || ev.Mods != 0 {
			return false
		}
		if at := d.from(hour.Peek()+by, by); !at.IsZero() {
			p.read(at)
		}
		return true
	})
	ui.Watch(row.FocusVisible, func(on, was bool) {
		switch read := hour.Peek() >= 0; {
		case on && !read:
			p.read(d.near(p.hour))
		case was && !on && read: // the keyboard went on
			p.read(time.Time{})
		}
	})
}

// read tells of an hour, or of the whole days for none. It goes by heatDay,
// which the page keeps when new figures come under a pointer that rests.
func (p *planHours) read(at time.Time) {
	if !at.IsZero() {
		p.hour = at.Hour()
	}
	heatDay.Set(at)
}

// names are the date and the weekday. Today needs neither.
func (p *planHours) names(d planDay) (day, weekday string) {
	if pnSameDay(d.at, p.now) {
		return Say("今天", "Today"), ""
	}
	return d.at.Format(dayLayout()), pnWeekdayName(d.at)
}

// drawDate names the day, and the hour that is read instead of the weekday.
func (p *planHours) drawDate(d planDay, hour int) {
	name, more := p.names(d)
	ink := pnMute
	if hour >= 0 {
		more, ink = d.hours[hour].at.Format("15:04"), pnInk
	}
	ui.Row().Style(s.Align(s.Baseline), s.Gap(6)).Children(func() {
		pnDigitsText(name, 13, pnSub, s.Regular)
		if more != "" {
			pnDigitsText(more, 12, ink, s.Regular)
		}
	})
}

func (p *planHours) drawBlocks(d planDay, hour *ui.Memo[int]) {
	blocks := ui.Box().Style(s.Width(s.Fill), s.Height(pnHoursRow))
	blocks.Draw(func(pt *ui.Painter, r ui.Rect) {
		pitch := hourPitch(r.W)
		box := ui.Rect{Y: r.Y + (r.H-pnHoursBlock)/2, W: pitch - pnHoursApart, H: pnHoursBlock}
		for i, h := range d.hours {
			box.X = r.X + float32(i)*pitch
			pt.Fill(box, p.shade(h), pnHeatRound)
			if i == hour.Peek() {
				pt.Border(centred(box, box.W+pnHeatLift, box.H+pnHeatLift), pnBright.Alpha(.85), 1, pnHeatRound+1)
			}
		}
	})
	blocks.OnPointerMove(func(x, _ float32) {
		i := int(x / hourPitch(blocks.LayoutBounds().W))
		p.read(d.hours[min(max(i, 0), hoursPerDay-1)].at)
	})
	blocks.OnHover(func(in bool) {
		if !in {
			p.read(time.Time{})
		}
	})
	ui.Watch(hour.Get, func(int, int) { blocks.Repaint() })
}

// shade is the tone of an hour. One without a record is not lit, and one that
// the range does not reach hardly shows.
func (p *planHours) shade(h planHour) s.Color {
	switch {
	case h.at.IsZero():
		return pnOff.Alpha(pnHoursAhead)
	case h.sum.Count == 0:
		return pnOff
	}
	return p.level(pnHeatLevel(h.sum.Total, p.cuts))
}

func (p *planHours) level(level int) s.Color {
	return pnOff.Mix(p.tone, pnHoursLeast+(1-pnHoursLeast)*float32(level)/float32(len(pnHeat)-1))
}

// drawHourFigures are those of the hour that is read, or else of the day.
func drawHourFigures(d planDay, hour int) {
	t := asStats(d.sum)
	if hour >= 0 {
		t = asStats(d.hours[hour].sum)
	}
	ui.Row().Children(func() {
		for _, c := range planHourColumns {
			ink, weight := pnMute, s.Regular
			if hour >= 0 || c.key == tokenColumn.key {
				ink, weight = pnInk, s.Medium
			}
			ui.Row().Style(s.Width(pnHoursColumn), s.Shrink(0), s.Justify(s.End)).Children(func() {
				pnDigitsText(pnFigureText(t, c.sum(t)), 13, ink, weight)
			})
		}
	})
}

// planHourText is what a row shows in words.
func planHourText(d planDay, hour int) string {
	t, lead := asStats(d.sum), ""
	if hour >= 0 {
		t, lead = asStats(d.hours[hour].sum), d.hours[hour].at.Format("15:04")
	}
	if t.Requests == 0 {
		return joinWords(lead, Say("没有记录", "No records"))
	}
	said := []string{lead}
	for _, c := range planHourColumns {
		said = append(said, c.name.String()+" "+c.sum(t))
	}
	return joinWords(said...)
}

func (p *planHours) drawLegend() {
	mark := func(tone s.Color) {
		ui.Box().Style(s.Width(legendMark), s.Height(legendMark), s.Shrink(0), s.Radius(1), s.Background(tone))
	}
	ui.Row().Style(s.Width(s.Fill), s.Height(pnHoursFoot), s.Shrink(0), s.Align(s.Center), s.Gap(3), s.Padding(0, 0, 0, pnHoursDate)).Children(func() {
		pnText(Say("少", "Low"), 11, pnMute)
		pnSpaceAside(2)
		for level := range pnHeat {
			mark(p.level(level))
		}
		pnSpaceAside(2)
		pnText(Say("多", "High"), 11, pnMute)
		pnSpaceAside(12)
		mark(pnOff)
		pnSpaceAside(1)
		pnText(Say("没有记录", "No records"), 11, pnMute)
	})
}
