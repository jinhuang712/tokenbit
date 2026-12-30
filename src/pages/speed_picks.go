package pages

import (
	"fmt"
	"slices"

	"github.com/jinhuang712/tokenbit/src/index"
)

// What is picked on the page of the speeds, and what the chart says of it.

// speedChoice is what is picked, and the lines of the chart for it. A model that
// has no line is told in the notes, and leaves the chart as it is.
func speedChoice(v *Screen, page *modelPage, rows []index.ModelRow) (modelChoice, []dayLine) {
	timed := speedDays(v)
	c, drawn := pickedSpeeds(v, page, rows, timed)
	c.beside = page.beside.Get()
	alone := page.alone.Get()
	if len(c.rows) == 0 && alone.view == viewSpeed && len(timed[alone.model]) > 0 {
		drawn = []string{alone.model}
	}
	if len(drawn) == 0 {
		return c, usualSpeedLines(v)
	}
	lines := pickedSpeedLines(v, drawn)
	c.lit = lineShades(lines[len(lines)-len(drawn):])
	return c, lines
}

// pickedSpeeds tells which of the picked models have a row, and which of these
// a line.
func pickedSpeeds(v *Screen, page *modelPage, rows []index.ModelRow, timed map[string][]dayPoint) (c modelChoice, drawn []string) {
	for _, model := range page.picked.Get() {
		inTable := slices.ContainsFunc(rows, func(m index.ModelRow) bool { return m.Model == model })
		if inTable {
			c.rows = append(c.rows, model)
		}
		if inTable && len(timed[model]) > 0 {
			drawn = append(drawn, model)
		} else if hasModel(v, model) {
			c.notes = append(c.notes, v.noLine(model))
		}
	}
	return c, drawn
}

// noLine says why a picked model is not in the chart.
func (v *Screen) noLine(model string) string {
	why := Say("没有可计时的回复，未绘制", "no timed replies, so not drawn")
	i := slices.IndexFunc(v.Models, func(m index.ModelRow) bool { return m.Model == model })
	switch w := v.Models[i].Writing; {
	case w != nil && w.Replies < fewestReplies:
		why = Say("可计时的回复较少，未绘制", "too few timed replies to draw")
	case w != nil:
		why = v.Line.per(words{"每小时的回复较少，未绘制", "too few replies per hour to draw"}, words{"每天的回复较少，未绘制", "too few replies per day to draw"})
	}
	return model + Say("：", ": ") + why
}

// speedNote says why a picked model has no line, or what stands out in the
// chart, or else what the chart and the table do not share.
func speedNote(v *Screen, rows []index.ModelRow, lines []dayLine, c modelChoice) string {
	if len(c.notes) > 0 {
		return joinNotes(c.notes)
	}
	if n := len(c.lit); n > 0 && len(lines) > n {
		return litNote(n, len(lines)-n)
	}
	return usualSpeedNote(v, rows, lines)
}

func usualSpeedNote(v *Screen, rows []index.ModelRow, lines []dayLine) string {
	var said []string
	if early := len(lines) - drawnRows(rows, lines); early > 0 {
		said = append(said, Say("图中另有 ", "")+Amount(int64(early), "个模型", "model")+Say("只在今天之前有数据", " in the chart with data only from before today"))
	}
	if untimed := len(v.Models) - len(rows); untimed > 0 {
		said = append(said, Say("另有 ", "")+Amount(int64(untimed), "个模型", "model")+Say("计时数据不足，未列出", " not listed: too little timing data"))
	}
	return joinNotes(said)
}

// drawnRows counts the models of the table that have a line in the chart.
func drawnRows(rows []index.ModelRow, lines []dayLine) (n int) {
	for _, m := range rows {
		if hasLine(lines, m.Model) {
			n++
		}
	}
	return n
}

// drawnPart is how much of the table the chart draws, empty for all of it. With
// none of it there, the chart or the line under it says why.
func drawnPart(rows []index.ModelRow, lines []dayLine) string {
	n := drawnRows(rows, lines)
	if n == 0 || n == len(rows) {
		return ""
	}
	return fmt.Sprintf(Say("图中显示 %d / %d", "%d of %d plotted"), n, len(rows))
}

// speedChart is the speed by model: the usual lines, and those that show now.
type speedChart struct {
	usual, lines []dayLine
	lit          []modelShade
	page         *modelPage
}

func lineShades(lines []dayLine) []modelShade {
	out := make([]modelShade, len(lines))
	for i, l := range lines {
		out[i] = modelShade{chartMaker(l.name), l.tone, []string{l.name}}
	}
	return out
}

func (c speedChart) legend(v *Screen) modelLegend {
	return modelLegend{
		view: viewSpeed, shades: lineShades(c.usual), page: c.page,
		hasRow: func(model string) bool { return v.speedOf(model) != nil },
		tip: func(shade modelShade) chartTip {
			tip := chartTip{head: Say("平均速度", "Average speed"), rows: []tipRow{{tone: shade.tone, name: shade.models[0], value: "—"}}}
			if w := v.speedOf(shade.models[0]); w != nil {
				tip.rows[0].value = pnSpeed(w.TPS)
			}
			return tip
		},
	}
}

// speedOf is the speed in the row of a model, nil where it has no row.
func (v *Screen) speedOf(model string) *index.WritingSpeed {
	for _, m := range v.Models {
		if m.Model == model && m.Writing != nil && m.Writing.Replies >= fewestReplies {
			return m.Writing
		}
	}
	return nil
}
