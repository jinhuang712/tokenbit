package pages

import (
	"math"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// dailyPlot draws days, or hours, as blocks under a soft line. A day without a
// record breaks the line, so nothing reads as a day of zero tokens.
type dailyPlot struct {
	dayScale

	days       []point
	line       timeline // that the days are along
	height     float32
	ink        s.Color               // of the line
	tones      []s.Color             // of the parts of a day, in the order they stack
	blockAlpha float32               // how strong the tones are
	split      func(day int) []int64 // the parts of a day, one for each tone
	tip        func(day int) chartTip
	top, tick  float64

	rise []*move   // the days to their heights, as parts of the chart
	now  []float32 // the heights in one frame
}

const (
	pnUsageBlocks = .8
	pnWeekBlocks  = .5 // behind the lines of two weeks

	// The hours of yesterday on the chart of today.
	pnDimBlocks = .36
	pnDimLine   = .42

	// The still-filling hour or day stays softer than finished ones.
	pnOpenBlocks = .5
)

// heights are the days as parts of the chart.
func (d dailyPlot) heights() []float32 {
	heights := make([]float32, len(d.days))
	for i, day := range d.days {
		heights[i] = float32(float64(day.Total) / d.top)
	}
	return heights
}

// reach is where a day reaches in this frame.
func (d dailyPlot) reach(day int) float32 { return d.box.Y + d.box.H*(1-d.now[day]) }

func (d dailyPlot) in(r ui.Rect) dailyPlot {
	d.dayScale = scaleDays(r, len(d.days), d.height)
	return d
}

func (d dailyPlot) x(i int) float32 { return d.dayScale.x(float32(i)) }

func (d dailyPlot) y(total int64) float32 {
	return d.box.Y + d.box.H*(1-float32(float64(total)/d.top))
}

func (d dailyPlot) draw(p *ui.Painter) {
	d.now = nowAll(p, d.rise)
	d.drawLabels(p)
	var line ui.Path
	runs := d.runs()
	for _, run := range runs {
		x, y := make([]float32, len(run)), make([]float32, len(run))
		for k, i := range run {
			x[k], y[k] = d.x(i), d.reach(i)
		}
		curve := newSmooth(x, y)
		d.drawBlocks(p, run, curve)
		curve.addTo(&line)
	}
	d.lit(p, d.line, func(strength float32) {
		p.StrokePath(&line, 1.5, d.ink.Alpha(strength))
		for _, run := range runs {
			if len(run) == 1 && !d.leadsToOpen(run[0]) { // no line reaches a day without a neighbour
				pnDot(p, d.x(run[0]), d.reach(run[0]), pnLoneDot, d.ink.Alpha(strength))
			}
		}
	})
	d.drawOpen(p)
	d.drawPeak(p)
}

// runs are the unbroken stretches of finished days that have a record.
func (d dailyPlot) runs() [][]int {
	var out [][]int
	on, days := false, d.days
	if d.line.open >= 0 {
		days = days[:d.line.open]
	}
	for i, day := range days {
		if day.Total <= 0 {
			on = false
			continue
		}
		if !on {
			out = append(out, nil)
			on = true
		}
		out[len(out)-1] = append(out[len(out)-1], i)
	}
	return out
}

// drawBlocks fills the room under a run's curve with columns of blocks. A
// column takes the tools of the day nearest to it; a single day stands centred
// on its own mark.
func (d dailyPlot) drawBlocks(p *ui.Painter, run []int, curve smooth) {
	if len(run) == 1 {
		rows := (d.box.Y + d.box.H - d.reach(run[0])) / pnBlockPitch
		d.drawColumn(p, d.x(run[0])-pnBlock/2, rows, run[0])
		return
	}
	left := d.left - pnBlock/2
	first, last := float32(run[0])*d.step/pnBlockPitch, float32(run[len(run)-1])*d.step/pnBlockPitch
	from, to := int(math.Ceil(float64(first))), int(last)
	for c := from; c <= to; c++ {
		at := max(0, float32(c)*pnBlockPitch/d.step-float32(run[0]))
		i := min(int(at), len(run)-1)
		f := at - float32(i)
		near := run[i]
		if f >= .5 && i < len(run)-1 {
			near = run[i+1]
		}
		rows := (d.box.Y + d.box.H - curve.at(i, f)) / pnBlockPitch
		d.drawColumn(p, left+float32(c)*pnBlockPitch, rows, near)
	}
}

func (d dailyPlot) drawColumn(p *ui.Painter, x, rows float32, day int) {
	alpha := d.blockAlpha
	if day < d.line.litFrom {
		alpha = pnDimBlocks
	}
	d.fillColumn(p, x, rows, day, alpha)
}

func (d dailyPlot) fillColumn(p *ui.Painter, x, rows float32, day int, alpha float32) {
	y := d.box.Y + d.box.H - pnBlock
	for part, n := range splitRows(d.split(day), rows) {
		for range n {
			p.Fill(ui.Rect{X: x, Y: y, W: pnBlock, H: pnBlock}, d.tones[part].Alpha(alpha), pnBlockRound)
			y -= pnBlockPitch
		}
	}
}

// splitRows shares a column's whole blocks among the parts of the day. Shares
// under a block go to the largest part, and rounding excess comes off the
// parts that rounded up most, so the column keeps its height.
func splitRows(parts []int64, rows float32) []int {
	out := make([]int, len(parts))
	whole, used, big := int(max(rows, 0)), 0, 0
	var total int64
	for _, n := range parts {
		total += n
	}
	if len(parts) == 0 || whole == 0 || total <= 0 {
		return out
	}
	shares := make([]float64, len(parts))
	for k, n := range parts {
		if n > parts[big] {
			big = k
		}
		shares[k] = float64(n) / float64(total) * float64(rows)
		if shares[k] >= .8 {
			out[k] = int(math.Round(shares[k]))
			used += out[k]
		}
	}
	if used < whole {
		out[big] += whole - used
		return out
	}
	trimRows(out, parts, shares, used-whole)
	return out
}

// trimRows drops excess rounded blocks from the parts that rounded up most.
func trimRows(out []int, parts []int64, shares []float64, extra int) {
	for range extra {
		drop := mostRoundedUp(out, parts, shares)
		if drop < 0 {
			return
		}
		out[drop]--
	}
}

func mostRoundedUp(out []int, parts []int64, shares []float64) int {
	drop := -1
	for k, n := range out {
		if n > 0 && (drop < 0 || moreExcess(out, parts, shares, k, drop)) {
			drop = k
		}
	}
	return drop
}

func moreExcess(out []int, parts []int64, shares []float64, a, b int) bool {
	ea, eb := float64(out[a])-shares[a], float64(out[b])-shares[b]
	return ea > eb || ea == eb && parts[a] < parts[b]
}

func (d dailyPlot) openActive() bool {
	return d.line.open >= 0 && d.line.open < len(d.days) && d.days[d.line.open].Total > 0
}

func (d dailyPlot) leadsToOpen(day int) bool {
	return d.openActive() && d.line.open > 0 && day == d.line.open-1
}

// drawOpen leads to the day that is still filling, marked with a ring and
// softer blocks under its dashed span.
func (d dailyPlot) drawOpen(p *ui.Painter) {
	if !d.openActive() {
		return
	}
	open := d.line.open
	x, y := d.x(open), d.reach(open)
	if open > 0 && d.days[open-1].Total > 0 {
		x0, y0 := d.x(open-1), d.reach(open-1)
		curve := newSmooth([]float32{x0, x}, []float32{y0, y})
		d.drawOpenBlocks(p, open, curve)
		var lead ui.Path
		curve.addTo(&lead)
		lead.Dash(0, .01, 5)
		d.lit(p, d.line, func(strength float32) { p.StrokePath(&lead, 1.5, d.ink.Alpha(.7*strength)) })
	} else {
		rows := (d.box.Y + d.box.H - y) / pnBlockPitch
		d.fillColumn(p, x-pnBlock/2, rows, open, d.blockAlpha*pnOpenBlocks)
	}
	pnDot(p, x, y, 3.7, d.ink)
	pnDot(p, x, y, 2.3, pnBase)
}

func (d dailyPlot) drawOpenBlocks(p *ui.Painter, open int, curve smooth) {
	x0, x := d.x(open-1), d.x(open)
	if x <= x0 {
		return
	}
	startX := d.left - pnBlock/2 + float32(int(float32(open-1)*d.step/pnBlockPitch)+1)*pnBlockPitch
	if open < 2 || d.days[open-2].Total <= 0 {
		startX = x0 - pnBlock/2 + pnBlockPitch
	}
	alpha := d.blockAlpha * pnOpenBlocks
	for cx := startX; cx <= x; cx += pnBlockPitch {
		f := min(max((cx+pnBlock/2-x0)/(x-x0), 0), 1)
		near := open - 1
		if f >= .5 {
			near = open
		}
		rows := (d.box.Y + d.box.H - curve.at(0, f)) / pnBlockPitch
		d.fillColumn(p, cx, rows, near, alpha)
	}
}

// peak is the highest day of the picked range, or -1 if it has no use.
func (d dailyPlot) peak() (top int64, at int) {
	if top, at = pnTop(d.days[d.line.litFrom:]); at >= 0 {
		at += d.line.litFrom
	}
	return top, at
}

// higher reports a day of the chart with more use than another one.
func (d dailyPlot) higher(day, than int) bool {
	return day >= 0 && day < len(d.days) && d.days[day].Total > d.days[than].Total
}

// peakLeft is where the figure of a day begins: over the middle of it, or
// aside where the day before or after is higher and would be behind it.
func (d dailyPlot) peakLeft(at int, width float32) float32 {
	left := d.x(at) - width/2
	switch {
	case d.higher(at-1, at):
		left = d.x(at) + pnPeakGap
	case d.higher(at+1, at):
		left = d.x(at) - width - pnPeakGap
	}
	return min(max(left, d.box.X), d.box.X+d.box.W+pnBlock-width)
}

// drawPeak marks the highest day of the picked range, with its figure above.
func (d dailyPlot) drawPeak(p *ui.Painter) {
	top, at := d.peak()
	if at < 0 {
		return
	}
	x, y := d.x(at), d.reach(at)
	if at != d.line.open {
		pnDot(p, x, y, 2.6, pnBright)
	}
	label := p.ShapeText(pnTotal(top), s.Of(s.FontSize(12), s.FontWeight(s.Medium)), 0)
	left, above := d.peakLeft(at, label.Width), y-label.Height-pnPeakGap
	if d.higher(at-1, at) && left < d.x(at-1)+pnBlock/2 {
		// The hour at the edge of the chart has less room aside than its figure
		// needs, which then has a ground of its own on the blocks before it.
		const gap = pnBlockPitch - pnBlock
		p.Fill(ui.Rect{X: left - gap, Y: above, W: label.Width + gap, H: label.Height}, pnBase, 0)
	}
	p.Text(label, left, above, pnInk)
}

func (d dailyPlot) drawLabels(p *ui.Painter) {
	for v := d.tick; v <= d.top && v <= 2*d.tick; v += d.tick {
		label := pnPlotLabel(p, pnCompact(int64(v)))
		p.Text(label, d.box.X-pnAxisRoom, d.y(int64(v))-label.Height/2, pnMute)
	}
	for _, i := range d.ticks(d.line) {
		label := pnPlotLabel(p, d.line.mark(i))
		p.Text(label, d.labelLeft(i, label.Width), d.box.Y+d.box.H+9, pnMute)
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
