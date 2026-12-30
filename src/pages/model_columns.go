package pages

import (
	"fmt"
	"math"
	"slices"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/tokenbit/src/index"
)

const (
	pnModelGap  = 26 // the row of how far two models are apart
	pnShareWide = 27 // of a share beside its figure, so that the figures line up
	pnSwatch    = 8
)

// modelColumn is a figure that each row of a table has.
type modelColumn struct {
	key   string
	name  words
	value func(index.ModelRow) *float64 // to go by, nil where a model has none
	text  func(index.ModelRow) string
	apart func(float64) string     // a difference without its sign
	step  float64                  // that text rounds to, 0 where differences are not rounded first
	sum   func(stats) string       // of all models, nil without
	lower func(index.Summary) bool // the figure leaves something out, nil where none does
	whole float64                  // what a share is of, 0 without shares
}

var (
	requestColumn = modelColumn{
		key: "requests", name: words{"请求数", "Requests"},
		value: func(m index.ModelRow) *float64 { value := float64(m.Count); return &value },
		text:  func(m index.ModelRow) string { return pnComma(m.Count) },
		apart: func(n float64) string { return pnComma(int64(n)) },
		sum:   func(t stats) string { return pnComma(t.Requests) },
	}
	tokenColumn = modelColumn{
		key: "tokens", name: words{"Token", "Tokens"},
		value: func(m index.ModelRow) *float64 { value := float64(m.Total); return &value },
		text:  func(m index.ModelRow) string { return pnTotal(m.Total) },
		apart: func(n float64) string { return pnTotal(int64(n)) },
		sum:   func(t stats) string { return pnTotal(t.Token) },
	}
	valueColumn = modelColumn{
		key: "value", name: words{"等价估值", "API value"},
		value: func(m index.ModelRow) *float64 { return m.Estimate },
		text:  func(m index.ModelRow) string { return pnMoney(m.Estimate) },
		apart: func(n float64) string { return pnMoney(&n) },
		sum:   func(t stats) string { return pnMoney(t.USD) },
		lower: func(m index.Summary) bool { return m.Priced > 0 && m.Priced < m.Count },
	}
	cacheColumn = modelColumn{
		key: "cache", name: words{"缓存命中", "Cache hits"},
		value: func(m index.ModelRow) *float64 { return m.CacheHit },
		text:  func(m index.ModelRow) string { return pnFrac(m.CacheHit) },
		apart: func(n float64) string { return fmt.Sprintf(Say("%.1f 个百分点", "%.1f pts"), 100*n) },
		step:  .001,
		sum:   func(t stats) string { return pnFrac(t.Hit) },
	}
	outputColumn = modelColumn{
		key: "output", name: words{"输出", "Output"},
		value: func(m index.ModelRow) *float64 { value := float64(m.Output); return &value },
		text:  func(m index.ModelRow) string { return pnTotal(m.Output) },
		apart: func(n float64) string { return pnTotal(int64(n)) },
		sum:   func(t stats) string { return pnTotal(t.Output) },
	}
)

// sharesOf has the figures of a column tell their part of a whole, unless
// that is nothing or not known.
func (c modelColumn) sharesOf(whole float64) modelColumn {
	c.whole = whole
	return c
}

// analysisColumns are those of the usage with the shares of the range.
func analysisColumns(t stats) []modelColumn {
	usd := 0.
	if t.USD != nil {
		usd = *t.USD
	}
	return []modelColumn{
		requestColumn.sharesOf(float64(t.Requests)), tokenColumn.sharesOf(float64(t.Token)), valueColumn.sharesOf(usd),
		cacheColumn, outputColumn,
	}
}

// shareText is a part of a whole in percent. Only nothing is 0%, and only all
// of it 100%.
func shareText(part, whole float64) string {
	switch share := 100 * part / whole; {
	case part <= 0:
		return "0%"
	case share < 1:
		return "<1%"
	case share > 99 && part < whole:
		return ">99%"
	default:
		return fmt.Sprintf("%.0f%%", share)
	}
}

// cell is the figure of a model, with its share.
func (c modelColumn) cell(m index.ModelRow, ink s.Color, weight s.Weight) func() {
	return func() {
		ui.Row().Children(func() {
			pnDigitsText(c.text(m), 13, ink, weight)
			if c.lower != nil && c.lower(m.Summary) {
				pnText("+", 13, pnOld)
			}
		})
		if c.whole <= 0 {
			return
		}
		ui.Row().Style(s.Width(pnShareWide), s.Shrink(0), s.Justify(s.End)).Children(func() {
			if value := c.value(m); value != nil {
				pnDigitsText(shareText(*value, c.whole), 11, pnMute, s.Regular)
			}
		})
	}
}

// cells are the figures of a row.
func (t modelTable) cells(m index.ModelRow) []func() {
	out := t.quiet(m)
	for i, c := range t.columns {
		if c.key == t.lead {
			out[i] = c.cell(m, pnInk, s.Medium)
		}
	}
	return out
}

func (t modelTable) quiet(m index.ModelRow) []func() {
	out := make([]func(), len(t.columns))
	for i, c := range t.columns {
		out[i] = c.cell(m, pnMute, s.Regular)
	}
	return out
}

// ---- two models side by side ----

// pinned puts the two models that are compared before the others.
func (t modelTable) pinned(rows []index.ModelRow) []index.ModelRow {
	place := func(m index.ModelRow) int {
		if i := slices.Index(t.choice.rows, m.Model); i >= 0 {
			return i
		}
		return len(t.choice.rows)
	}
	rows = slices.Clone(rows)
	slices.SortStableFunc(rows, func(a, b index.ModelRow) int { return place(a) - place(b) })
	return rows
}

// gap is how much more the first of two models has than the second.
func (c modelColumn) gap(a, b index.ModelRow) string {
	x, y := c.value(a), c.value(b)
	if x == nil || y == nil {
		return "—"
	}
	far := *x - *y
	if c.step > 0 { // as far as the two figures that show
		far = (math.Round(*x/c.step) - math.Round(*y/c.step)) * c.step
	}
	switch {
	case far > 0:
		return "+" + c.apart(far)
	case far < 0:
		return "−" + c.apart(-far)
	}
	return "0"
}

func (t modelTable) drawGap(a, b index.ModelRow) {
	cells := make([]func(), len(t.columns))
	for i, c := range t.columns {
		cells[i] = func() {
			pnDigitsText(c.gap(a, b), 12, pnSub, s.Regular)
			if c.whole > 0 {
				pnSpaceAside(pnShareWide)
			}
		}
	}
	about := fmt.Sprintf(Say("%s 减去 %s", "%s minus %s"), a.Model, b.Model)
	pnModelLine(pnModelGap, func() {
		pnSpaceAside(pnModelIndent)
		pnText(Say("差值", "Difference"), 12, pnSub).Tooltip(about)
	}, cells...)
}
