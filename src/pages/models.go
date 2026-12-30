package pages

import (
	"fmt"
	"slices"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/tokenbit/src/index"
)

// The models side by side: how much each used by the day or the hour, then a
// table of their figures. A click on a row picks its model. Only what is
// picked stays lit in the chart, and two models can stand side by side.

const (
	pnModelPlot      = 176 // twenty-two blocks
	pnModelPageRows  = 8
	pnModelPageRow   = 37
	pnDayModelsShown = 6  // models that the tip of a day names
	pnLeastBlock     = .8 // of a block that the chart still rounds up to one
)

var pnModelViews = []named{{"", words{"用量", "Usage"}}, {viewSpeed, words{"速度", "Speed"}}}

func pnModelViewSwitch(v *Screen, nav func(Selection)) func() {
	return func() {
		pnIconSegment(pnModelViews, []string{"bars", "gauge"}, v.at().View, func(view string) {
			n := v.at()
			n.View = view
			nav(n)
		})
	}
}

func pnModelPage(v *Screen, nav func(Selection)) {
	pnPage("models", func() { pnRangeHeader(v, nav, pnModelViewSwitch(v, nav)) }, func() {
		if v.cycleMissing() {
			pnMissingCycle()
			return
		}
		first := pnFocus.next
		ui.Dynamic(func() {
			pnFocus.next = first // a pick makes only this part anew
			if v.Select.View == viewSpeed {
				pnModelSpeeds(v, pnModelState, nav)
			} else {
				pnModelUsage(v, pnModelState, nav)
			}
		})
	})
}

func pnModelUsage(v *Screen, page *modelPage, nav func(Selection)) {
	shades := modelShades(v.ModelDays)
	choice := usageChoice(v, page, shades)
	pnModelDays(v, usageChart{shades, choice.lit, page}, nav)
	if len(shades) == 0 {
		pnNoNote()
	} else {
		pnModelNoteLine(page, choice, usageNote(shades, choice))
	}
	table := usageTable(v)
	table.columns = analysisColumns(v.Total)
	table.height, table.shown = pnModelPageRow, pnModelPageRows
	table.tone = func(model string) (s.Color, bool) { return usageTone(shades, choice.lit, model), true }
	table.pickable(page, choice, page.usage).draw()
}

// usageChoice leaves out what the picked range did not use.
func usageChoice(v *Screen, page *modelPage, shades []modelShade) modelChoice {
	c := modelChoice{beside: page.beside.Get()}
	var tones []s.Color
	for _, model := range page.picked.Get() {
		if pnUsed(v, model) {
			c.rows, tones = append(c.rows, model), append(tones, toneOf(shades, model))
		}
	}
	for i, tone := range apartTones(tones) {
		c.lit = append(c.lit, modelShade{chartMaker(c.rows[i]), tone, c.rows[i : i+1]})
	}
	alone := page.alone.Get()
	i := slices.IndexFunc(shades, func(shade modelShade) bool { return alone == legendEntry{v.Select.View, shade.models[0]} })
	if len(c.rows) == 0 && i >= 0 {
		c.lit = shades[i : i+1]
	}
	c.notes = v.smallNotes(c.lit)
	return c
}

// smallNotes names the one colour that may not show, and counts more of them.
func (v *Screen) smallNotes(lit []modelShade) []string {
	small := slices.DeleteFunc(slices.Clone(lit), func(shade modelShade) bool { return !v.underABlock(shade) })
	switch len(small) {
	case 0:
		return nil
	case 1:
		return []string{fmt.Sprintf(Say("%s 用量不足一格，图中可能不显示", "%s is under one block and may not show"), small[0].wholeName())}
	}
	return []string{fmt.Sprintf(Say("其中 %d 个用量不足一格，图中可能不显示", "%d of them are under one block and may not show"), len(small))}
}

// underABlock reports a colour that no day or hour of the chart has a block
// for. The blocks round it away then, and only the figures have it.
func (v *Screen) underABlock(shade modelShade) bool {
	var top, most int64
	for _, d := range v.ModelDays {
		top, most = max(top, d.Total), max(most, shade.used(d))
	}
	ceil, _ := pnCeil(top)
	return float64(most)/ceil*pnModelPlot/pnBlockPitch < pnLeastBlock
}

// pnUsed reports a model that was used in the picked range, by the chart or by
// the table. One of yesterday alone has no row to let go of it again.
func pnUsed(v *Screen, model string) bool {
	return hasModel(v, model) || slices.ContainsFunc(v.ModelDays[v.Line.litFrom:], func(d modelDay) bool { return d.By[model] > 0 })
}

func hasModel(v *Screen, model string) bool {
	return slices.ContainsFunc(v.Models, func(m index.ModelRow) bool { return m.Model == model })
}

// usageTone is the colour of a model in the chart as it is now.
func usageTone(shades, lit []modelShade, model string) s.Color {
	if len(lit) == 0 {
		return toneOf(shades, model)
	}
	if i := slices.IndexFunc(lit, func(shade modelShade) bool { return slices.Contains(shade.models, model) }); i >= 0 {
		return lit[i].tone
	}
	return pnUnpicked
}

// usageNote says what stands out in the chart and what may not show there. With
// every model in colour the legend and the table say it all.
func usageNote(shades []modelShade, c modelChoice) string {
	notes := c.notes
	if lit, all := modelsIn(c.lit), modelsIn(shades); lit > 0 && all > lit {
		notes = append([]string{litNote(lit, all-lit)}, notes...)
	}
	return joinNotes(notes)
}

