package pages

import (
	"fmt"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/tokenbit/src/index"
)

// What the billing cycle of a subscription is worth: the whole of it and the part
// that is used, under the days that they are of. All money here is what the same
// usage would cost at API prices, so what that rests on stands right below it.

// pnWorth is the estimate for the whole period and the part of it that is
// used, as figures and as one line of blocks. It always speaks of the
// current billing cycle, or of the quota month of OpenCode Go, whatever range
// the rest of the page shows.
func pnWorth(v *Screen) {
	e := v.Expected
	ui.Column().Style(s.Width(s.Fill), s.Shrink(0), s.Gap(14)).Children(func() {
		pnPlotTitle("cycle", Say("账期价值", "Cycle value"), func() {
			if !e.End.IsZero() {
				pnCycleLine(v)
			}
		})
		pnWorthFigures(v)
		if e.UsedShare != nil {
			pnShareLine(*e.UsedShare, subscriptionTone(v.Select.Subscription.One())).Label(Say("本期估值使用率 ", "Share of cycle value used ") + usedPart(e))
		}
		note := ui.Row().Style(s.Width(s.Fill), s.MinHeight(20), s.Align(s.Center), s.Gap(6))
		pnWorthCard(v).over(note, pnTipFigure).Children(func() {
			glyph("info", 12, pnIcon)
			pnText(worthGrounds(e, pnNow(v)), 12, pnMute).Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.FontFeatures(pnDigits))
		})
	})
}

func pnWorthFigures(v *Screen) {
	e := v.Expected
	whole, week, more := "—", "—", ""
	if e.PeriodUSD != nil {
		whole, week = pnTens(*e.PeriodUSD), pnTens(pnWeek(e))
		if e.LowerBound {
			more = "+"
		}
	}
	used, usedMore, usedTip := pnWorthUsed(e)
	ui.Row().Style(s.Width(s.Fill)).Children(func() {
		worth := pnWorthCard(v)
		worth.over(pnWorthFigure("estimate", Say("整期等价估值", "Est. API value, full"), whole, more), pnTipFigure)
		pnUsedCard(e, usedTip).over(pnWorthFigure("price", Say("已用等价估值", "Est. API value, used"), used, usedMore), pnTipFigure)
		pnElapsedCard(e, pnNow(v)).over(pnWorthFigure("pie", Say("估值使用率", "API value used (%)"), usedPart(e), ""), pnTipFigure)
		worth.over(pnWorthFigure("calendar", Say("每周等价估值", "Est. API value, week"), week, more), pnTipFigure)
	})
}

// usedPart is the share of the quota that is used, or a dash while nobody knows.
func usedPart(e *index.ExpectedValue) string {
	if e.UsedShare == nil {
		return "—"
	}
	return fmt.Sprintf("%.0f%%", *e.UsedShare*100)
}

// pnCycleLine says which days the figures are of, and when the next charge is.
func pnCycleLine(v *Screen) {
	sub := v.Select.Subscription.One()
	bill := v.billing(sub, v.Expected)
	card := pnBillCard(bill, v.accountNames(sub).of)
	card.over(ui.Row().Style(s.Height(16), s.MinWidth(0), s.Align(s.Center), s.Gap(6)), pnTipFigure).Children(func() {
		glyph("calendar", 12, pnIcon)
		pnText(cycleText(v.Expected, bill), 12, pnMute).Style(s.NoWrap(true), s.FontFeatures(pnDigits))
	})
}

// worthGrounds is in short what the estimate rests on and leaves out. The tip of
// the figures has all of it.
func worthGrounds(e *index.ExpectedValue, now time.Time) string {
	local := Say("仅计本机用量", "local usage only")
	said := []string{Say("按 API 价格折算", "At API prices")}
	switch {
	case e.PeriodUSD == nil:
		said = append(said, Say("暂无法估算整期：缺少同一时段的额度数据和本机用量", "estimate needs matching quota and usage data"))
	case e.ByLimits() && e.QuotaMonth && e.UsedShare != nil:
		said = append(said, Say("依据官方上限和月用量", "official limits and monthly reading"))
	case e.ByLimits():
		said = append(said, Say("依据官方公布的上限", "published limits"), local)
	default:
		said = append(said, worthBasis(e, now), local)
	}
	switch {
	case e.Exceeded():
		said = append(said, Say("已用超过估值", "usage exceeds estimate"))
	case e.LowerBound:
		said = append(said, Say("现有数据只能估算下限", "lower bound only"))
	}
	if e.Used.Unassigned > 0 {
		inferred := Say("订阅归属按工具推断", "plan inferred from tool")
		if e.Used.Unassigned < e.Used.Count {
			inferred = pnInferredShare(asStats(e.Used)) + Say("的请求按工具推断归属", " of requests assigned by tool")
		}
		said = append(said, inferred)
	}
	return strings.Join(said, " · ")
}
