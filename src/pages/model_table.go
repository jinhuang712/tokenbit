package pages

import (
	"cmp"
	"fmt"
	"math"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/tokenbit/src/index"
)

const (
	pnModelLogo   = 16
	pnModelIndent = 28 // the logo and the gap after it
	pnNameShare   = 1.8
	pnRowBleed    = 12 // how far the ground of a row reaches past its text
)

// modelTable lists models with a few figures for each. The models past the
// first ones share the last row.
type modelTable struct {
	rows    []index.ModelRow
	columns []func()
	sums    func() // the totals under the column names, nil without
	cells   func(index.ModelRow) []func()
	tip     func(index.ModelRow) string
	rest    func([]index.ModelRow) []func() // the cells of the shared row, nil without
	restTip func(index.ModelRow) string     // a line for each model in it
	empty   string
	sub     string // the subscription that lends its logo to an unknown maker
	height  float32
	shown   int
	picked  string
	pick    func(model string) // nil when a row does nothing
	open    bool               // all rows are shown
	more    func()             // a click on the last row
}

// usageTable holds what each model used in the range, under the sums of all.
func usageTable(v *Screen) modelTable {
	return modelTable{
		rows: v.Models, sub: v.Select.Subscription, empty: Say("所选时间内没有用量", "No usage in this range"),
		columns: []func(){pnColumnName("token", Say("Token", "Tokens")), pnColumnName("price", Say("等价估值", "API value")), pnColumnName("cache", Say("缓存命中", "Cache hits")), pnColumnName("output", Say("输出", "Output"))},
		sums:    func() { pnModelSums(v.Total, len(v.Models)) },
		cells: func(m index.ModelRow) []func() {
			return []func(){
				func() { pnDigitsText(pnTotal(m.Total), 13, pnInk, s.Medium) },
				moneyCell(m.Summary), quietCell(pnFrac(m.CacheHit)), quietCell(pnTotal(m.Output)),
			}
		},
		tip: modelTip,
		rest: func(rows []index.ModelRow) []func() {
			sum := sumModels(rows)
			return []func(){quietCell(pnTotal(sum.Total)), moneyCell(sum), quietCell(pnFrac(sum.CacheHit)), quietCell(pnTotal(sum.Output))}
		},
		restTip: func(m index.ModelRow) string { return m.Model + "  " + pnTotal(m.Total) },
	}
}

// pickable lets a click on a row pick its model, and one on the last row open
// the others in place.
func (t modelTable) pickable(page *modelPage, picked string) modelTable {
	t.picked, t.open = picked, page.open.Get()
	t.pick = func(model string) {
		if model == picked {
			model = ""
		}
		page.picked.Set(model)
	}
	t.more = func() { page.open.Set(!page.open.Peek()) }
	return t
}

func (t modelTable) draw() {
	ui.Column().Style(s.Width(s.Fill), s.Shrink(0)).Children(func() {
		pnModelLine(20, func() {
			glyph("model", 15, pnIcon)
			pnSpaceAside(7)
			pnText(Say("模型", "Model"), 12, pnMute)
		}, t.columns...)
		if len(t.rows) == 0 {
			pnSpace(10)
			pnText(t.empty, 13, pnMute)
			return
		}
		if t.sums != nil {
			t.sums()
		}
		pnSpace(4)
		first, rest := t.split()
		for _, m := range first {
			pnMoves.tableRow("model "+m.Model, func() { t.drawRow(m) })
		}
		if len(rest) > 0 {
			pnMoves.line("rest", func() { t.drawRest(rest) })
		} else if t.open && len(t.rows) > t.shown+1 {
			t.drawFold()
		}
	})
}

// split keeps a single model out of the shared row, which would say less.
func (t modelTable) split() (first, rest []index.ModelRow) {
	if t.open || len(t.rows) <= t.shown+1 {
		return t.rows, nil
	}
	return t.rows[:t.shown], t.rows[t.shown:]
}

// pnModelSums is the head of the table: how many models, and the range's sums.
func pnModelSums(t stats, models int) {
	sum := func(value string) func() { return func() { pnDigitsText(value, 19, pnInk, s.Medium) } }
	more, why := pnUnpriced(t)
	money := func() {
		ui.Row().Tooltip(why).Children(func() {
			sum(pnMoney(t.USD))()
			pnText(more, 19, pnMute)
		})
	}
	pnMoves.line("sums", func() {
		pnModelLine(32, sum(fmt.Sprint(models)), sum(pnTotal(t.Token)), money, sum(pnFrac(t.Hit)), sum(pnTotal(t.Output)))
	})
}

// pnModelLine is a row of the table: the name, then a cell for each figure.
func pnModelLine(height float32, name func(), cells ...func()) {
	ui.Row().Style(s.Width(s.Fill), s.Height(height), s.Shrink(0), s.Align(s.Center)).Children(func() {
		ui.Row().Style(s.Grow(pnNameShare), s.Basis(0), s.MinWidth(0), s.Align(s.Center)).Children(name)
		for _, cell := range cells {
			ui.Row().Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Justify(s.End), s.Align(s.Center), s.Gap(7)).Children(cell)
		}
	})
}

func pnSpaceAside(width float32) { ui.Box().Style(s.Width(width), s.Shrink(0)) }

