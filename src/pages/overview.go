package pages

import (
	"fmt"
	"math"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/tokenbit/src/index"
)

// pnLeadWidth is the first column of the page: the first figure above, the
// account names below, so the quota squares line up with the figures.
const pnLeadWidth = 186

// The other figures share the rest of the row. Quotas of up to two windows an
// account stand in the same columns.
const (
	pnFigureMidShare = 1.5
	pnFigureEndShare = 1.
)

const (
	pnApart      = 34 // between two parts of the overview
	pnScopeTall  = 22
	pnScopeText  = 13
	pnScopeAside = 8
	pnScopeGap   = 14 // from the range to the chart of one subscription
)

// pnOverview keeps the selected totals and charts together. The variable
// number of accounts below them never moves the charts.
func pnOverview(v *Screen, nav func(Selection), mute func(string), b *accountBoard) {
	if v.Select.Account != "" {
		pnAccountPage(v, nav, mute)
		return
	}
	pnPage("overview", func() { pnRangeHeader(v, nav) }, func() {
		switch {
		case v.Select.Subscription.One() != "":
			pnSubscription(v, nav, mute, b)
		case v.newcomer():
			pnWelcome(v)
		default:
			pnWhole(v, nav, mute, b)
		}
	})
}

func pnWhole(v *Screen, nav func(Selection), mute func(string), b *accountBoard) {
	if v.Total.Requests == 0 {
		pnScope(v)
		pnSpace(pnScopeGap)
	}
	pnFigures(v)
	pnSpace(pnApart)
	pnDaily(v, pnPlotTall, nav)
	pnSpace(pnApart - pnPlotFoot/2)
	pnActivityNav(v, nav)
	pnSpace(pnApart - pnPlotFoot/2)
	pnQuota(v, nav, mute, b)
}

// pnScope parts what is left now from what was used in the range, and names the
// range that everything below it is for.
func pnScope(v *Screen) {
	ui.Row().Style(s.Width(s.Fill), s.Height(pnScopeTall), s.Shrink(0), s.Align(s.Center), s.Gap(10)).Children(func() {
		pnText(usageScope(v), pnScopeText, pnSub).Style(s.NoWrap(true), s.Shrink(0), s.FontFeatures(pnDigits))
		ui.Box().Style(s.Grow(1), s.Height(1), s.Background(pnRule))
		if last := lastUsed(v); last != "" {
			pnText(last, 12, pnMute).Style(s.NoWrap(true), s.Shrink(0), s.FontFeatures(pnDigits))
		}
	})
}

func pnEmptyUsage(v *Screen) {
	ui.Row().Style(s.Width(s.Fill), s.MinHeight(pnScopeTall), s.Align(s.Center), s.Gap(pnScopeAside)).Children(func() {
		glyph("bars", pnTitleIcon, pnIcon)
		pnBold(pnNoUsage(v), pnScopeText, pnSub, false).Style(pnFit).TooltipTruncated()
		if last := lastUsed(v); last != "" {
			pnText("·  "+last, pnScopeText, pnMute).Style(s.Shrink(0), s.NoWrap(true), s.FontFeatures(pnDigits))
		}
	})
}

func usageScope(v *Screen) string { return Say(v.about("用量"), "Usage · "+v.chartName()) }

// lastUsed tells a range without usage from a computer without any: it names the
// last day on record that has some.
func lastUsed(v *Screen) string {
	i := len(v.Days) - 1
	for i >= 0 && v.Days[i].Total == 0 {
		i--
	}
	if v.Total.Requests > 0 || i < 0 {
		return ""
	}
	last, at := v.Days[i].At, v.covered()
	if !last.Before(index.Midnight(at.from)) && last.Before(at.until) {
		return "" // it is one of the range, of which only a part is picked
	}
	return fmt.Sprintf(Say("最近记录 %s", "Last recorded %s"), dateText(last.Local(), pnNow(v)))
}

func pnSpace(height float32) { ui.Box().Style(s.Height(height), s.Shrink(0)) }

func pnFigures(v *Screen) {
	t := v.Total
	ui.Row().Style(s.Width(s.Fill), s.Shrink(0)).Children(func() {
		pnFigure(0, "token", Say("Token", "Tokens"), pnFigureText(t, pnTotal(t.Token)), "")
		more, why := pnUnpriced(t)
		pnFigure(pnFigureMidShare, "price", Say("等价估值", "API value"), pnMoney(t.USD), more).Tooltip(why)
		pnFigure(pnFigureMidShare, "cache", Say("缓存命中", "Cache hits"), pnFrac(t.Hit), "")
		pnFigure(pnFigureEndShare, "output", Say("输出", "Output"), pnFigureText(t, pnTotal(t.Output)), "")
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
		width = pnShare(grow)
	}
	return pnFigureAt(19, width, pnFigureName{icon, label}, value, more)
}

// pnShare is the width of a column that takes its share of a row, whatever it
// holds.
func pnShare(grow float32) s.Attr { return s.Of(s.Grow(grow), s.Basis(0), s.MinWidth(0)) }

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
