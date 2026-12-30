package pages

import (
	"cmp"
	"math"
	"slices"
	"time"

	s "github.com/egoist/mygo/style"

	"github.com/jinhuang712/tokenbit/src/index"
)

// speedLines has one model of each shade and the fastest one of the table, and
// the picked one on top.
func speedLines(v *Screen, picked string) []dayLine {
	if picked == "" {
		return usualSpeedLines(v)
	}
	return pickedSpeedLines(v, []string{picked})
}

// usualSpeedLines has no more lines than the chart of the usage has colours,
// since more cannot be followed. Each has a colour to itself.
func usualSpeedLines(v *Screen) []dayLine {
	shades := modelShades(v.ModelDays)
	timed := speedDays(v)
	var out []dayLine
	for _, shade := range shades {
		if shade.maker == "" && len(out) > 0 {
			continue // unknown and folded makers have one colour for all their models
		}
		if model := leadingModel(shade, timed, v.Line.litFrom); model != "" {
			out = append(out, dayLine{model, shade.tone, timed[model]})
		}
	}
	fastest := fastestTimed(speedRows(v.Models, pnModelPageRows), timed, v.Line.litFrom)
	if fastest == "" || hasLine(out, fastest) {
		return out
	}
	return joinFastest(out, dayLine{fastest, toneOf(shades, fastest), timed[fastest]})
}

// fastestTimed is the first model of the table that has a line in the picked
// range.
func fastestTimed(rows []index.ModelRow, timed map[string][]dayPoint, from int) string {
	for _, m := range rows {
		if points := timed[m.Model]; len(points) > 0 && points[len(points)-1].day >= from {
			return m.Model
		}
	}
	return ""
}

func hasLine(lines []dayLine, model string) bool {
	return slices.ContainsFunc(lines, func(l dayLine) bool { return l.name == model })
}

// joinFastest gives the fastest model a line beside those of its maker, in a
// colour of the maker that is free. Without one, or without room for a line
// more, it takes the place of the line that has its colour, or of the last one.
func joinFastest(lines []dayLine, fastest dayLine) []dayLine {
	full := len(lines) >= maxChartShades
	at := slices.IndexFunc(lines, func(l dayLine) bool { return l.tone == fastest.tone })
	if at < 0 && !full {
		return append(lines, fastest)
	}
	if at < 0 {
		at = len(lines) - 1
	}
	if tone, ok := freeTone(lineTones(lines), fastest.tone); ok && !full {
		fastest.tone = tone
		return slices.Insert(lines, at+1, fastest)
	}
	lines[at] = fastest
	return lines
}

func lineTones(lines []dayLine) []s.Color {
	out := make([]s.Color, len(lines))
	for i, l := range lines {
		out[i] = l.tone
	}
	return out
}

// pickedSpeedLines has the picked models on top of the others, which are gray.
func pickedSpeedLines(v *Screen, picked []string) []dayLine {
	usual, shades, timed := usualSpeedLines(v), modelShades(v.ModelDays), speedDays(v)
	var under, over []dayLine
	for _, line := range usual {
		if !slices.Contains(picked, line.name) {
			line.tone = pnUnpickedLine
			under = append(under, line)
		}
	}
	for _, model := range picked {
		if len(timed[model]) == 0 {
			continue
		}
		tone := toneOf(shades, model)
		if i := slices.IndexFunc(usual, func(l dayLine) bool { return l.name == model }); i >= 0 {
			tone = usual[i].tone
		}
		over = append(over, dayLine{model, tone, timed[model]})
	}
	for i, tone := range apartTones(lineTones(over)) {
		over[i].tone = tone
	}
	return append(under, over...)
}

// pointedSpeedLines leave only the line under the pointer in the legend its
// colour, on top.
func pointedSpeedLines(lines []dayLine, pointed legendEntry) []dayLine {
	at := slices.IndexFunc(lines, func(l dayLine) bool { return pointed == legendEntry{viewSpeed, l.name} })
	if at < 0 {
		return lines
	}
	var out []dayLine
	for i, line := range lines {
		if i != at {
			line.tone = pnUnpickedLine
			out = append(out, line)
		}
	}
	return append(out, lines[at])
}

// leadingModel is the largest model of a shade with a speed from a day on, or
// else the largest with any. On the chart of today, one that is timed today goes
// before a larger one of yesterday alone.
func leadingModel(shade modelShade, timed map[string][]dayPoint, from int) string {
	fallback := ""
	for _, model := range shade.models {
		points := timed[model]
		if len(points) == 0 {
			continue
		}
		if points[len(points)-1].day >= from {
			return model
		}
		if fallback == "" {
			fallback = model
		}
	}
	return fallback
}

func speedDays(v *Screen) map[string][]dayPoint {
	out := map[string][]dayPoint{}
	for _, d := range v.SpeedDays {
		out[d.Model] = append(out[d.Model], dayPoint{v.Line.find(d.At), d.TPS})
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