func pnColumnName(icon, name string) func() {
	return func() {
		glyph(icon, 15, pnIcon)
		pnText(name, 12, pnMute)
	}
}

func quietCell(text string) func() {
	return func() { pnDigitsText(text, 13, pnMute, s.Regular) }
}

// moneyCell marks an estimate that leaves out requests without a price.
func moneyCell(m index.Summary) func() {
	return func() {
		ui.Row().Children(func() {
			pnDigitsText(pnMoney(m.Estimate), 13, pnMute, s.Regular)
			if m.Priced > 0 && m.Priced < m.Count {
				pnText("+", 13, pnOld)
			}
		})
	}
}

func (t modelTable) drawRow(m index.ModelRow) {
	ground := s.Transparent
	if t.picked != "" && m.Model == t.picked {
		ground = pnCard
	}
	row := pnRowGround(ground, func() {
		pnModelLine(t.height, func() {
			brandTint(modelLogo(m.Model, t.sub), pnModelLogo, pnInk)
			pnSpaceAside(pnModelIndent - pnModelLogo)
			pnText(m.Model, 13, pnInk).Style(s.MaxLines(1))
		}, t.cells(m)...)
	}).Label(m.Model).Tooltip(t.tip(m))
	if t.pick != nil {
		pnTap(row, func() { t.pick(m.Model) }).Style(pnHover(pnCard))
	}
}

// pnRowGround lies under a row and reaches a little past its text.
func pnRowGround(ground s.Color, row func()) ui.Element {
	return ui.Row().Style(s.Margin(0, -pnRowBleed), s.Padding(0, pnRowBleed), s.Radius(pnRadius), s.Background(ground)).Children(row)
}

// modelTip holds the figures behind those of the row.
func modelTip(m index.ModelRow) string {
	lines := []string{
		fmt.Sprintf(Say("%s，平均每次 %s Token", "%s, %s tokens each on average"), Amount(m.Count, "次请求", "request"), pnTotal(m.Total/max(m.Count, 1))),
		fmt.Sprintf(Say("输入 %s，其中缓存读取 %s，缓存写入 %s", "Input %s, with %s read from the cache and %s written to it"), pnTotal(m.Input), pnTotal(m.Cached), pnTotal(m.Written)),
	}
	switch {
	case m.Priced == 0:
		lines = append(lines, Say("暂无该模型的价格", "This model has no price"))
	case m.Priced < m.Count:
		lines = append(lines, unpricedText(m.Count-m.Priced))
	}
	return strings.Join(lines, "\n")
}

// drawRest puts the small models into one row.
func (t modelTable) drawRest(rest []index.ModelRow) {
	names := make([]string, 0, len(rest))
	for _, m := range rest {
		names = append(names, t.restTip(m))
	}
	var cells []func()
	if t.rest != nil {
		cells = t.rest(rest)
	}
	title := fmt.Sprintf(Say("其余 %d 个", "%d more"), len(rest))
	pnTap(pnRowGround(s.Transparent, func() { pnModelLine(t.height, t.moreName("chevron-down", title), cells...) }), t.more).
		Label(title).Tooltip(strings.Join(names, "\n")).Style(pnHover(pnCard))
}

func (t modelTable) drawFold() {
	less := Say("收起", "Show less")
	pnTap(pnRowGround(s.Transparent, func() { pnModelLine(t.height, t.moreName("chevron-up", less)) }), t.more).
		Label(less).Style(pnHover(pnCard))
}

// moreName is the name of the last row. Only a table that opens in place has
// an arrow there.
func (t modelTable) moreName(icon, title string) func() {
	return func() {
		if t.pick != nil {
			glyph(icon, pnModelLogo, pnIcon)
			pnSpaceAside(pnModelIndent - pnModelLogo)
		} else {
			pnSpaceAside(pnModelIndent)
		}
		pnText(title, 13, pnMute)
	}
}

func sumModels(rows []index.ModelRow) index.Summary {
	var sum index.Summary
	for _, m := range rows {
		sum.Total += m.Total
		sum.Output += m.Output
		sum.Nano += m.Nano
		sum.Count += m.Count
		sum.Priced += m.Priced
		sum.Cached += m.Cached
		sum.Denominator += m.Denominator
	}
	if sum.Priced > 0 {
		usd := float64(sum.Nano) / 1e9
		sum.Estimate = &usd
	}
	if sum.Denominator > 0 {
		hit := math.Min(float64(sum.Cached)/float64(sum.Denominator), 1)
		sum.CacheHit = &hit
	}
	return sum
}

// modelLogo is the logo of a model's maker. A model that its name does not
// place takes the logo of the subscription.
func modelLogo(model, sub string) string {
	for _, maker := range modelMakers {
		if strings.HasPrefix(model, maker.models) {
			return maker.logo
		}
	}
	return cmp.Or(sub, "ui/model")
}

// modelMakers are told by how the names of their models begin.
var modelMakers = []struct{ models, logo string }{
	{"claude", "claude"}, {"gpt", "openai"}, {"gemini", "gemini"}, {"deepseek", "deepseek"}, {"glm", "zai"},
	{"kimi", "kimi"}, {"minimax", "minimax"}, {"qwen", "qwen"}, {"grok", "grok"}, {"mimo", "mimo"},
}
