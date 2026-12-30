package pages

import (
	"cmp"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/tokenbit/src/index"
)

// The speed of the models: a line for each of the large ones by the day or the
// hour, then a table of the slowest, usual and fastest hours in the range.

var pnSpeedMeaning = words{
	"输出 Token 数 ÷ 从首个输出到最后一个输出的时长\n包括思考和工具调用，不包括等待时间",
	"Output tokens ÷ the time from the first output to the last\nWith thinking and tool calls, without the wait",
}

func pnModelSpeeds(v *Screen, page *modelPage, nav func(Selection)) {
	rows, usual := speedRows(v.Models, pnModelPageRows), usualSpeedLines(v)
	choice, lines := speedChoice(v, page, rows)
	pnSpeedDays(v, speedChart{usual, lines, choice.lit, page}, nav)
	if len(rows) == 0 && !choice.some() {
		pnNoNote()
	} else {
		pnModelNoteLine(page, choice, speedNote(v, rows, lines, choice))
	}
	empty := Say("所选时间内没有可计时的回复", "No timed replies in this range")
	if v.timed() {
		empty = Say("可计时的回复较少，暂不统计", "Too few timed replies to compare")
	}
	table := modelTable{
		rows: rows, sub: v.Select.Subscription.One(), height: pnModelPageRow, shown: pnModelPageRows,
		columns: speedColumns, lead: averageColumn.key, tip: speedCard, empty: empty, part: drawnPart(rows, lines),
		restTip: func(m index.ModelRow) string { return pnSpeed(m.Writing.TPS) },
		tone: func(model string) (s.Color, bool) {
			i := slices.IndexFunc(lines, func(l dayLine) bool { return l.name == model })
			if i < 0 {
				return s.Color{}, false
			}
			return lines[i].tone, true
		},
	}
	if len(rows) <= pnModelPageRows+1 { // or else the little used ones come after the others
		table.comes.column = averageColumn.key
	}
	table.pickable(page, choice, page.speed).draw()
}

func pnSpeedDays(v *Screen, c speedChart, nav func(Selection)) {
	ui.Column().Style(s.Width(s.Fill), s.Shrink(0), s.Gap(14)).Children(func() {
		pnPlotTitle("gauge", v.Line.per(words{"每小时速度", "Hourly speed"}, words{"每日速度", "Daily speed"}), func() {
			pnText(Say("每秒 Token", "tokens/s"), 12, pnMute).Style(s.NoWrap(true), s.Margin(0, 0, 0, -12)).Tooltip(pnSpeedMeaning.String())
			c.legend(v).draw(c.lit)
		})
		if len(c.lines) == 0 {
			pnText(v.noSpeeds(), 13, pnMute)
			return
		}
		shows := func(day int) bool {
			return slices.ContainsFunc(c.lines, func(l dayLine) bool { _, ok := l.at(day); return ok })
		}
		plot := linePlot{
			line: v.Line, label: plainFigure,
			about:   v.aboutPlot(v.Line.per(words{"每小时速度", ": hourly speed"}, words{"每日速度", ": daily speed"})),
			drawing: fmt.Sprint(v.Select.timeRange, v.Line.hourly),
		}
		first := pnFocus.next
		ui.Dynamic(func() {
			pnFocus.next = first // the legend makes the chart anew
			plot.lines, plot.brush = pointedSpeedLines(c.lines, c.page.lit.Get()), newDayBrush(v, shows, nav)
			plot.show(func(day int) chartTip { return speedDayTip(v.Line.head(day), c.lines, day) })
		})
	})
}

// pnFewByHour stands where the hours have too few replies to tell a speed, and
// pnFewByDay where the days do.
var (
	pnFewByHour = words{"每小时的回复较少，未按小时统计", "Too few replies per hour to compare the hours"}
	pnFewByDay  = words{"每天的回复较少，未按天统计", "Too few replies per day to compare the days"}
)

// timed reports a range with replies that have a time, which can still be too
// few to tell a speed.
func (v *Screen) timed() bool {
	return slices.ContainsFunc(v.Models, func(m index.ModelRow) bool { return m.Writing != nil })
}

// noSpeeds says why there is no line.
func (v *Screen) noSpeeds() string {
	if v.timed() {
		return v.Line.per(pnFewByHour, pnFewByDay)
	}
	return v.about(Say("没有可计时的回复", ": no timed replies"))
}

// speedDayTip lists the models that a day has a speed for, the fastest first.
func speedDayTip(head string, lines []dayLine, i int) chartTip {
	tip := chartTip{head: head}
	fastest := slices.Clone(lines)
	slices.SortStableFunc(fastest, func(a, b dayLine) int {
		x, _ := a.at(i)
		y, _ := b.at(i)
		return cmp.Compare(y, x)
	})
	for _, l := range fastest {
		if tps, ok := l.at(i); ok {
			tip.rows = append(tip.rows, tipRow{tone: l.tone, name: l.name, value: pnSpeed(tps)})
		}
	}
	if len(tip.rows) == 0 {
		tip.sum = Say("暂无速度数据", "No speed figure")
	}
	return tip
}

