package pages

import (
	"cmp"
	"fmt"
	"slices"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// The rhythm of use: the days as blocks under a soft line, twelve weeks as a
// heatmap.

const (
	pnPlotHeight = 112 // fourteen blocks
	pnPlotFoot   = 26  // room for the dates
	pnAxisRoom   = 40
	pnBlock      = 6
	pnBlockPitch = 8
	pnBlockRound = .8
	pnLoneDot    = 1.8 // radius of a day that stands alone
	pnPeakGap    = 6   // between the highest day and its figure above
	pnHeatWeeks  = 12
	pnHeatWidth  = 214
)

// The tools a day's blocks tell apart, in the order they stack.
const (
	toolClaude = iota
	toolChatGPT
	toolGoogle
	toolOpenCode
	toolKinds
)

var pnToolNames = [toolKinds]string{"Claude", "Codex", "Antigravity", "OpenCode"}

func toolKind(client string) int {
	switch logoName(client) {
	case "claude":
		return toolClaude
	case "openai":
		return toolChatGPT
	case "opencode":
		return toolOpenCode
	}
	return toolGoogle
}

func pnPlots(v *Screen, nav func(Selection)) {
	ui.Row().Style(s.Width(s.Fill), s.Shrink(0), s.Gap(38), s.Align(s.Start)).Children(func() {
		pnDaily(v, nav)
		pnActivity(v.Days)
	})
}

func pnPlotTitle(title string, legend func()) {
	ui.Row().Style(s.Width(s.Fill), s.Height(22), s.Align(s.Center), s.Gap(16)).Children(func() {
		pnBold(title, 14, pnInk, true).Style(s.NoWrap(true), s.Shrink(0))
		if legend != nil {
			legend()
		}
	})
}

// ---- the days ----

func pnDaily(v *Screen, nav func(Selection)) {
	days := v.within()
	top, _ := pnTop(days)
	ui.Column().Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Gap(14)).Children(func() {
		legend := func() { pnToolLegend(v, days) }
		if v.Select.Subscription != "" {
			legend = nil // its one tool is on in the sidebar
		}
		pnPlotTitle(Say("每日用量", "Daily usage"), legend)
		if top == 0 {
			pnText(pnNoUsage(v), 13, pnMute)
			return
		}
		pnDailyPlot(v, dailyPlot{
			days: days, height: pnPlotHeight, line: pnLine,
			tones: pnTools[:], split: func(i int) []int64 { return days[i].Tools[:] },
			tip: func(i int) chartTip { return pnDayTip(days[i]) },
		}, nav)
	})
}

// pnDailyPlot draws the chart, and lays a strip over each day that names what
// was used. The blocks round small shares away, so the exact figures have to
// be there.
func pnDailyPlot(v *Screen, plot dailyPlot, nav func(Selection)) {
	top, at := pnTop(plot.days)
	plot.top, plot.tick = pnCeil(top)
	plot.lit, plot.open = v.lit(), pnSameDay(plot.days[len(plot.days)-1].At, pnNow(v))
	plot.move(pnMoves)
	brush := newDayBrush(dayTimes(plot.days), v, nav)
	ui.ZStack().Style(s.Width(s.Fill), s.Height(plot.height+pnPlotFoot)).Children(func() {
		brush.ground(plot.height)
		ui.Box().Style(s.Width(s.Fill), s.Height(s.Fill)).
			Label(v.chartName() + fmt.Sprintf(Say("每日用量，最高 %s %s", ": daily usage, highest on %s with %s"), plot.days[at].At.Format(dayLayout()), pnTotal(top))).
			Draw(func(p *ui.Painter, r ui.Rect) { plot.in(r).draw(p) })
		pnDayStrips(len(plot.days), plot.height, func(i int, strip ui.Element) {
			plot.tip(i).over(strip.Style(pnHover(pnBright.Alpha(.06))))
			brush.on(strip, i)
		})
	})
}

// Room of the first and the last strip on the far side of their days.
const (
	pnStripBefore = 9
	pnStripAfter  = 4 + pnBlock/2
)

