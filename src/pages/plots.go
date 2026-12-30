package pages

import (
	"cmp"
	"fmt"
	"slices"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/tokenbit/src/meter"
)

// The rhythm of use: the days or hours of the range as blocks under a soft
// line, and the weeks as a heatmap below them.

const (
	pnPlotHeight = 112 // fourteen blocks
	pnPlotTall   = 160 // twenty, where the chart leads the page
	pnPlotFoot   = 26  // room for the dates
	pnAxisRoom   = 40
	pnBlock      = 6
	pnBlockPitch = 8
	pnBlockRound = .8
	pnLoneDot    = 1.8 // radius of a day that stands alone
	pnPeakGap    = 6   // between the highest day and its figure above
	pnTitleIcon  = 15
	pnTitleGap   = 7 // between it and the title
)

// The tools a day's blocks tell apart, in the order they stack.
const (
	toolClaude = iota
	toolChatGPT
	toolGoogle
	toolOpenCode
	toolKinds
)

var (
	pnToolNames = [toolKinds]string{"Claude", "Codex", "Antigravity", "OpenCode"}
	pnToolLogos = [toolKinds]string{"claude", "openai", "antigravity", "opencode"}
)

// toolKind is the built-in tool that a client belongs to. Any other client is
// a tool by itself.
func toolKind(client string) (kind int, builtIn bool) {
	d, _ := pnCatalog().Client(client)
	kind = slices.Index(toolTokens[:], d.ColorToken)
	return kind, d.BuiltIn && kind >= 0
}

// add counts what a client used on a day, or in an hour.
func (p *point) add(client string, tokens int64) {
	p.Total += tokens
	if kind, ok := toolKind(client); ok {
		p.Tools[kind] += tokens
		return
	}
	if p.Others == nil {
		p.Others = map[string]int64{}
	}
	p.Others[client] += tokens
}

// toolUse is what one tool used, and how it looks.
type toolUse struct {
	name, logo string
	tone       s.Color
	total      int64
}

// uses lists the tools of a point in the order they stack: the built-in ones,
// each in its place even without use, then those of adapters.
func (p point) uses() []toolUse {
	var out []toolUse
	for kind, total := range p.Tools {
		out = append(out, toolUse{pnToolNames[kind], pnToolLogos[kind], pnTools[kind], total})
	}
	for _, client := range otherTools([]point{p}) {
		out = append(out, toolUse{toolName(client), client, clientTone(client), p.Others[client]})
	}
	return out
}

// otherTools are the clients beside the built-in tools that some day has.
func otherTools(days []point) []string {
	var out []string
	for _, day := range days {
		for client := range day.Others {
			if !slices.Contains(out, client) {
				out = append(out, client)
			}
		}
	}
	clients := pnCatalog().Clients
	return inCatalogOrder(out, func(id string) int {
		if i := slices.IndexFunc(clients, func(d meter.ClientDescriptor) bool { return d.ID == id }); i >= 0 {
			return i
		}
		return len(clients)
	})
}

// toolBands are the parts of every day, and the colour of each part.
func toolBands(days []point) (tones []s.Color, parts [][]int64) {
	others := otherTools(days)
	tones = slices.Clone(pnTools[:])
	for _, client := range others {
		tones = append(tones, clientTone(client))
	}
	for _, day := range days {
		part := slices.Clone(day.Tools[:])
		for _, client := range others {
			part = append(part, day.Others[client])
		}
		parts = append(parts, part)
	}
	return tones, parts
}

// pnPlotTitle names a part of a page behind its icon, which stands over those
// of the table below.
func pnPlotTitle(icon, title string, legend func()) {
	ui.Row().Style(s.Width(s.Fill), s.Height(22), s.Align(s.Center), s.Gap(16)).Children(func() {
		ui.Row().Style(s.Align(s.Center), s.Gap(pnTitleGap), s.Shrink(0)).Children(func() {
			glyph(icon, pnTitleIcon, pnIcon)
			pnBold(title, 14, pnInk, true).Style(s.NoWrap(true))
		})
		if legend != nil {
			legend()
		}
	})
}

// ---- the days ----

func pnDaily(v *Screen, height float32, nav func(Selection)) {
	days := v.Usage
	top, _ := pnTop(days)
	ui.Column().Style(s.Width(s.Fill), s.Shrink(0), s.Gap(14)).Children(func() {
		legend := newUsageLegend(days)
		pnPlotTitle("bars", v.usageTitle(), func() { legend.draw(v) })
		if top == 0 {
			pnText(pnNoUsage(v), 13, pnMute)
			return
		}
		ui.Dynamic(func() {
			plot := legend.plot(days, height)
			plot.tip = func(i int) chartTip { return pnDayTip(v.Line.head(i), plot.days[i]) }
			pnDailyPlot(v, plot, nav)
		})
	})
}

// usageTitle names the chart of usage.
func (v *Screen) usageTitle() string {
	return v.Line.per(words{"每小时用量", "Hourly usage"}, words{"每日用量", "Daily usage"})
}