func modelsIn(shades []modelShade) (n int) {
	for _, shade := range shades {
		n += len(shade.models)
	}
	return n
}

// ---- the chart ----

// usageChart is the usage by model: all colours, or what is picked alone.
type usageChart struct {
	shades, lit []modelShade
	page        *modelPage
}

func pnModelDays(v *Screen, c usageChart, nav func(Selection)) {
	days := make([]point, len(v.ModelDays))
	for i, d := range v.ModelDays {
		days[i] = point{At: d.At, Total: d.Total}
	}
	top, _ := pnTop(days)
	ui.Column().Style(s.Width(s.Fill), s.Shrink(0), s.Gap(14)).Children(func() {
		pnPlotTitle("bars", v.usageTitle(), func() { c.legend(v).draw(c.lit) })
		if top == 0 {
			pnText(pnNoUsage(v), 13, pnMute)
			return
		}
		plot := dailyPlot{
			days: days, height: pnModelPlot, ink: pnLine,
			split: func(i int) []int64 { return v.ModelDays[i].split(c.shades, c.lit) },
			tip:   func(i int) chartTip { return pnModelDayTip(v.Line.head(i), v.ModelDays[i], c.shades, c.lit) },
		}
		if len(c.lit) > 0 {
			plot.ink = pnArrow
		}
		first := pnFocus.next
		ui.Dynamic(func() {
			pnFocus.next = first // the legend makes the chart anew
			plot.tones = c.tones(c.page.lit.Get())
			pnDailyPlot(v, plot, nav)
		})
	})
}

// tones are the colours of the parts of a day. The one under the pointer in the
// legend leaves the others gray.
func (c usageChart) tones(pointed legendEntry) []s.Color {
	var out []s.Color
	if len(c.lit) > 0 {
		for _, shade := range c.lit {
			out = append(out, shade.tone)
		}
		return append(out, pnUnpicked)
	}
	is := func(shade modelShade) bool { return pointed == legendEntry{"", shade.models[0]} }
	some := slices.ContainsFunc(c.shades, is)
	for _, shade := range c.shades {
		if some && !is(shade) {
			shade.tone = pnUnpicked
		}
		out = append(out, shade.tone)
	}
	return out
}

func (c usageChart) legend(v *Screen) modelLegend {
	return modelLegend{
		shades: c.shades, page: c.page,
		hasRow: func(model string) bool { return hasModel(v, model) },
		tip:    func(shade modelShade) chartTip { return shadeTip(v, shade) },
		figures: func(shade modelShade) {
			if len(c.lit) == 1 {
				pnPickedFigures(v, shade)
				return
			}
			sum, _, _ := shadeSums(v, shade)
			pnMoves.line("beside "+shade.models[0], func() { pnLegendFigure("", pnTotal(sum), "") })
		},
	}
}

// shadeTip names the models of a colour with what the chart has of each.
func shadeTip(v *Screen, shade modelShade) chartTip {
	tip := chartTip{head: v.plotName()}
	tip.addModels(shade.models, []modelShade{shade}, func(model string) int64 {
		var sum int64
		for _, d := range v.ModelDays {
			sum += d.By[model]
		}
		return sum
	})
	return tip
}

// addModels gives a row to each of the first models.
func (t *chartTip) addModels(models []string, shades []modelShade, used func(string) int64) {
	for i, model := range models {
		if i == pnDayModelsShown && len(models) > i+1 {
			t.more = fmt.Sprintf(Say("其余 %d 个", "%d more"), len(models)-i)
			return
		}
		t.rows = append(t.rows, tipRow{tone: toneOf(shades, model), name: model, value: pnTotal(used(model))})
	}
}

// shadeSums are the sum of a colour in the picked range, and its highest day or
// hour there.
func shadeSums(v *Screen, shade modelShade) (sum, top int64, at int) {
	for i, d := range v.ModelDays[v.Line.litFrom:] {
		used := shade.used(d)
		sum += used
		if used > top {
			top, at = used, v.Line.litFrom+i
		}
	}
	return sum, top, at
}

// pnPickedFigures are the sum of what is picked and its highest day or hour, as
// the table counts them. The chart of today shows more, so there the sum says
// that it is today's.
func pnPickedFigures(v *Screen, shade modelShade) {
	sum, top, at := shadeSums(v, shade)
	total, when := Say("合计", "Total"), ""
	if v.Line.litFrom > 0 {
		total = Say("今天", "Today")
	}
	if top > 0 {
		when = v.Line.name(at)
	}
	pnMoves.line("picked "+shade.models[0], func() {
		pnLegendFigure(total, pnTotal(sum), "")
		pnLegendFigure(Say("最高", "Highest"), pnTotal(top), when)
	})
}

// pnModelDayTip names the largest models of a day, and always what is picked.
func pnModelDayTip(head string, day modelDay, shades, lit []modelShade) chartTip {
	tip := chartTip{head: head, sum: Say("没有记录", "No records")}
	if day.Total <= 0 {
		return tip
	}
	tip.sum = pnTotal(day.Total)
	models := largestFirst(day.By)
	if len(lit) > 0 {
		models, shades = nil, lit
		for _, shade := range lit {
			models = append(models, shade.models...)
		}
	}
	tip.addModels(models, shades, func(model string) int64 { return day.By[model] })
	return tip
}