// pnDayStrips lays a strip over each day of a chart for the pointer to rest
// on. A strip reaches halfway to the days beside it.
func pnDayStrips(days int, height float32, each func(day int, strip ui.Element)) {
	ui.Row().Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Start), s.Padding(0, 0, 0, pnAxisRoom+pnBlock/2-pnStripBefore)).Children(func() {
		for i := range days {
			var room, share float32 = 0, 1
			if i == 0 {
				room, share = room+pnStripBefore, share-.5
			}
			if i == days-1 {
				room, share = room+pnStripAfter, share-.5
			}
			strip := ui.Box().Style(s.Grow(max(share, .1)), s.Basis(room), s.Height(height), s.Radius(1))
			each(i, strip)
			// Beside the day, so that the date and the figures below stay in view,
			// and toward the middle, so that it stays on the chart.
			side := ui.SideLeft
			if i < days/2 {
				side = ui.SideRight
			}
			strip.TooltipPlacement(ui.Placement{Side: side, Align: s.Start, Offset: 8})
		}
	})
}

// pnStripFrame is the frame of the chart that the strip of a day belongs to.
func pnStripFrame(strip ui.Rect, day, days int) ui.Rect {
	const aside = pnAxisRoom + pnBlock/2 - pnStripBefore
	step, left := strip.W, strip.X-aside
	switch {
	case days == 1:
		return ui.Rect{X: left, Y: strip.Y, W: strip.W + aside, H: strip.H}
	case day == 0:
		step = 2 * (strip.W - pnStripBefore)
	case day == days-1:
		step = 2 * (strip.W - pnStripAfter)
	}
	if day > 0 {
		left -= pnStripBefore + (float32(day)-.5)*step
	}
	return ui.Rect{X: left, Y: strip.Y, W: aside + pnStripBefore + float32(days-1)*step + pnStripAfter, H: strip.H}
}

func pnDayTip(day point) chartTip {
	tip := chartTip{head: day.At.Format(dayLayout()), sum: Say("没有记录", "No records")}
	if day.Total <= 0 {
		return tip
	}
	tip.sum = pnTotal(day.Total)
	for _, kind := range pnToolsBySize(day.Tools) {
		tip.rows = append(tip.rows, tipRow{tone: pnTools[kind], name: pnToolNames[kind], value: pnTotal(day.Tools[kind])})
	}
	return tip
}

// pnToolsBySize lists the tools that were used, the largest first.
func pnToolsBySize(sums [toolKinds]int64) []int {
	var out []int
	for kind, n := range sums {
		if n > 0 {
			out = append(out, kind)
		}
	}
	slices.SortStableFunc(out, func(a, b int) int { return cmp.Compare(sums[b], sums[a]) })
	return out
}

func pnNoUsage(v *Screen) string {
	if sub := v.Select.Subscription; sub != "" {
		return fmt.Sprintf(Say("%s没有 %s 的用量", "%s: no usage of %s"), v.chartName(), SubscriptionName(sub))
	}
	return v.chartName() + Say("没有用量记录", ": no usage on record")
}

// pnToolLegend names every tool of the days, also one too small to earn a
// block, so that no usage goes missing without a word.
func pnToolLegend(v *Screen, days []point) {
	var sums [toolKinds]int64
	for _, d := range days {
		for k, n := range d.Tools {
			sums[k] += n
		}
	}
	for k, name := range [toolKinds]string{"claude", "openai", "antigravity", "opencode"} {
		if sums[k] == 0 {
			continue
		}
		about := pnToolNames[k] + "  " + v.chartName() + " " + pnTotal(sums[k])
		ui.Row().Style(s.Align(s.Center), s.Gap(6)).Label(about).Tooltip(about).Children(func() {
			ui.Box().Style(s.Width(8), s.Height(8), s.Radius(1), s.Background(pnTools[k]))
			brandTint(name, 14, pnSub)
		})
	}
}

func pnPlotLabel(p *ui.Painter, text string) *ui.TextLayout {
	return p.ShapeText(text, s.Of(s.FontSize(11), s.FontFeatures(pnDigits)), 0)
}

func pnDot(p *ui.Painter, x, y, radius float32, c s.Color) {
	p.Fill(ui.Rect{X: x - radius, Y: y - radius, W: 2 * radius, H: 2 * radius}, c, radius)
}
