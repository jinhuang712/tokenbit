package pages

import (
	"math"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// dailyPlot draws the days as blocks under a soft line. A day without a
// record breaks the line, so nothing reads as a day of zero tokens.
type dailyPlot struct {
	dayScale

	days      []point
	lit       litDays
	open      bool // the last day is today, which still fills
	height    float32
	line      s.Color
	tones     []s.Color             // of the parts of a day, in the order they stack
	split     func(day int) []int64 // the parts of a day, one for each tone
	tip       func(day int) chartTip
	top, tick float64

	rise     []*move // the days to their heights, as parts of the chart
	from, to *move   // the ends of the range
	at       dayFrame
}

// dayFrame is what of the chart shows in one frame.
type dayFrame struct {
	heights  []float32
	from, to float32
}

// move has the chart rise when its page opens, and go to new figures later.
func (d *dailyPlot) move(m *moves) {
	heights := make([]float32, len(d.days))
	for i, day := range d.days {
		heights[i] = float32(float64(day.Total) / d.top)
	}
	d.rise = m.row("day ", heights)
	to := func(name string, day int) *move { return m.to(name, float32(day), float32(day)) }
	if d.lit.framed {
		to = func(name string, day int) *move { return m.jump(name, float32(day)) }
	}
	d.from, d.to = to("from", d.lit.from), to("to", d.lit.to)
}

func (d *dailyPlot) frame(p *ui.Painter) {
	d.at = dayFrame{nowAll(p, d.rise), d.from.now(p), d.to.now(p)}
}

// reach is where a day reaches in this frame.
func (d dailyPlot) reach(day int) float32 { return d.box.Y + d.box.H*(1-d.at.heights[day]) }

func (d dailyPlot) in(r ui.Rect) dailyPlot {
	d.dayScale = scaleDays(r, len(d.days), d.height)
	return d
}

func (d dailyPlot) x(i int) float32 { return d.dayScale.x(float32(i)) }

func (d dailyPlot) y(total int64) float32 {
	return d.box.Y + d.box.H*(1-float32(float64(total)/d.top))
}

func (d dailyPlot) draw(p *ui.Painter) {
	d.frame(p)
	d.drawLabels(p)
	var line ui.Path
	for _, run := range d.runs() {
		x, y := make([]float32, len(run)), make([]float32, len(run))
		for k, i := range run {
			x[k], y[k] = d.x(i), d.reach(i)
		}
		curve := newSmooth(x, y)
		d.drawBlocks(p, run, curve)
		curve.addTo(&line)
	}
	d.drawLine(p, &line)
	d.drawLoneDays(p)
	if d.open {
		d.drawToday(p)
	}
	d.drawPeak(p)
}

// drawLine draws the line over the blocks, dimmer outside the range.
func (d dailyPlot) drawLine(p *ui.Painter, line *ui.Path) {
	left, right := d.box.X-pnBlock, d.box.X+d.box.W+pnBlock
	from, to := left, right
	if d.at.from > 0 {
		from = d.dayScale.x(d.at.from)
	}
	if d.at.to < float32(len(d.days)) {
		to = d.dayScale.x(d.at.to - 1)
	}
	if d.lit.framed {
		from, to = d.edges(d.lit)
	}
	part := func(from, to, alpha float32) {
		clip := ui.Rect{X: from, Y: d.box.Y - pnPlotFoot, W: to - from, H: d.box.H + 2*pnPlotFoot}
		p.Clip(clip, 0, func() { p.StrokePath(line, 1.5, d.line.Alpha(alpha)) })
	}
	part(left, from, .5)
	part(from, to, 1)
	part(to, right, .5)
}

// drawLoneDays marks a day without a neighbour, which no line reaches.
func (d dailyPlot) drawLoneDays(p *ui.Painter) {
	for _, run := range d.runs() {
		if len(run) > 1 {
			continue
		}
		tone := d.line
		if !d.lit.has(run[0]) {
			tone = d.line.Alpha(.5)
		}
		pnDot(p, d.x(run[0]), d.reach(run[0]), pnLoneDot, tone)
	}
}

// runs are the unbroken stretches of finished days that have a record.
func (d dailyPlot) runs() [][]int {
	var out [][]int
	open, days := false, d.days
	if d.open {
		days = days[:len(days)-1]
	}
	for i, day := range days {
		if day.Total <= 0 {
			open = false
			continue
		}
		if !open {
			out = append(out, nil)
			open = true
		}
		out[len(out)-1] = append(out[len(out)-1], i)
	}
	return out
}

// drawBlocks fills the room under a run's curve with columns of blocks. A
// column takes the tools of the day nearest to it.
func (d dailyPlot) drawBlocks(p *ui.Painter, run []int, curve smooth) {
	first, last := float32(run[0])*d.step/pnBlockPitch, float32(run[len(run)-1])*d.step/pnBlockPitch
	from, to := int(math.Ceil(float64(first))), int(last)
	if len(run) == 1 {
		from = int(math.Round(float64(first)))
		to = from
	}
	for c := from; c <= to; c++ {
		at := max(0, float32(c)*pnBlockPitch/d.step-float32(run[0]))
		i := min(int(at), len(run)-1)
		f := at - float32(i)
		if len(run) == 1 {
			f = 0
		}
		near := run[i]
		if f >= .5 && i < len(run)-1 {
			near = run[i+1]
		}
		rows := (d.box.Y + d.box.H - curve.at(i, f)) / pnBlockPitch
		d.drawColumn(p, d.box.X+float32(c)*pnBlockPitch, rows, near, d.at.lit(float32(run[0])+at))
	}
}

// lit is how bright the blocks at that place among the days are.
func (f dayFrame) lit(at float32) float32 {
	if at < f.from-.5 || at >= f.to-.5 {
		return .5
	}
	return .8
}

func (d dailyPlot) drawColumn(p *ui.Painter, x, rows float32, day int, alpha float32) {
	y := d.box.Y + d.box.H - pnBlock
	for part, n := range splitRows(d.split(day), rows) {
		for range n {
			p.Fill(ui.Rect{X: x, Y: y, W: pnBlock, H: pnBlock}, d.tones[part].Alpha(alpha), pnBlockRound)
			y -= pnBlockPitch
		}
	}
}

// splitRows shares a column's whole blocks among the parts of the day. Shares
// under a block go to the largest part, so the column keeps its height.
func splitRows(parts []int64, rows float32) []int {
	out := make([]int, len(parts))
	whole, used, big := int(max(rows, 0)), 0, 0
	var total int64
	for _, n := range parts {
		total += n
	}
	for k, n := range parts {
		if n > parts[big] {
			big = k
		}
		if share := float64(n) / float64(max(total, 1)) * float64(rows); share >= .8 {
			out[k] = int(math.Round(share))
			used += out[k]
		}
	}
	out[big] = max(0, out[big]+whole-used)
	return out
}

// drawToday leads to the day that is still filling, marked with a ring.
func (d dailyPlot) drawToday(p *ui.Painter) {
	last := len(d.days) - 1
	if d.days[last].Total <= 0 {
		return
	}
	x, y := d.x(last), d.reach(last)
	if last > 0 && d.days[last-1].Total > 0 {
		x0, y0 := d.x(last-1), d.reach(last-1)
		mid := (x0 + x) / 2
		var lead ui.Path
		lead.MoveTo(x0, y0).CubeTo(mid, y0, mid, y, x, y).Dash(0, .01, 5)
		p.StrokePath(&lead, 1.5, d.line.Alpha(.7))
	}
	pnDot(p, x, y, 3.7, d.line)
	pnDot(p, x, y, 2.3, pnBase)
}

// drawPeak marks the highest day of the range. Its figure stands above, and
// to the side where the line goes on up to a day outside the range.
func (d dailyPlot) drawPeak(p *ui.Painter) {
	top, at := pnTop(d.days[d.lit.from:d.lit.to])
	if at < 0 {
		return
	}
	at += d.lit.from
	x, y := d.x(at), d.reach(at)
	if !d.open || at < len(d.days)-1 {
		pnDot(p, x, y, 2.6, pnBright)
	}
	label := p.ShapeText(pnTotal(top), s.Of(s.FontSize(12), s.FontWeight(s.Medium)), 0)
	left := x - label.Width/2
	before := at > 0 && d.days[at-1].Total > top
	after := at < len(d.days)-1 && d.days[at+1].Total > top
	switch {
	case before && after:
		return // the line passes on both sides, and the page has the figure
	case before:
		left = x + pnPeakGap
	case after:
		left = x - label.Width - pnPeakGap
	}
	from, to := d.box.X, d.box.X+d.box.W+pnBlock
	if band, end := d.edges(d.lit); d.lit.framed && end-band > label.Width {
		aside := min(pnPeakGap, (end-band-label.Width)/2)
		from, to = band+aside, end-aside
	}
	p.Text(label, min(max(left, from), to-label.Width), y-label.Height-pnPeakGap, pnInk)
}

func (d dailyPlot) drawLabels(p *ui.Painter) {
	for v := d.tick; v <= d.top && v <= 2*d.tick; v += d.tick {
		label := pnPlotLabel(p, pnCompact(int64(v)))
		p.Text(label, d.box.X-pnAxisRoom, d.y(int64(v))-label.Height/2, pnMute)
	}
	for _, i := range d.dates(len(d.days)) {
		label := pnPlotLabel(p, d.days[i].At.Format(dayLayout()))
		p.Text(label, d.x(i)-label.Width/2, d.box.Y+d.box.H+9, pnMute)
	}
}

// pnCeil rounds the highest day up to an even scale, with the step between
// its labels.
func pnCeil(top int64) (ceil, tick float64) {
	unit := math.Pow(10, math.Floor(math.Log10(float64(max(top, 1)))))
	for _, step := range [...][2]float64{{1, .5}, {1.5, .5}, {2, 1}, {3, 1}, {5, 2.5}, {7.5, 2.5}} {
		if unit*step[0] >= float64(top) {
			return unit * step[0], unit * step[1]
		}
	}
	return unit * 10, unit * 5
}
