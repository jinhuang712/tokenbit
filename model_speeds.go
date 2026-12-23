package main

import (
	"cmp"
	"math"
	"slices"
	"time"

	s "github.com/egoist/mygo/style"

	"github.com/jinhuang712/tokenbit/internal/index"
)

// pnLineTones are the colours that are too dark for a thin line.
var pnLineTones = map[s.Color]s.Color{
	pnTools[toolClaude]: s.Hex("#b3765f"),
	pnTools[toolGoogle]: s.Hex("#6d86bd"),
}

// speedLines are the two largest models of each maker, and the picked one on
// top. More lines than that cannot be followed.
func speedLines(v *screen, picked string) []dayLine {
	shades := modelShades(v.ModelDays)
	timed := speedDays(v)
	var out []dayLine
	add := func(model string) {
		tone := toneOf(shades, model)
		if bright, ok := pnLineTones[tone]; ok {
			tone = bright
		}
		out = append(out, dayLine{model, tone, timed[model]})
	}
	for _, shade := range shades {
		if shade.maker == "" && len(out) > 0 {
			continue // models without a maker have one colour for all
		}
		if i := slices.IndexFunc(shade.models, func(m string) bool { return len(timed[m]) > 0 }); i >= 0 {
			add(shade.models[i])
		}
	}
	if picked == "" {
		return out
	}
	out = slices.DeleteFunc(out, func(l dayLine) bool { return l.name == picked })
	for i := range out {
		out[i].tone = pnUnpickedLine
	}
	if len(timed[picked]) > 0 {
		add(picked)
	}
	return out
}

func speedDays(v *screen) map[string][]dayPoint {
	first, last := v.chart()
	out := map[string][]dayPoint{}
	for _, d := range v.SpeedDays {
		if day := daysBetween(first, d.Day); day >= 0 && !d.Day.After(last) {
			out[d.Model] = append(out[d.Model], dayPoint{day, d.TPS})
		}
	}
	return out
}

// fewestReplies is what an average needs before it says something.
const fewestReplies = 5

// speedRows lists the models that can be timed. The largest come first, and
// among them the fastest, so a model that was barely used does not lead.
func speedRows(models []index.ModelRow, shown int) []index.ModelRow {
	out := slices.DeleteFunc(slices.Clone(models), func(m index.ModelRow) bool {
		return m.Writing == nil || m.Writing.Replies < fewestReplies
	})
	fastest := func(rows []index.ModelRow) {
		slices.SortStableFunc(rows, func(a, b index.ModelRow) int { return cmp.Compare(b.Writing.TPS, a.Writing.TPS) })
	}
	if len(out) <= shown+1 {
		fastest(out)
		return out
	}
	fastest(out[:shown])
	fastest(out[shown:])
	return out
}

// daysBetween counts the midnights between two of them. A day can have 23 or
// 25 hours.
func daysBetween(from, to time.Time) int { return int(math.Round(to.Sub(from).Hours() / hoursPerDay)) }
