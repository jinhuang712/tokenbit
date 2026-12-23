package pages

import (
	"cmp"
	"math"
	"slices"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const (
	pnLineWidth = 1.7
	pnGapFade   = .2  // what is left of a line over days without use
	pnFadeFrom  = .3  // of a day, from the last figure
	pnFadeTo    = .95 // of a day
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

// linePlot draws a figure of several things day by day. A line runs on over
// days without one, and fades there: its height between them is not known.
type linePlot struct {
	dayScale

	days      []time.Time
	lines     []dayLine
	label     func(float64) string
	about     string    // the chart in words
	lit       litDays   // the zero value marks none
	brush     *dayBrush // nil where no days can be picked
	top, tick float64
	drawn     *move     // how far the lines have come
	head      *move     // the top on its way
	heights   [][]*move // the points of each line on their way
}

// show lays the chart out, with the figures of each day for the pointer.
func (d linePlot) show(tip func(day int) chartTip) {
	d.top, d.tick = lineScale(d.lines)
	d.drawn, d.head, d.heights = pnMoves.to("lines", 0, 1).over(pnDrawTime), pnMoves.to("top", float32(d.top), float32(d.top)), d.moving()
	ui.ZStack().Style(s.Width(s.Fill), s.Height(pnModelPlot+pnPlotFoot)).Children(func() {
		if d.brush != nil {
			d.brush.ground(pnModelPlot)
		}
		ui.Box().Style(s.Width(s.Fill), s.Height(s.Fill)).Label(d.about).
			Draw(func(p *ui.Painter, r ui.Rect) { d.now(p).in(r).draw(p) })
		pnDayStrips(len(d.days), pnModelPlot, func(i int, strip ui.Element) {
			strip.Draw(func(p *ui.Painter, r ui.Rect) {
				if p.Hovered() {
					d.now(p).in(pnStripFrame(r, i, len(d.days))).drawPointed(p, i)
				}
			})
			tip(i).over(strip)
			if d.brush != nil {
				d.brush.on(strip, i)
			}
		})
	})
}

// moving has each point go from what it was to what it is.
func (d linePlot) moving() [][]*move {
	out := make([][]*move, len(d.lines))
	for i, line := range d.lines {
		for _, point := range line.points {
			value := float32(point.value)
			out[i] = append(out[i], pnMoves.to("point "+line.name+d.days[point.day].Format(time.DateOnly), value, value))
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
	d.dayScale = scaleDays(r, len(d.days), pnModelPlot)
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
	for _, i := range d.dates(len(d.days)) {
		d.drawDate(p, i, pnMute)
	}
	foot, last := d.box.Y+d.box.H, float32(len(d.days)-1)
	p.Line(d.x(0), foot, d.x(last), foot, 1, pnRule)
	if d.lit.to > 0 {
		p.Line(d.x(max(0, float32(d.lit.from)-.5)), foot, d.x(min(last, float32(d.lit.to)-.5)), foot, 1, pnIcon)
	}
	shown := d.box
	shown.X, shown.Y = shown.X-pnBlock, shown.Y-pnPlotFoot
	shown.W, shown.H = (shown.W+2*pnBlock)*d.drawn.now(p), shown.H+2*pnPlotFoot
	p.Clip(shown, 0, func() {
		for _, line := range d.lines {
			d.drawLine(p, line)
		}
	})
}

func (d linePlot) drawDate(p *ui.Painter, day int, c s.Color) {
	label := pnPlotLabel(p, d.days[day].Format(dayLayout()))
	p.Text(label, d.x(float32(day))-label.Width/2, d.box.Y+d.box.H+9, c)
}

func (d linePlot) drawLine(p *ui.Painter, line dayLine) {
	if len(line.points) == 1 {
		pnDot(p, d.x(float32(line.points[0].day)), d.y(line.points[0].value), pnLoneDot, line.tone)
	}
	if len(line.points) < 2 {
		return
	}
	x, y := make([]float32, len(line.points)), make([]float32, len(line.points))
	for i, point := range line.points {
		x[i], y[i] = d.x(float32(point.day)), d.y(point.value)
	}
	var path ui.Path
	newSmooth(x, y).addTo(&path)
	p.StrokePathGradient(&path, pnLineWidth, ui.LinearGradient{Angle: 90, Stops: lineStops(line)})
}

// lineStops lights a line at the days with a figure.
func lineStops(line dayLine) []ui.GradientStop {
	first, last := line.points[0].day, line.points[len(line.points)-1].day
	at := func(day float32) float32 { return (day - float32(first)) / float32(last-first) }
	stops := []ui.GradientStop{{Color: line.tone, At: 0}}
	for i, d := range line.points[1:] {
		before := line.points[i].day
		if d.day-before < 2 {
			continue
		}
		dim := line.tone.Alpha(pnGapFade)
		stops = append(
			stops,
			ui.GradientStop{Color: line.tone, At: at(float32(before) + pnFadeFrom)}, ui.GradientStop{Color: dim, At: at(float32(before) + pnFadeTo)},
			ui.GradientStop{Color: dim, At: at(float32(d.day) - pnFadeTo)}, ui.GradientStop{Color: line.tone, At: at(float32(d.day) - pnFadeFrom)},
		)
	}
	return append(stops, ui.GradientStop{Color: line.tone, At: 1})
}

// drawPointed marks the day under the pointer: its figures and its date.
func (d linePlot) drawPointed(p *ui.Painter, day int) {
	x := d.x(float32(day))
	p.Line(x, d.box.Y, x, d.box.Y+d.box.H, 1, pnIconLit.Alpha(.45))
	for _, line := range d.lines {
		if value, ok := line.at(day); ok {
			pnDot(p, x, d.y(value), pnPointDot+1.5, pnBase)
			pnDot(p, x, d.y(value), pnPointDot, line.tone)
		}
	}
	date := pnPlotLabel(p, d.days[day].Format(dayLayout()))
	left, top := x-date.Width/2, d.box.Y+d.box.H+9
	p.Fill(ui.Rect{X: left - pnBlock, Y: top, W: date.Width + 2*pnBlock, H: date.Height}, pnBase, 0)
	p.Text(date, left, top, pnInk)
}
