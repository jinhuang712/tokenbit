package pages

import (
	"cmp"
	"fmt"
	"math"
	"slices"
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
	pnPickLeft    = 4  // from the end of that ground to the line that marks a picked row
	pnPickWide    = 2
	pnPickTall    = 18
)

// modelTable lists models with a few figures for each. The models past the
// first ones share the last row.
type modelTable struct {
	rows    []index.ModelRow
	columns []modelColumn
	lead    string     // the column in a stronger ink
	comes   modelOrder // that the rows are in by themselves, zero where no column tells it
	total   *stats     // the sums under the column names, nil without
	tip     func(index.ModelRow) tipCard
	rest    func([]index.ModelRow) []func() // the cells of the shared row, nil without
	restTip func(index.ModelRow) string     // the figure of each model in it
	empty   string
	part    string // of the rows that the chart draws, empty for all of them
	sub     string // the subscription that lends its logo to an unknown maker
	height  float32
	shown   int
	choice  modelChoice
	tone    func(model string) (tone s.Color, drawn bool) // in the chart, nil without
	pick    func(model string)                            // nil when a row does nothing
	follow  string                                        // the row that takes the keyboard along
	order   modelOrder
	reorder func(modelOrder) // nil where the rows stay as they come
	open    bool             // all rows are shown
	more    func()           // a click on the last row
}

// usageTable holds what each model used in the range, under the sums of all.
func usageTable(v *Screen) modelTable {
	t := modelTable{
		rows: v.Models, sub: v.Select.Subscription.One(), empty: Say("所选时间内没有用量", "No usage in this range"),
		columns: []modelColumn{tokenColumn, valueColumn, cacheColumn, outputColumn}, lead: tokenColumn.key, comes: modelOrder{column: tokenColumn.key}, total: &v.Total,
		tip: modelCard, restTip: func(m index.ModelRow) string { return pnTotal(m.Total) },
	}
	t.rest = func(rows []index.ModelRow) []func() { return t.quiet(index.ModelRow{Summary: sumModels(rows)}) }
	return t
}

// pickable lets a click on a row pick its model, one on the name of a column
// order the rows, and one on the last row open the others in place.
func (t modelTable) pickable(page *modelPage, choice modelChoice, order *ui.Signal[modelOrder]) modelTable {
	t.choice, t.open, t.order, t.reorder = choice, page.open.Get(), order.Get(), order.Set
	t.pick = func(model string) { page.choose(choice, model) }
	t.more = func() { page.open.Set(!page.open.Peek()) }
	t.follow, page.follow = page.follow, ""
	return t
}

func (t modelTable) draw() {
	ui.Column().Style(s.Width(s.Fill), s.Shrink(0)).Children(func() {
		t.head()
		if len(t.rows) == 0 {
			pnSpace(10)
			pnText(t.empty, 13, pnMute)
			delete(pnMoves.tables, "models") // rows that come back do so in place
			return
		}
		if t.total != nil {
			t.drawSums()
		}
		pnSpace(4)
		first, rest := t.split()
		pnMoves.table("models", func(rows *tableRows) { t.drawRows(rows, first) })
		if len(rest) > 0 {
			pnMoves.line("rest", func() { t.drawRest(rest) })
		} else if t.open && len(t.rows) > t.shown+1 {
			t.drawFold()
		}
	})
}

// drawRows has two models that are compared stand on top, over how far apart
// they are.
func (t modelTable) drawRows(rows *tableRows, first []index.ModelRow) {
	y := float32(0)
	for i, m := range first {
		rows.row("model "+m.Model, y, func() { t.drawRow(m) })
		y += t.height
		if i == 1 && t.choice.compares() {
			rows.row("gap", y, func() { t.drawGap(first[0], m) })
			y += pnModelGap
		}
	}
}

// split keeps what is picked out of the shared row, and a single model as well,
// for which that would say less.
func (t modelTable) split() (first, rest []index.ModelRow) {
	rows := t.sorted()
	if t.choice.compares() {
		rows = t.pinned(rows)
	}
	if t.open || len(rows) <= t.shown+1 {
		return rows, nil
	}
	first = slices.Clone(rows[:t.shown])
	for _, m := range rows[t.shown:] {
		if slices.Contains(t.choice.rows, m.Model) {
			first = append(first, m)
		} else {
			rest = append(rest, m)
		}
	}
	if len(rest) == 1 {
		return append(first, rest...), nil
	}
	return first, rest
}

