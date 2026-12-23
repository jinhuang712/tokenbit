package pages

import (
	"cmp"
	"slices"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"

	"github.com/jinhuang712/tokenbit/src/index"
)

// modelDay is what each model used on one day.
type modelDay struct {
	At    time.Time
	Total int64
	By    map[string]int64
}

// modelDays joins quarter hours into the days of the chart.
func modelDays(groups []index.Group, first, last time.Time) []modelDay {
	out := make([]modelDay, daysBetween(first, last)+1)
	at := map[time.Time]*modelDay{}
	for i := range out {
		out[i] = modelDay{At: first.AddDate(0, 0, i), By: map[string]int64{}}
		at[out[i].At] = &out[i]
	}
	for _, g := range groups {
		if day := at[index.Midnight(g.Last.Local())]; day != nil {
			day.Total += g.Total
			day.By[g.Model] += g.Total
		}
	}
	return out
}

// modelUse lists the models that used tokens, the largest first.
func modelUse(groups []index.Group) []index.ModelRow {
	var out []index.ModelRow
	for _, g := range groups {
		if g.Total > 0 {
			out = append(out, index.ModelRow{Model: g.Key, Summary: g.Summary})
		}
	}
	slices.SortStableFunc(out, func(a, b index.ModelRow) int { return cmp.Compare(b.Total, a.Total) })
	return out
}

// modelShade is a colour of the chart and the models that wear it. A maker
// has two: one for its largest model, and one for its others.
type modelShade struct {
	maker  string // the logo, empty for makers without one here
	tone   s.Color
	models []string // the largest first
}

// makerTones are the two colours of a maker, in the order they stack.
var makerTones = []struct {
	maker string
	tones [2]s.Color
}{
	{"claude", [2]s.Color{pnTools[toolClaude], s.Hex("#e0bba9")}},
	{"openai", [2]s.Color{pnTools[toolChatGPT], s.Hex("#e9f2ec")}},
	{"gemini", [2]s.Color{pnTools[toolGoogle], s.Hex("#b9c6e6")}},
	{"", [2]s.Color{pnTools[toolOpenCode], pnTools[toolOpenCode]}},
}

// modelShades splits the models of the days by maker and size.
func modelShades(days []modelDay) []modelShade {
	sums := map[string]int64{}
	for _, d := range days {
		for model, n := range d.By {
			sums[model] += n
		}
	}
	var out []modelShade
	for _, m := range makerTones {
		models := modelsOf(m.maker, sums)
		if len(models) == 0 {
			continue
		}
		if m.maker == "" {
			out = append(out, modelShade{"", m.tones[0], models})
			continue
		}
		out = append(out, modelShade{m.maker, m.tones[0], models[:1]})
		if len(models) > 1 {
			out = append(out, modelShade{m.maker, m.tones[1], models[1:]})
		}
	}
	return out
}

// modelsOf lists the models of a maker, the largest first.
func modelsOf(maker string, sums map[string]int64) []string {
	var out []string
	for model := range sums {
		if chartMaker(model) == maker {
			out = append(out, model)
		}
	}
	slices.SortFunc(out, func(a, b string) int {
		return cmp.Or(cmp.Compare(sums[b], sums[a]), strings.Compare(a, b))
	})
	return out
}

// chartMaker is the maker of a model that has its own colours in the chart.
func chartMaker(model string) string {
	switch maker := modelLogo(model, ""); maker {
	case "claude", "openai", "gemini":
		return maker
	}
	return ""
}

// shortModel drops the maker from a name that stands beside its logo.
func shortModel(model string) string {
	for _, maker := range []string{"claude-", "gpt-", "gemini-"} {
		if rest, ok := strings.CutPrefix(model, maker); ok {
			return rest
		}
	}
	return model
}

// split is what each shade used on a day. A picked model stands alone below
// everything else.
func (d modelDay) split(shades []modelShade, picked string) []int64 {
	if picked != "" {
		return []int64{d.By[picked], d.Total - d.By[picked]}
	}
	out := make([]int64, len(shades))
	for i, shade := range shades {
		for _, model := range shade.models {
			out[i] += d.By[model]
		}
	}
	return out
}

func toneOf(shades []modelShade, model string) s.Color {
	for _, shade := range shades {
		if slices.Contains(shade.models, model) {
			return shade.tone
		}
	}
	return pnQuotaInk
}
