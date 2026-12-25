package pages

import (
	"fmt"
	"math"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// pnLeadWidth is the first column of the page: the first figure above, the
// account names below, so the quota squares line up with the figures.
const pnLeadWidth = 186

// pnApart is the space between two parts of the overview.
const pnApart = 34

// pnOverview is one long page: the figures of the range, the days, the weeks,
// and what each account has left. Each part has the whole width.
func pnOverview(v *Screen, nav func(Selection), mute func(string)) {
	pnPage("overview", func() { pnRangeHeader(v, nav) }, func() {
		if v.Select.Subscription != "" {
			pnSubscription(v, nav, mute)
			return
		}
		pnFigures(v)
		pnSpace(pnApart)
		pnDaily(v, pnPlotTall, nav)
		pnSpace(pnApart - pnPlotFoot/2)
		pnActivity(v)
		pnSpace(pnApart - pnPlotFoot/2)
		pnQuota(v, nav, mute)
	})
}

func pnSpace(height float32) { ui.Box().Style(s.Height(height), s.Shrink(0)) }

func pnFigures(v *Screen) {
	t := v.Total
	ui.Row().Style(s.Width(s.Fill), s.Shrink(0)).Children(func() {
		pnFigure(0, "token", Say("Token", "Tokens"), pnFigureText(t, pnTotal(t.Token)), "")
		more, why := pnUnpriced(t)
		pnFigure(1.5, "price", Say("等价估值", "API value"), pnMoney(t.USD), more).Tooltip(why)
		pnFigure(1.5, "cache", Say("缓存命中", "Cache hits"), pnFrac(t.Hit), "")
		pnFigure(1, "output", Say("输出", "Output"), pnFigureText(t, pnTotal(t.Output)), "")
	})
}

// pnUnpriced marks a sum that leaves out requests without a price.
func pnUnpriced(t stats) (more, why string) {
	if t.USD == nil || t.Priced >= t.Requests {
		return "", ""
	}
	return "+", unpricedText(t.Requests - t.Priced)
}

func unpricedText(requests int64) string {
	return Amount(requests, "次请求缺少价格信息，未计入", "request") + Say("", " without a price left out")
}

// pnFigureText keeps a range without requests from reading as zero.
func pnFigureText(t stats, text string) string {
	if t.Requests == 0 {
		return "—"
	}
	return text
}

// pnFigure is a figure under its icon and name. Without grow it is as wide
// as the page's first column. more is a dim mark after the figure.
func pnFigure(grow float32, icon, label, value, more string) ui.Element {
	width := s.Of(s.Width(pnLeadWidth), s.Shrink(0))
	if grow > 0 {
		width = s.Of(s.Grow(grow), s.Basis(0), s.MinWidth(0))
	}
	return pnFigureAt(19, width, pnFigureName{icon, label}, value, more)
}

type pnFigureName struct{ icon, label string }

// pnFigureAt sets a figure in the given size.
func pnFigureAt(size float32, width s.Attr, name pnFigureName, value, more string) ui.Element {
	return ui.Column().Style(width, s.Gap(4)).Children(func() {
		ui.Row().Style(s.Height(18), s.Align(s.Center), s.Gap(7)).Children(func() {
			glyph(name.icon, 15, pnIcon)
			pnText(name.label, 12, pnMute)
		})
		ui.Row().Style(s.Height(size+7), s.Align(s.Center), s.Gap(1)).Children(func() {
			pnFigureInk(pnMoves.text(name.icon, value), size, pnInk)
			if more != "" {
				pnText(more, size, pnMute)
			}
		})
	})
}

// pnDigitsText sets a figure in digits of one width.
func pnDigitsText(v string, size float32, c s.Color, w s.Weight) {
	pnFigureInk(pnWritten.figure(v), size, c).Style(s.FontWeight(w))
}

func pnFigureInk(el ui.Element, size float32, c s.Color) ui.Element {
	return el.Style(s.FontSize(size), s.TextColor(c), s.FontWeight(s.Medium), s.FontFeatures(pnDigits), s.NoWrap(true))
}

// pnTotal writes a token total with two decimals from a billion up.
func pnTotal(n int64) string {
	switch {
	case n >= 1e9:
		return fmt.Sprintf("%.2fB", float64(n)/1e9)
	case n >= 1e6:
		return fmt.Sprintf("%.1fM", float64(n)/1e6)
	case n >= 1e4:
		return fmt.Sprintf("%.1fK", float64(n)/1e3)
	}
	return pnComma(n)
}

// pnMoney drops the cents from a hundred dollars up.
func pnMoney(p *float64) string {
	if p != nil && *p >= 100 {
		return "$" + pnComma(int64(math.Round(*p)))
	}
	return pnUSD(p)
}
