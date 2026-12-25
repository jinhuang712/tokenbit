package pages

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// The models side by side: how much each used day by day, then a table of
// their figures. A click on a row leaves only that model lit in the chart.

const (
	pnModelPlot      = 176 // twenty-two blocks
	pnModelPageRows  = 8
	pnModelPageRow   = 37
	pnDayModelsShown = 6 // models that the tip of a day names
)

var pnModelViews = []named{{"", words{"用量", "Usage"}}, {viewSpeed, words{"速度", "Speed"}}}

// modelPage is what the reader has picked and opened, kept across refreshes.
type modelPage struct {
	picked *ui.Signal[string]
	open   *ui.Signal[bool]
}

var pnModelState = &modelPage{picked: ui.NewSignal(""), open: ui.NewSignal(false)}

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
		ui.Dynamic(func() {
			if v.Select.View == viewSpeed {
				pnModelSpeeds(v, pnModelState, nav)
			} else {
				pnModelUsage(v, pnModelState, nav)
			}
		})
	})
}

func pnModelUsage(v *Screen, page *modelPage, nav func(Selection)) {
	picked := page.picked.Get()
	if !pnUsed(v, picked) {
		picked = ""
	}
	pnModelDays(v, picked, nav)
	pnSpace(18)
	table := usageTable(v)
	table.height, table.shown = pnModelPageRow, pnModelPageRows
	table.pickable(page, picked).draw()
}

// pnUsed reports a model that is in the chart or in the table.
func pnUsed(v *Screen, model string) bool {
	for _, m := range v.Models {
		if m.Model == model {
			return true
		}
	}
	return slices.ContainsFunc(v.ModelDays, func(d modelDay) bool { return d.By[model] > 0 })
}

// ---- the chart ----

func pnModelDays(v *Screen, picked string, nav func(Selection)) {
	days := make([]point, len(v.ModelDays))
	for i, d := range v.ModelDays {
		days[i] = point{At: d.At, Total: d.Total}
	}
	top, _ := pnTop(days)
	shades := modelShades(v.ModelDays)
	ui.Column().Style(s.Width(s.Fill), s.Shrink(0), s.Gap(14)).Children(func() {
		pnPlotTitle(Say("每日用量", "Daily usage"), func() {
			if picked != "" {
				pnPickedLegend(v.ModelDays, picked, toneOf(shades, picked))
				return
			}
			pnShadeLegend(v, shades)
		})
		if top == 0 {
			pnText(pnNoUsage(v), 13, pnMute)
			return
		}
		plot := dailyPlot{
			days: days, height: pnModelPlot, line: pnLine,
			split: func(i int) []int64 { return v.ModelDays[i].split(shades, picked) },
			tip:   func(i int) chartTip { return pnModelDayTip(v.ModelDays[i], shades, picked) },
		}
		for _, shade := range shades {
			plot.tones = append(plot.tones, shade.tone)
		}
		if picked != "" {
			plot.tones, plot.line = []s.Color{toneOf(shades, picked), pnUnpicked}, pnArrow
		}
		pnDailyPlot(v, plot, nav)
	})
}

// pnShadeLegend names the colours by maker. The second one of a maker stands
// for all of its smaller models.
func pnShadeLegend(v *Screen, shades []modelShade) {
	for i, shade := range shades {
		if i > 0 && shades[i-1].maker == shade.maker {
			continue
		}
		ui.Row().Style(s.Align(s.Center), s.Gap(9), s.Shrink(1), s.MinWidth(0)).Children(func() {
			if shade.maker != "" {
				brandTint(shade.maker, 14, pnSub)
			}
			pnShadeName(v, shade)
			if i+1 < len(shades) && shades[i+1].maker == shade.maker {
				pnShadeName(v, shades[i+1])
			}
		})
	}
}

func pnShadeName(v *Screen, shade modelShade) {
	name := shortModel(shade.models[0])
	if len(shade.models) > 1 {
		name += Say(" 等", fmt.Sprintf(" +%d", len(shade.models)-1))
	}
	if shade.maker == "" {
		name = Say("其他", "Other")
	}
	tip := chartTip{head: v.chartName()}
	tip.addModels(shade.models, []modelShade{shade}, func(model string) int64 {
		var sum int64
		for _, d := range v.ModelDays {
			sum += d.By[model]
		}
		return sum
	})
	tip.over(pnSwatchName(shade.tone, name))
}

func pnSwatchName(tone s.Color, name string) ui.Element {
	return ui.Row().Style(s.Align(s.Center), s.Gap(6), s.Shrink(1), s.MinWidth(0)).Children(func() {
		ui.Box().Style(s.Width(8), s.Height(8), s.Shrink(0), s.Radius(1), s.Background(tone))
		pnText(name, 12, pnMute).Style(pnFit)
	})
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

// pnPickedLegend is the picked model with its own sum and highest day.
func pnPickedLegend(days []modelDay, model string, tone s.Color) {
	var sum, top int64
	var when string
	for _, d := range days {
		sum += d.By[model]
		if d.By[model] > top {
			top, when = d.By[model], d.At.Format(dayLayout())
		}
	}
	pnPickedName(model, tone)
	pnMoves.line("picked "+model, func() {
		pnLegendFigure(Amount(int64(len(days)), "天", "day"), pnTotal(sum), "")
		pnLegendFigure(Say("最高", "Highest"), pnTotal(top), when)
	})
}

func pnPickedName(model string, tone s.Color) {
	ui.Row().Style(s.Align(s.Center), s.Gap(9)).Children(func() {
		brandTint(modelLogo(model, ""), 14, pnSub)
		ui.Box().Style(s.Width(8), s.Height(8), s.Radius(1), s.Background(tone))
		pnText(model, 12, pnSub)
	})
}

func pnLegendFigure(name, value, note string) {
	ui.Row().Style(s.Align(s.Center), s.Gap(7)).Children(func() {
		pnText(name, 12, pnMute)
		pnDigitsText(value, 12, pnInk, s.Medium)
		if note != "" {
			pnDigitsText(note, 12, pnMute, s.Regular)
		}
	})
}

// pnModelDayTip names the largest models of a day, and always the picked one.
func pnModelDayTip(day modelDay, shades []modelShade, picked string) chartTip {
	tip := chartTip{head: day.At.Format(dayLayout()), sum: Say("没有记录", "No records")}
	if day.Total <= 0 {
		return tip
	}
	tip.sum = pnTotal(day.Total)
	models := []string{picked}
	if picked == "" {
		models = slices.SortedFunc(maps.Keys(day.By), func(a, b string) int {
			return cmp.Or(cmp.Compare(day.By[b], day.By[a]), strings.Compare(a, b))
		})
	}
	tip.addModels(models, shades, func(model string) int64 { return day.By[model] })
	return tip
}
