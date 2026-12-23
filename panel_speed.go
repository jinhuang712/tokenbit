package main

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

	"github.com/jinhuang712/tokenbit/internal/index"
)

// The speed of the models: a line for each of the large ones day by day, then
// a table of the slowest, usual and fastest hours in the range.

var pnSpeedMeaning = words{
	"输出 Token ÷ 从第一个输出到最后一个输出的时间\n含思考和工具调用，不含等待",
	"Output tokens ÷ the time from the first output to the last\nWith thinking and tool calls, without the wait",
}

func pnModelSpeeds(v *screen, page *modelPage, nav func(selection)) {
	picked := page.picked.Get()
	lines := speedLines(v, picked)
	if picked != "" && (len(lines) == 0 || lines[len(lines)-1].name != picked) {
		picked = ""
		lines = speedLines(v, "")
	}
	pnSpeedDays(v, lines, picked, nav)
	pnSpace(18)
	table := modelTable{
		rows: speedRows(v.Models, pnModelPageRows), sub: v.Select.Subscription, height: pnModelPageRow, shown: pnModelPageRows,
		columns: []func(){pnColumnName("low", say("最低", "Lowest")), pnColumnName("high", say("最高", "Highest")), pnColumnName("middle", say("中位", "Median")), pnColumnName("average", say("平均", "Average")), pnColumnName("latest", say("最新", "Latest"))},
		cells:   speedCells, tip: speedTip, empty: say("这段时间没有可以计时的回复", "No timed replies in this range"),
		restTip: func(m index.ModelRow) string { return m.Model + "  " + pnSpeed(m.Writing.TPS) },
	}
	table.pickable(page, picked).draw()
}

func pnSpeedDays(v *screen, lines []dayLine, picked string, nav func(selection)) {
	ui.Column().Style(s.Width(s.Fill), s.Shrink(0), s.Gap(14)).Children(func() {
		pnPlotTitle(say("每日速度", "Daily speed"), func() {
			pnText(say("每秒 Token", "tokens/s"), 12, pnMute).Style(s.NoWrap(true), s.Margin(0, 0, 0, -12)).Tooltip(pnSpeedMeaning.String())
			if picked != "" {
				pnPickedName(picked, lines[len(lines)-1].tone)
				return
			}
			pnSpeedLegend(lines)
		})
		if len(lines) == 0 {
			pnText(v.chartName()+say("没有可以计时的回复", ": no timed replies"), 13, pnMute)
			return
		}
		plot := linePlot{lines: lines, label: plainFigure, about: v.chartName() + say("每日速度", ": daily speed"), lit: v.lit()}
		for _, d := range v.ModelDays {
			plot.days = append(plot.days, d.At)
		}
		plot.brush = newDayBrush(plot.days, v, nav)
		plot.show(func(day int) chartTip { return speedDayTip(plot.days[day], lines, day) })
	})
}

// pnSpeedLegend names the lines, those of one maker behind its logo.
func pnSpeedLegend(lines []dayLine) {
	for len(lines) > 0 {
		maker := chartMaker(lines[0].name)
		n := slices.IndexFunc(lines, func(l dayLine) bool { return chartMaker(l.name) != maker })
		if n < 0 {
			n = len(lines)
		}
		ui.Row().Style(s.Align(s.Center), s.Gap(9), s.Shrink(0)).Children(func() {
			if maker != "" {
				brandTint(maker, 14, pnSub)
			}
			for _, l := range lines[:n] {
				pnSwatchName(l.tone, shortModel(l.name))
			}
		})
		lines = lines[n:]
	}
}

// speedDayTip lists the models that a day has a speed for, the fastest first.
func speedDayTip(day time.Time, lines []dayLine, i int) chartTip {
	tip := chartTip{head: day.Format(dayLayout())}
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
		tip.sum = say("没有可以计时的回复", "No timed replies")
	}
	return tip
}

func plainFigure(v float64) string { return strconv.FormatFloat(v, 'f', -1, 64) }

func pnSpeed(tps float64) string { return fmt.Sprint(int(math.Round(tps))) }

func speedCells(m index.ModelRow) []func() {
	hourly := func(pick func(*index.HourlySpeed) float64) func() {
		if m.Writing.Hourly == nil {
			return quietCell("—")
		}
		return quietCell(pnSpeed(pick(m.Writing.Hourly)))
	}
	return []func(){
		hourly(func(h *index.HourlySpeed) float64 { return h.Min }),
		hourly(func(h *index.HourlySpeed) float64 { return h.Max }),
		hourly(func(h *index.HourlySpeed) float64 { return h.Median }),
		func() { pnDigitsText(pnSpeed(m.Writing.TPS), 13, pnInk, s.Medium) },
		hourly(func(h *index.HourlySpeed) float64 { return h.Latest }),
	}
}

// speedTip says what the figures of a row rest on, and what they leave out.
func speedTip(m index.ModelRow) string {
	w := m.Writing
	lines := []string{fmt.Sprintf(say("%s 次回复，输出 %s Token，用时 %s", "Replies: %s, with %s output tokens in %s"), pnComma(int64(w.Replies)), pnTotal(w.Tokens), pnLength(time.Duration(w.Millis)*time.Millisecond))}
	if w.Hourly != nil {
		lines = append(lines, fmt.Sprintf(say("按 %d 个小时比较，最新是 %s", "Hours compared: %d, the latest %s"), w.Hourly.Hours, w.Hourly.At.Local().Format(say("01/02 15 点", minuteLayout()))))
	} else {
		lines = append(lines, say("每小时的回复太少，没有按小时比较", "Too few replies per hour to compare the hours"))
	}
	if w.LeftOut > 0 {
		lines = append(lines, fmt.Sprintf(say("%s 次回复的计时与平时相差 4 倍以上，没有计入", "Replies left out: %s, timed over 4 times off the usual"), pnComma(int64(w.LeftOut))))
	}
	if missing := 1 - w.Share; missing >= .05 {
		lines = append(lines, fmt.Sprintf(say("%.0f%% 的输出没有计入，多数缺少开始时间", "%.0f%% of the output is left out, mostly for want of a start time"), missing*100))
	}
	return strings.Join(lines, "\n")
}

// pnLength writes a length of time in its two largest units.
func pnLength(d time.Duration) string {
	switch hours, minutes := int(d.Hours()), int(d.Minutes()); {
	case hours > 0:
		return fmt.Sprintf(say("%d 小时 %d 分", "%d h %d min"), hours, minutes%60)
	case minutes > 0:
		return fmt.Sprintf(say("%d 分 %d 秒", "%d min %d s"), minutes, int(d.Seconds())%60)
	}
	return fmt.Sprintf(say("%.1f 秒", "%.1f s"), d.Seconds())
}
