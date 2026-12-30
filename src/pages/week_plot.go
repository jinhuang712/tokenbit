package pages

import (
	"fmt"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/tokenbit/src/index"
)

var pnWeekGrey = s.Hex("#7f8ca0") // the line of the week before

// weekPlot draws the days of a week as blocks under a line, and the week
// before as a grey line over all seven days.
type weekPlot struct {
	week weekDays
	open bool // the last day is still filling
	dailyPlot
	earlier []*move // the days of the week before
}

func (d weekPlot) show() {
	d.dailyPlot = dailyPlot{days: d.week.days, height: pnWeekPlot, tones: d.week.tones(), blockAlpha: pnWeekBlocks, split: func(i int) []int64 { return d.week.kinds[i] }}
	d.top, d.tick = pnCeil(d.week.top())
	d.rise = pnMoves.row("day ", d.heights())
	d.earlier = pnMoves.row("before ", d.beforeHeights())
	first := d.days[0].At
	ui.ZStack().Style(s.Width(s.Fill), s.Height(pnWeekPlot+pnPlotFoot)).Children(func() {
		ui.Box().Style(s.Width(s.Fill), s.Height(s.Fill)).Label(Say("每日估值与前一周的对比", "Daily value beside the week before")).
			Draw(func(p *ui.Painter, r ui.Rect) { d.in(r).draw(p) })
		pnDayStrips(pnDaysInWeek, pnWeekPlot, func(i int, strip ui.Element) {
			strip.Draw(func(p *ui.Painter, r ui.Rect) {
				if p.Hovered() {
					d.in(pnStripFrame(r, i, pnDaysInWeek)).drawPointed(p, i)
				}
			})
			weekDayTip(d.week, first, i).inspect(strip, index.MidnightAfter(first, i), pnTipAside(i, pnDaysInWeek))
		})
	})
}

func (d weekPlot) in(r ui.Rect) weekPlot {
	d.dayScale = scaleDays(r, pnDaysInWeek, d.height)
	return d
}

func (d weekPlot) draw(p *ui.Painter) {
	d.now = nowAll(p, d.rise)
	for v := d.tick; v <= d.top && v <= 2*d.tick; v += d.tick {
		label := pnPlotLabel(p, pnAxisUSD(int64(v)))
		p.Text(label, d.box.X-pnAxisRoom, d.y(int64(v))-label.Height/2, pnMute)
	}
	for i := range pnDaysInWeek {
		d.drawWeekday(p, i, pnMute)
	}
	var run []int
	var x, y []float32
	for i := range d.days {
		run, x, y = append(run, i), append(x, d.x(i)), append(y, d.reach(i))
	}
	curve := newSmooth(x, y)
	d.drawBlocks(p, run, curve)
	foot := d.box.Y + d.box.H
	p.Line(d.x(0)-pnBlock/2, foot, d.x(pnDaysInWeek-1)+pnBlock/2, foot, 1, pnRule)
	before := d.beforeLine(nowAll(p, d.earlier))
	p.StrokePath(&before, 4.5, pnBase.Alpha(.55)) // keeps it apart from the blocks
	p.StrokePath(&before, 1.5, pnWeekGrey)
	var line ui.Path
	curve.addTo(&line)
	p.StrokePath(&line, pnWeekLine, pnBright)
	d.drawEnd(p)
}

func (d weekPlot) beforeHeights() []float32 {
	var heights []float32
	for _, day := range d.week.before {
		heights = append(heights, float32(float64(day.total)/d.top))
	}
	return heights
}

func (d weekPlot) beforeLine(heights []float32) ui.Path {
	var x, y []float32
	for i, height := range heights {
		x, y = append(x, d.x(i)), append(y, d.box.Y+d.box.H*(1-height))
	}
	var path ui.Path
	newSmooth(x, y).addTo(&path)
	return path
}

// drawEnd rings the day that is still filling, and marks a first day that no
// line leads to.
func (d weekPlot) drawEnd(p *ui.Painter) {
	last := len(d.days) - 1
	x, y := d.x(last), d.reach(last)
	switch {
	case d.open:
		pnDot(p, x, y, 3.7, pnBright)
		pnDot(p, x, y, 2.3, pnBase)
	case last == 0:
		pnDot(p, x, y, pnLoneDot, pnBright)
	}
}

func (d weekPlot) drawWeekday(p *ui.Painter, day int, c s.Color) {
	label := pnPlotLabel(p, pnWeekdayName(index.MidnightAfter(d.days[0].At, day)))
	left := d.x(day) - label.Width/2
	switch day {
	case 0:
		left = d.x(0) - pnBlock/2
	case pnDaysInWeek - 1:
		left = d.x(day) + pnBlock/2 - label.Width
	}
	top := d.box.Y + d.box.H + 9
	p.Fill(ui.Rect{X: left, Y: top, W: label.Width, H: label.Height}, pnBase, 0)
	p.Text(label, left, top, c)
}

func (d weekPlot) drawPointed(p *ui.Painter, day int) {
	x := d.x(day)
	p.Line(x, d.box.Y, x, d.box.Y+d.box.H, 1, pnIconLit.Alpha(.45))
	dot := func(cents int64, tone s.Color) {
		pnDot(p, x, d.y(cents), pnPointDot+1.5, pnBase)
		pnDot(p, x, d.y(cents), pnPointDot, tone)
	}
	dot(d.week.before[day].total, pnWeekGrey)
	if day < len(d.days) {
		dot(d.days[day].Total, pnBright)
	}
	d.drawWeekday(p, day, pnInk)
}

// pnAxisUSD writes a label of the axis, with cents where the scale needs them.
func pnAxisUSD(cents int64) string {
	if cents%centsPerUSD == 0 {
		return "$" + pnComma(cents/centsPerUSD)
	}
	return fmt.Sprintf("$%.2f", float64(cents)/centsPerUSD)
}