func plainFigure(v float64) string { return strconv.FormatFloat(v, 'f', -1, 64) }

func pnSpeed(tps float64) string { return fmt.Sprint(int(math.Round(tps))) }

// hourlyColumn is a figure of the hours of a model, which a model with few
// replies in each hour has none of.
func hourlyColumn(key string, name words, pick func(*index.HourlySpeed) float64) modelColumn {
	return speedColumn(key, name, func(w *index.WritingSpeed) *float64 {
		if w.Hourly == nil {
			return nil
		}
		speed := pick(w.Hourly)
		return &speed
	})
}

func speedColumn(key string, name words, pick func(*index.WritingSpeed) *float64) modelColumn {
	value := func(m index.ModelRow) *float64 { return pick(m.Writing) }
	return modelColumn{
		key: key, name: name, value: value, apart: pnSpeed, step: 1,
		text: func(m index.ModelRow) string {
			if tps := value(m); tps != nil {
				return pnSpeed(*tps)
			}
			return "—"
		},
	}
}

var (
	averageColumn = speedColumn("average", words{"平均", "Average"}, func(w *index.WritingSpeed) *float64 { return &w.TPS })
	speedColumns  = []modelColumn{
		hourlyColumn("low", words{"最低", "Lowest"}, func(h *index.HourlySpeed) float64 { return h.Min }),
		hourlyColumn("high", words{"最高", "Highest"}, func(h *index.HourlySpeed) float64 { return h.Max }),
		hourlyColumn("median", words{"中位", "Median"}, func(h *index.HourlySpeed) float64 { return h.Median }),
		averageColumn,
		hourlyColumn("latest", words{"最新", "Latest"}, func(h *index.HourlySpeed) float64 { return h.Latest }),
	}
)

// speedTip says what the figures of a row rest on, and what they leave out.
func speedTip(m index.ModelRow) string {
	w := m.Writing
	lines := []string{fmt.Sprintf(Say("%s 次回复，输出 %s Token，用时 %s", "Replies: %s, with %s output tokens in %s"), pnComma(int64(w.Replies)), pnTotal(w.Tokens), pnLength(time.Duration(w.Millis)*time.Millisecond))}
	if w.Hourly != nil {
		lines = append(lines, fmt.Sprintf(Say("共统计 %d 个小时，最新为 %s", "Hours compared: %d, the latest %s"), w.Hourly.Hours, w.Hourly.At.Local().Format(Say("01/02 15 点", minuteLayout()))))
	} else {
		lines = append(lines, pnFewByHour.String())
	}
	return strings.Join(append(lines, speedGaps(w)...), "\n")
}

// speedGaps says what the figures of a model leave out.
func speedGaps(w *index.WritingSpeed) []string {
	var lines []string
	if w.LeftOut > 0 {
		lines = append(lines, fmt.Sprintf(Say("%s 次回复的计时与平时相差 4 倍以上，未计入", "Replies left out: %s, timed over 4 times off the usual"), pnComma(int64(w.LeftOut))))
	}
	if missing := 1 - w.Share; missing >= .05 {
		lines = append(lines, fmt.Sprintf(Say("%.0f%% 的输出未计入，主要原因是缺少开始时间", "%.0f%% of the output is left out, mostly for want of a start time"), missing*100))
	}
	return lines
}

// speedCard shows what speedTip says.
func speedCard(m index.ModelRow) tipCard {
	w, c := m.Writing, newModelCard(m, speedTip(m))
	c.add(tipLine{pair: []tipLine{
		{icon: "request", tint: pnMarkInk, name: Say("回复数", "Replies"), value: pnComma(int64(w.Replies))},
		{icon: "output", tint: pnMarkInk, name: Say("输出 Token", "Output tokens"), value: pnTotal(w.Tokens)},
	}})
	lines := []tipLine{{icon: "latest", name: Say("输出用时", "Time writing"), value: pnLength(time.Duration(w.Millis) * time.Millisecond)}}
	var notes []tipLine
	if w.Hourly != nil {
		at := w.Hourly.At.Local()
		lines = append(lines,
			tipLine{icon: "bars", name: Say("统计小时数", "Hours compared"), value: pnComma(int64(w.Hourly.Hours))},
			tipLine{icon: "calendar", name: Say("最新一小时", "Latest hour"), value: tipDate(at) + " " + at.Format("15:04")},
		)
	} else {
		notes = append(notes, tipNote(pnFewByHour.String()))
	}
	for _, gap := range speedGaps(w) {
		notes = append(notes, tipNote(gap))
	}
	c.add(lines...)
	c.add(notes...)
	return c
}

// pnLength writes a length of time in its two largest units.
func pnLength(d time.Duration) string {
	switch hours, minutes := int(d.Hours()), int(d.Minutes()); {
	case hours > 0:
		return fmt.Sprintf(Say("%d 小时 %d 分", "%d h %d min"), hours, minutes%60)
	case minutes > 0:
		return fmt.Sprintf(Say("%d 分 %d 秒", "%d min %d s"), minutes, int(d.Seconds())%60)
	}
	return fmt.Sprintf(Say("%.1f 秒", "%.1f s"), d.Seconds())
}
