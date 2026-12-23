package pages

import (
	"slices"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Twelve weeks of activity, a column for each week from Monday.

const (
	pnHeatPitchX = 18
	pnHeatPitchY = 16
	pnHeatRound  = 1.4
	pnDaysInWeek = 7
)

func pnActivity(all []point) {
	ui.Column().Style(s.Width(pnHeatWidth), s.Shrink(0), s.Gap(14)).Children(func() {
		pnPlotTitle(Say("活跃度", "Activity"), nil)
		days := pnWholeWeeks(all)
		cuts := pnHeatCuts(days)
		weeks, levels := pnMoves.row("week ", slices.Repeat([]float32{1}, pnHeatWeeks)), heatLevels(days, cuts)
		ui.Box().Style(s.Width(pnHeatWidth), s.Height(pnPlotHeight+pnPlotFoot)).Label(Say("近 12 周活跃度", "Activity of the last 12 weeks")).
			Draw(func(p *ui.Painter, r ui.Rect) { pnDrawHeat(p, r, heat{days, nowAll(p, levels), nowAll(p, weeks)}) })
	})
}

// pnWholeWeeks keeps the last twelve weeks, from a Monday to today.
func pnWholeWeeks(days []point) []point {
	if len(days) == 0 {
		return nil
	}
	today := (int(days[len(days)-1].At.Weekday()) + pnDaysInWeek - 1) % pnDaysInWeek
	return days[max(0, len(days)-(pnHeatWeeks-1)*pnDaysInWeek-today-1):]
}

// pnHeatCuts splits the days that have a record into five even groups, so one
// extreme day does not flatten the rest.
func pnHeatCuts(days []point) []int64 {
	var totals []int64
	for _, d := range days {
		if d.Total > 0 {
			totals = append(totals, d.Total)
		}
	}
	if len(totals) == 0 {
		return nil
	}
	slices.Sort(totals)
	cuts := make([]int64, len(pnHeat)-1)
	for i := range cuts {
		cuts[i] = totals[(i+1)*len(totals)/len(pnHeat)]
	}
	return cuts
}

func pnHeatLevel(total int64, cuts []int64) int {
	level := 0
	for _, c := range cuts {
		if total >= c {
			level++
		}
	}
	return level
}

// heat is the activity of the days, and how much of each week shows.
type heat struct {
	days   []point
	levels []float32
	weeks  []float32
}

// heatLevels are the tones of the days, which a day goes through as its use
// grows. A day without use is one below the darkest.
func heatLevels(days []point, cuts []int64) []*move {
	out := make([]*move, len(days))
	for i, d := range days {
		level := float32(-1)
		if d.Total > 0 {
			level = float32(pnHeatLevel(d.Total, cuts))
		}
		out[i] = pnMoves.to("heat "+d.At.Format(time.DateOnly), level, level)
	}
	return out
}

// pnHeatTone is a tone of the scale or one between two of them.
func pnHeatTone(level float32) s.Color {
	low := int(max(level, 0))
	return pnHeat[low].Mix(pnHeat[min(low+1, len(pnHeat)-1)], max(level, 0)-float32(low))
}

func pnDrawHeat(p *ui.Painter, r ui.Rect, h heat) {
	for i := range h.days {
		x, y := r.X+float32(i/pnDaysInWeek)*pnHeatPitchX, r.Y+float32(i%pnDaysInWeek)*pnHeatPitchY
		shown, used := h.weeks[i/pnDaysInWeek], min(h.levels[i]+1, 1)
		if used < 1 {
			p.Fill(ui.Rect{X: x + 5, Y: y + 4, W: pnBlock, H: pnBlock}, pnOff.Alpha(shown*(1-used)), pnBlockRound)
		}
		if used > 0 {
			p.Fill(ui.Rect{X: x, Y: y, W: pnHeatPitchX - 2, H: pnHeatPitchY - 2}, pnHeatTone(h.levels[i]).Alpha(shown*used), pnHeatRound)
		}
	}
	for _, m := range pnMonthMarks(h.days) {
		p.Text(pnPlotLabel(p, m.name), r.X+float32(m.week)*pnHeatPitchX, r.Y+pnPlotHeight+9, pnMute)
	}
}

type monthMark struct {
	week int
	name string
}

// pnMonthMarks names a month under the first week that is mostly in it. A
// name that would run into the next one gives way to it.
func pnMonthMarks(days []point) []monthMark {
	const thursday, apart = 3, 2
	var out []monthMark
	var month time.Month
	for i := thursday; i < len(days); i += pnDaysInWeek {
		at := days[i].At
		if at.Month() == month {
			continue
		}
		month = at.Month()
		if n := len(out); n > 0 && i/pnDaysInWeek-out[n-1].week < apart {
			out = out[:n-1]
		}
		out = append(out, monthMark{week: i / pnDaysInWeek, name: at.Format(Say("1月", "Jan"))})
	}
	return out
}
