package pages

import (
	"cmp"
	"slices"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"

	"github.com/jinhuang712/tokenbit/src/index"
)

// modelDay is what each model used on one day or in one hour.
type modelDay struct {
	At    time.Time
	Total int64
	By    map[string]int64
}

// modelDays joins the quarter hours of the range along a line.
func modelDays(groups []index.Group, line timeline) []modelDay {
	out := make([]modelDay, len(line.starts))
	for i, start := range line.starts {
		out[i] = modelDay{At: start, By: map[string]int64{}}
	}
	for _, g := range groups {
		if g.Total > 0 {
			day := &out[line.find(g.Last)]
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

// modelShade is a colour of the chart and the models that wear it. The last
// shade of a maker stands for all of its smaller models.
type modelShade struct {
	maker  string // the logo, empty for makers without colours of their own
	tone   s.Color
	models []string // the largest first
}

// maxChartShades is how many colours the makers share. Each has at least one,
// so there are no more makers than that either.
const maxChartShades = 6

// modelShades splits the models of the days by maker and size.
func modelShades(days []modelDay) []modelShade {
	sums, used := dayModelSums(days)
	makers := assignBuckets(used)
	models := modelsByMaker(sums, makers)
	counts := shadeCounts(makers, used, models)
	var out []modelShade
	for _, m := range makers {
		mine, bucket, last := models[m.maker], pnBuckets[m.bucket], counts[m.maker]-1
		for i := range last {
			out = append(out, modelShade{m.maker, bucket.variance(i), mine[i : i+1]})
		}
		out = append(out, modelShade{m.maker, bucket.variance(last), mine[last:]})
	}
	return out
}

func dayModelSums(days []modelDay) (sums, used map[string]int64) {
	sums, used = map[string]int64{}, map[string]int64{}
	for _, d := range days {
		for model, n := range d.By {
			if n <= 0 {
				continue
			}
			sums[model] += n
			used[chartMaker(model)] += n
		}
	}
	return sums, used
}

func modelsByMaker(sums map[string]int64, makers []makerBucket) map[string][]string {
	models := map[string][]string{}
	for _, model := range largestFirst(sums) {
		maker := chartMaker(model)
		if !slices.ContainsFunc(makers, func(m makerBucket) bool { return m.maker == maker }) {
			maker = ""
		}
		models[maker] = append(models[maker], model)
	}
	return models
}

// shadeCounts shares the colours out, one at a time and to the largest maker
// first. One or two makers can have three each, more makers two.
func shadeCounts(makers []makerBucket, used map[string]int64, models map[string][]string) map[string]int {
	counts := map[string]int{}
	var named []string
	for _, m := range makers {
		counts[m.maker] = 1
		if m.maker != "" {
			named = append(named, m.maker)
		}
	}
	most := 2
	if len(named) <= 2 {
		most = 3
	}
	left := maxChartShades - len(named)
	slices.SortStableFunc(named, func(a, b string) int { return cmp.Compare(used[b], used[a]) })
	for range most - 1 {
		for _, maker := range named {
			if left > 0 && counts[maker] < len(models[maker]) {
				counts[maker]++
				left--
			}
		}
	}
	return counts
}

// chartMaker is the logo of a model's maker, empty for one that is not known.
func chartMaker(model string) string {
	if maker := modelLogo(model, ""); maker != "ui/model" {
		return maker
	}
	return ""
}

// shortModel drops the maker from a name that stands beside its logo. GLM is
// not the name of its maker, so it stays.
func shortModel(model string) string {
	for _, maker := range []string{"claude-", "gpt-", "gemini-", "deepseek-", "kimi-", "minimax-", "qwen-", "grok-", "mimo-"} {
		if rest, ok := strings.CutPrefix(model, maker); ok && rest != "" {
			return rest
		}
	}
	return model
}

// used is what the models of a colour used on a day.
func (m modelShade) used(day modelDay) (sum int64) {
	for _, model := range m.models {
		sum += day.By[model]
	}
	return sum
}

// split is what each shade used on a day. What is picked stands below all the
// rest, which is one part.
func (d modelDay) split(shades, lit []modelShade) []int64 {
	if len(lit) > 0 {
		shades = lit
	}
	out, rest := make([]int64, len(shades), len(shades)+1), d.Total
	for i, shade := range shades {
		out[i] = shade.used(d)
		rest -= out[i]
	}
	if len(lit) > 0 {
		out = append(out, rest)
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
