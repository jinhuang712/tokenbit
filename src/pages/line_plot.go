package pages

import (
	"cmp"
	"math"
	"slices"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const (
	pnLineWidth = 1.7
	pnPointDot  = 3
)

// dayLine is one figure on each day that has it.
type dayLine struct {
	name   string
	tone   s.Color
	points []dayPoint
}

type dayPoint struct {
	day   int // of the chart
	value float64
}

func (l dayLine) at(day int) (float64, bool) {
	i, ok := slices.BinarySearchFunc(l.points, day, func(p dayPoint, day int) int { return cmp.Compare(p.day, day) })
	if !ok {
		return 0, false
	}
	return l.points[i].value, true
}

// lineScale is the top of a chart and the step between its labels.
func lineScale(lines []dayLine) (top, tick float64) {
	for _, l := range lines {
		for _, p := range l.points {
			top = max(top, p.value)
		}
	}
	top = max(top, 1)
	unit := math.Pow(10, math.Floor(math.Log10(top)))
	for _, step := range []float64{.2, .5, 1, 2, 5} {
		if tick = unit * step; top/tick < 3.5 {
			break
		}
	}
	return top * 1.04, tick
}

// linePlot joins consecutive observations only. A missing speed has no value.
type linePlot struct {
	dayScale

	line      timeline
	lines     []dayLine
	label     func(float64) string
	about     string    // the chart in words
	drawing   string    // the lines are drawn anew when it is another one
	brush     *dayBrush // nil where no days can be picked
	top, tick float64
	drawn     *move     // how far the lines have come
	head      *move     // the top on its way
	heights   [][]*move // the points of each line on their way
}

// show lays the chart out, with the figures of each day for the pointer.
func (d linePlot) show(tip func(day int) chartTip) {
	d.top, d.tick = lineScale(d.lines)
	d.drawn = pnMoves.beat("lines", d.drawing, 0).over(pnDrawTime)
	d.head, d.heights = pnMoves.to("top "+d.drawing, float32(d.top), float32(d.top)), d.moving()
	ui.ZStack().Style(s.Width(s.Fill), s.Height(pnModelPlot+pnPlotFoot)).Children(func() {
		if d.brush != nil {
			d.brush.ground(pnModelPlot)
		}
		ui.Box().Style(s.Width(s.Fill), s.Height(s.Fill)).Label(d.about).
			Draw(func(p *ui.Painter, r ui.Rect) { d.now(p).in(r).draw(p) })
		pnDayStrips(len(d.line.starts), pnModelPlot, func(i int, strip ui.Element) {
			if i <= d.line.last() {
				d.point(strip, i)
				tip(i).inspect(strip, d.line.starts[i], pnTipAside(i, len(d.line.starts)))
				chartEnter(strip, d.brush, i)
			}
		})
	})
}

// point has a strip mark its day under the pointer, and lets it be picked.
func (d linePlot) point(strip ui.Element, day int) {
	strip.Draw(func(p *ui.Painter, r ui.Rect) {
		if p.Hovered() {
			d.now(p).in(pnStripFrame(r, day, len(d.line.starts))).drawPointed(p, day)
		}
	})
	if d.brush != nil {
		d.brush.on(strip, day)
	}
}

// moving has each point go from what it was to what it is.
func (d linePlot) moving() [][]*move {
	out := make([][]*move, len(d.lines))
	for i, line := range d.lines {
		keys := d.line.keys("point " + line.name)
		for _, point := range line.points {
			value := float32(point.value)
			out[i] = append(out[i], pnMoves.to(keys[point.day], value, value))
		}
	}
	return out
}

// now is the chart as it is in this frame.
func (d linePlot) now(p *ui.Painter) linePlot {
	d.top, d.lines = float64(d.head.now(p)), slices.Clone(d.lines)
	for i, row := range d.heights {
		d.lines[i].points = slices.Clone(d.lines[i].points)
		for j, height := range nowAll(p, row) {
			d.lines[i].points[j].value = float64(height)
		}
	}
	return d
}

func (d linePlot) in(r ui.Rect) linePlot {
	d.dayScale = scaleDays(r, len(d.line.starts), pnModelPlot)
	return d
}

func (d linePlot) y(value float64) float32 {
	return d.box.Y + d.box.H*(1-float32(value/d.top))
}

func (d linePlot) draw(p *ui.Painter) {
	for v := d.tick; v <= d.top; v += d.tick {
		label := pnPlotLabel(p, d.label(v))
		p.Text(label, d.box.X-pnAxisRoom, d.y(v)-label.Height/2, pnMute)
	}
	for _, i := range d.ticks(d.line) {
		label := pnPlotLabel(p, d.line.mark(i))
		p.Text(label, d.labelLeft(i, label.Width), d.box.Y+d.box.H+9, pnMute)
	}
	foot := d.box.Y + d.box.H
	right := d.box.X + d.box.W - pnBlock/2
	p.Line(d.box.X+pnBlock/2, foot, right, foot, 1, pnRule)
	if d.line.litFrom > 0 {
		p.Line(d.dawn(d.line), foot, right, foot, 1, pnIcon)
	}
	shown := d.box
	shown.X, shown.Y = shown.X-pnBlock, shown.Y-pnPlotFoot
	shown.W, shown.H = (shown.W+2*pnBlock)*d.drawn.now(p), shown.H+2*pnPlotFoot
	p.Clip(shown, 0, func() {
		d.lit(p, d.line, func(strength float32) {
			for _, line := range d.lines {
				line.tone = line.tone.Alpha(strength)
				d.drawLine(p, line)
			}
		})
	})
}

// continuous takes one unbroken stretch from the start of the series.
func continuous(points []dayPoint) (run, rest []dayPoint) {
	for i := 1; i < len(points); i++ {
		if points[i].day != points[i-1].day+1 {
			return points[:i], points[i:]
		}
	}
	return points, nil
}

func (d linePlot) drawLine(p *ui.Painter, line dayLine) {
	for left := line.points; len(left) > 0; {
		run, rest := continuous(left)
		left = rest
		if len(run) == 1 {
			pnDot(p, d.x(float32(run[0].day)), d.y(run[0].value), pnLoneDot, line.tone)
			continue
		}
		x, y := make([]float32, len(run)), make([]float32, len(run))
		for i, point := range run {
			x[i], y[i] = d.x(float32(point.day)), d.y(point.value)
		}
		var path ui.Path
		newSmooth(x, y).addTo(&path)
		p.StrokePath(&path, pnLineWidth, line.tone)
	}
}

// drawPointed marks the day under the pointer: its figures and its label.
func (d linePlot) drawPointed(p *ui.Painter, day int) {
	x := d.x(float32(day))
	p.Line(x, d.box.Y, x, d.box.Y+d.box.H, 1, pnIconLit.Alpha(.45))
	for _, line := range d.lines {
		if value, ok := line.at(day); ok {
			pnDot(p, x, d.y(value), pnPointDot+1.5, pnBase)
			pnDot(p, x, d.y(value), pnPointDot, line.tone)
		}
	}
	label := pnPlotLabel(p, d.line.mark(day))
	left, top := d.labelLeft(day, label.Width), d.box.Y+d.box.H+9
	p.Fill(ui.Rect{X: left - pnBlock, Y: top, W: label.Width + 2*pnBlock, H: label.Height}, pnBase, 0)
	p.Text(label, left, top, pnInk)
}