// pnDailyPlot draws the chart, and lays a strip over each day that names what
// was used. The blocks round small shares away, so the exact figures have to
// be there.
func pnDailyPlot(v *Screen, plot dailyPlot, nav func(Selection)) {
	top, _ := pnTop(plot.days)
	plot.top, plot.tick = pnCeil(top)
	plot.line, plot.blockAlpha = v.Line, pnUsageBlocks
	plot.rise = pnMoves.columns(plot.line.keys("use"), plot.heights())
	brush := newDayBrush(v, func(day int) bool { return plot.days[day].Total > 0 }, nav)
	ui.ZStack().Style(s.Width(s.Fill), s.Height(plot.height+pnPlotFoot)).Children(func() {
		brush.ground(plot.height)
		ui.Box().Style(s.Width(s.Fill), s.Height(s.Fill)).
			Label(v.aboutPlot(plot.about())).
			Draw(func(p *ui.Painter, r ui.Rect) { plot.in(r).draw(p) })
		pnDayStrips(len(plot.days), plot.height, func(i int, strip ui.Element) {
			if i > plot.line.last() {
				return // it is still ahead
			}
			plot.tip(i).inspect(strip.Style(pnHover(pnBright.Alpha(.06))), plot.line.starts[i], pnTipAside(i, len(plot.days)))
			chartEnter(strip, brush, i)
			brush.on(strip, i)
		})
	})
}

// about is the chart in words, with the highest day as it is marked. The chart
// of today marks the highest hour of today, and says so.
func (d dailyPlot) about() string {
	top, at := d.peak()
	if at < 0 {
		return d.line.per(words{"每小时用量", ": hourly usage"}, words{"每日用量", ": daily usage"})
	}
	text := d.line.per(words{"每小时用量，最高 %s %s", ": hourly usage, highest at %s with %s"}, words{"每日用量，最高 %s %s", ": daily usage, highest on %s with %s"})
	if d.line.litFrom > 0 {
		text = Say("每小时用量，今天最高 %s %s", ": hourly usage, highest today at %s with %s")
	}
	return fmt.Sprintf(text, d.line.name(at), pnTotal(top))
}

// Room of the first and the last strip on the far side of their days.
const (
	pnPlotRight   = 4
	pnStripBefore = 9
	pnStripAfter  = pnPlotRight + pnBlock/2
	pnStripAlone  = 120 // the width of the only one
)

// pnDayStrips lays a strip over each day of a chart for the pointer to rest
// on. A strip reaches halfway to the days beside it. The one of a day that
// stands alone keeps to the middle, with room for its tip on the chart.
func pnDayStrips(days int, height float32, each func(day int, strip ui.Element)) {
	if days == 1 {
		ui.Row().Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Start), s.Justify(s.Center), s.Padding(0, pnPlotRight, 0, pnAxisRoom)).Children(func() {
			strip := ui.Box().Style(s.Width(pnStripAlone), s.Height(height), s.Radius(1))
			each(0, strip)
			strip.TooltipPlacement(pnTipAside(0, 1))
		})
		return
	}
	ui.Row().FocusGroup(ui.Horizontal).Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Start), s.Padding(0, 0, 0, pnAxisRoom+pnBlock/2-pnStripBefore)).Children(func() {
		for i := range days {
			var room, share float32 = 0, 1
			if i == 0 {
				room, share = room+pnStripBefore, share-.5
			}
			if i == days-1 {
				room, share = room+pnStripAfter, share-.5
			}
			strip := ui.Box().Style(s.Grow(share), s.Basis(room), s.Height(height), s.Radius(1))
			each(i, strip)
			strip.TooltipPlacement(pnTipAside(i, days))
		}
	})
}

// pnTipAside is beside a strip, so that the date and the figures below stay in
// view, and toward the middle, so that it stays on the chart.
func pnTipAside(strip, strips int) ui.Placement {
	side := ui.SideLeft
	if strip < strips/2 || strips == 1 {
		side = ui.SideRight
	}
	return ui.Placement{Side: side, Align: s.Start, Offset: 8}
}

// pnStripFrame is the frame of the chart that the strip of a day belongs to.
// That of a day alone is as wide as its strip, with the same middle.
func pnStripFrame(strip ui.Rect, day, days int) ui.Rect {
	const aside = pnAxisRoom + pnBlock/2 - pnStripBefore
	step, left := strip.W, strip.X-aside
	switch {
	case days == 1:
		return ui.Rect{X: strip.X - pnAxisRoom, Y: strip.Y, W: strip.W + pnAxisRoom + pnPlotRight, H: strip.H}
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

func pnDayTip(head string, day point) chartTip {
	tip := chartTip{head: head, sum: Say("没有记录", "No records")}
	if day.Total <= 0 {
		return tip
	}
	tip.sum = pnTotal(day.Total)
	for _, tool := range pnToolsBySize(day) {
		tip.rows = append(tip.rows, tipRow{tone: tool.tone, name: tool.name, value: pnTotal(tool.total)})
	}
	return tip
}

// pnToolsBySize lists the tools that a day used, the largest first.
func pnToolsBySize(day point) []toolUse {
	out := slices.DeleteFunc(day.uses(), func(t toolUse) bool { return t.total <= 0 })
	slices.SortStableFunc(out, func(a, b toolUse) int { return cmp.Compare(b.total, a.total) })
	return out
}

func pnNoUsage(v *Screen) string {
	if sub := v.Select.Subscription.One(); sub != "" {
		return v.about(fmt.Sprintf(Say("未记录到 %s 用量", ": no recorded usage for %s"), v.planName(AccountKey{sub, v.Select.Account})))
	}
	if v.Select.Subscription.Any() {
		return v.about(Say("没有所选订阅的用量", ": no usage of the selected plans"))
	}
	return v.about(Say("没有用量记录", ": no usage on record"))
}

func pnPlotLabel(p *ui.Painter, text string) *ui.TextLayout {
	return p.ShapeText(text, s.Of(s.FontSize(11), s.FontFeatures(pnDigits)), 0)
}

func pnDot(p *ui.Painter, x, y, radius float32, c s.Color) {
	p.Fill(ui.Rect{X: x - radius, Y: y - radius, W: 2 * radius, H: 2 * radius}, c, radius)
}