// drawSums is the head of the table: how many models, and the range's sums.
func (t modelTable) drawSums() {
	sum := func(value string) func() { return func() { pnDigitsText(value, 19, pnInk, s.Medium) } }
	cells := make([]func(), len(t.columns))
	for i, c := range t.columns {
		cells[i] = sum(c.sum(*t.total))
		if c.lower != nil {
			more, why := pnUnpriced(*t.total)
			cells[i] = func() {
				ui.Row().Tooltip(why).Children(func() {
					sum(c.sum(*t.total))()
					pnText(more, 19, pnMute)
				})
			}
		}
	}
	pnMoves.line("sums", func() { pnModelLine(32, sum(fmt.Sprint(len(t.rows))), cells...) })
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

func (t modelTable) drawRow(m index.ModelRow) {
	picked := slices.Contains(t.choice.rows, m.Model)
	row := pnRowGround(func() {
		pnModelLine(t.height, func() {
			brandTint(modelLogo(m.Model, t.sub), pnModelLogo, pnInk)
			pnSpaceAside(pnModelIndent - pnModelLogo)
			pnText(m.Model, 13, pnInk).Style(pnFit)
			t.swatch(m.Model)
		}, t.cells(m)...)
	}).Label(m.Model)
	t.tip(m).over(row, pnTipBelow)
	if t.pick != nil {
		if m.Model == t.follow && pnFocus.at >= 0 {
			pnFocus.at = pnFocus.next
		}
		pnTap(row, func() { t.pick(m.Model) }).Checked(picked).Style(pnTouch(pnCard))
	}
	if picked {
		pnPickedRow(row, t.height)
	}
}

// swatch is the colour that the chart draws a model in. One without is not in
// the chart.
func (t modelTable) swatch(model string) {
	if t.tone == nil {
		return
	}
	if tone, drawn := t.tone(model); drawn {
		pnSpaceAside(8)
		ui.Box().Style(s.Width(pnSwatch), s.Height(pnSwatch), s.Shrink(0), s.Radius(1), s.Background(tone))
	}
}

// pnRowGround holds a row on a ground that reaches a little past its text.
func pnRowGround(row func()) ui.Element {
	return ui.Row().Style(s.Margin(0, -pnRowBleed), s.Padding(0, pnRowBleed), s.Radius(pnRadius)).Children(row)
}

// pnPickedRow marks a picked row by a line beside its logo, which is in the
// middle of its first so many points. The line tells it from a row under the
// pointer, so that its ground can stay dark enough for quiet figures.
func pnPickedRow(row ui.Element, first float32) {
	row.Style(s.Background(pnCard), pnHover(pnSelect), s.Pressed(s.Background(pnRaise))).Draw(func(p *ui.Painter, r ui.Rect) {
		p.Fill(ui.Rect{X: r.X + pnPickLeft, Y: r.Y + (first-pnPickTall)/2, W: pnPickWide, H: pnPickTall}, pnAccent, pnPickWide/2)
	})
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

const (
	modelCardWide = 268
	modelNameFits = 26 // letters that the column of the names shows in any window
	modelNameMost = 90 // and that a card has room for
)

// newModelCard names a model whose row may cut its name.
func newModelCard(m index.ModelRow, about string) tipCard {
	c := tipCard{about: about, width: modelCardWide}
	if len([]rune(m.Model)) > modelNameFits {
		c.about = m.Model + "\n" + about
		c.add(tipLine{icon: "model", text: pnCut(m.Model, modelNameMost)})
	}
	return c
}

// modelCard shows what modelTip says.
func modelCard(m index.ModelRow) tipCard {
	c := newModelCard(m, modelTip(m))
	c.add(tipLine{pair: []tipLine{
		{icon: "request", tint: pnMarkInk, name: Say("请求数", "Requests"), value: pnComma(m.Count)},
		{icon: "token", tint: pnMarkInk, name: Say("每次平均用量", "Tokens / req."), value: pnTotal(m.Total / max(m.Count, 1))},
	}})
	c.add(
		tipLine{icon: "input", name: Say("输入 Token", "Input tokens"), value: pnTotal(m.Input)},
		tipLine{icon: "cache-read", tint: pnBuckets[bucketLagoon].variance(1), name: Say("缓存读取", "Cache read"), value: pnTotal(m.Cached), inset: true},
		tipLine{icon: "cache-write", tint: pnBuckets[bucketCobalt].variance(1), name: Say("缓存写入", "Cache write"), value: pnTotal(m.Written), inset: true},
	)
	switch {
	case m.Priced == 0:
		c.add(tipNote(Say("暂无该模型的价格", "This model has no price")))
	case m.Priced < m.Count:
		c.add(tipNote(unpricedText(m.Count - m.Priced)))
	}
	return c
}

const (
	restCardWide = 288
	restCardMost = 6 // models that the card of the shared row names
)

// restCard names the largest models of the shared row, and says what a click on
// it does. However many there are, a reader that does not see it hears them all.
func (t modelTable) restCard(rest []index.ModelRow) tipCard {
	leads := tipLine{icon: "chevron-right", text: fmt.Sprintf(Say("点按前往「模型分析」查看这 %d 个", "Click to see all %d in Models"), len(rest)), rank: tipKept}
	if t.pick != nil {
		leads.icon, leads.text = "chevron-down", fmt.Sprintf(Say("点按展开这 %d 个", "Click to show all %d"), len(rest))
	}
	c := tipCard{width: restCardWide}
	var said []string
	var lines []tipLine
	for i, m := range rest {
		figure := t.restTip(m)
		said = append(said, m.Model+"  "+figure)
		if i < restCardMost {
			lines = append(lines, tipLine{name: m.Model, value: figure})
		}
	}
	c.about = strings.Join(append(said, leads.text), "\n")
	c.add(lines...)
	c.add(leads)
	return c
}

func restTitle(models int) string { return fmt.Sprintf(Say("其余 %d 个", "%d more"), models) }

// drawRest puts the small models into one row.
func (t modelTable) drawRest(rest []index.ModelRow) {
	var cells []func()
	if t.rest != nil {
		cells = t.rest(rest)
	}
	title := restTitle(len(rest))
	row := pnTap(pnRowGround(func() { pnModelLine(t.height, t.moreName("chevron-down", title), cells...) }), t.more).Label(title)
	t.restCard(rest).over(row, pnTipBelow).Style(pnTouch(pnCard))
}

func (t modelTable) drawFold() {
	less := Say("收起", "Show less")
	pnTap(pnRowGround(func() { pnModelLine(t.height, t.moreName("chevron-up", less)) }), t.more).
		Label(less).Style(pnTouch(pnCard))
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
