package pages

import (
	"fmt"
	"slices"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/tokenbit/src/index"
)

// The selected range belongs to usage alone. Quotas and the current bill
// stay above its controls, even when looking at a previous month.
func pnAccountPage(v *Screen, nav func(Selection), mute func(string)) {
	key := AccountKey{v.Select.Subscription.One(), v.Select.Account}
	accounts := pnAccounts(v)
	pnPage("plans", func() { pnPlanTitle(v, key, accounts) }, func() {
		if len(accounts) == 0 {
			pnNoQuota(v, nav)
		} else {
			pnPlanQuotas(accounts[0], pnNow(v), Led(v.Select), mute, nav)
		}
		pnPlanRule(16)
		if v.Expected != nil {
			pnPlanCycle(v, key)
			pnPlanRule(14)
		}
		pnPlanUsage(v, nav)
	})
}

func pnPlanUsage(v *Screen, nav func(Selection)) {
	pnRangeHeader(v, nav)
	pnSpace(10)
	if v.cycleMissing() {
		pnMissingCycle()
		return
	}
	if v.Total.Requests == 0 {
		pnEmptyUsage(v)
		return
	}
	if !v.From.IsZero() && !v.Until.IsZero() && !v.Until.After(index.MidnightAfter(v.From.Local(), 31)) {
		pnPlanHours(v, v.Hours)
	} else {
		pnDaily(v, pnPlotHeight, nav)
	}
	if len(v.Models) > 0 {
		pnSpace(20)
		table := usageTable(v)
		table.height, table.shown = pnModelRow, len(v.Models)
		table.draw()
	}
}

func pnPlanRule(space float32) {
	pnSpace(space)
	ui.Box().Style(s.Width(s.Fill), s.Height(1), s.Shrink(0), s.Background(pnRule))
	pnSpace(space)
}

func pnPlanTitle(v *Screen, key AccountKey, accounts []pnAccount) {
	ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(9)).Children(func() {
		brandTint(key.Subscription, 24, pnInk)
		pnBold(v.planName(key), 20, pnInk, true).Style(pnFit).TooltipTruncated()
		ui.Spacer()
		if len(accounts) == 1 && !accounts[0].allReset() {
			glyph("clock", 13, pnIcon)
			stamp := pnStamp(accounts[0].newest(), pnNow(v))
			pnText(fmt.Sprintf(Say("%s 读取", "Read %s"), stamp), 12, pnSub).Style(s.NoWrap(true), s.FontFeatures(pnDigits))
		}
	})
}

func pnPlanQuotas(a pnAccount, now time.Time, at Arrival, mute func(string), nav func(Selection)) {
	body := ui.Column().Style(s.Width(s.Fill), s.Shrink(0), s.Gap(24))
	if at.HasAccount(a.sub, a.id) && (a.allReset() || !slices.ContainsFunc(a.windows, at.HasWindow)) {
		at.mark(body)
	}
	body.Children(func() {
		if a.allReset() {
			pnResetSummary(a, now)
			return
		}
		for _, w := range a.windows {
			a.planWindow(w, now, at, mute, nav)
		}
		if len(a.readings) > 0 {
			a.windows = nil
			pnBandWindows(a, now, mute, Arrival{})
		}
	})
}

func (a pnAccount) planWindow(w Allowance, now time.Time, at Arrival, mute func(string), nav func(Selection)) {
	cell := ui.Column().Style(s.Width(s.Fill), s.Shrink(0), s.Gap(14))
	if at.HasWindow(w) {
		at.mark(cell)
	}
	cell.Children(func() {
		pnPlanFigures(a, w, now, mute, nav)
		if q, ok := w.pace(now); ok {
			q.draw(w, now)
		}
	})
}

func pnPlanFigures(a pnAccount, w Allowance, now time.Time, mute func(string), nav func(Selection)) {
	row := ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(16)).Label(pnWindowLabel(w, now))
	pnWindowCard(w, now).over(row, pnTipAbove).Children(func() {
		pnPlanLeft(a, w, now, nav)
		ui.Column().Style(pnShare(1.45), s.Gap(5)).Children(func() {
			if said, ink := pnResetSaid(w); said != "" {
				pnText(said, 14, ink)
				return
			}
			label := pnMomentText(w.Reset, now, words{" 重置", "Resets"}).String()
			if w.CycleGroup != "" && w.cycleBack() == 0 {
				label = w.cycleReset(now)
			}
			pnPlanLabel("history", label, pnSub)
			pnDigitsText(countdown(w.Reset, now)+Say("后", ""), 20, pnInk, s.Medium)
		})
		pnPlanStatus(a, w, now, mute)
	})
}

func pnPlanLeft(a pnAccount, w Allowance, now time.Time, nav func(Selection)) {
	ink := pnInk
	if w.Stale {
		ink = pnOld
	} else if w.Risk || w.spent() {
		ink = pnWarn
	}
	row := ui.Row().Style(pnShare(1.12), s.Align(s.Center), s.Gap(13))
	if w.CycleGroup != "" {
		row = pnCycleTap(row, w, nav)
	}
	row.Children(func() {
		pnSquare(pnMoves, w, pnLargeSquare)
		ui.Column().Style(pnShare(1), s.Gap(3)).Children(func() {
			a.planPeriod(w, now)
			ui.Row().Style(s.Align(s.Baseline), s.Gap(6)).Children(func() {
				ui.Row().Style(s.Align(s.Baseline)).Children(func() { pnShareValue(w, pnLargeFigure, ink, pnOld) })
				if !w.Ended {
					pnText(Say("剩余", "left"), 12, ink)
				}
			})
		})
	})
}

func pnPlanStatus(a pnAccount, w Allowance, now time.Time, mute func(string)) {
	ui.Column().Style(pnShare(.9), s.Gap(5)).Children(func() {
		switch {
		case w.warns():
			ui.Row().Style(s.Align(s.Center), s.Gap(7), s.Height(16)).Children(func() {
				pnPlanLabel("hourglass", Say("预计用完", "May run out"), pnWarn)
				pnWindowBell(w, mute)
			})
			at := planExhaust(w.Exhaust, now)
			pnBold(at, 19, pnWarn, false).Style(pnFit, s.FontFeatures(pnDigits))
		case w.Stale || !w.AsOf.Equal(a.newest()):
			pnPlanLabel("clock", fmt.Sprintf(Say("%s读取", "Read %s"), pnAgo(w.AsOf, now)), pnOld)
		case *w.Remaining == 0:
			pnPlanLabel("stop", Say("额度已用完", "Limit reached"), pnWarn)
		}
	})
}

func planExhaust(at, now time.Time) string {
	if !at.After(now) {
		return Say("随时", "Any time")
	}
	when := pnMomentText(at, now, words{})
	if when.date != "" {
		when.at = ""
	}
	return when.String()
}

func pnPlanLabel(icon, label string, ink s.Color) {
	ui.Row().Style(s.Align(s.Center), s.Gap(6)).Children(func() {
		glyph(icon, 13, ink)
		pnText(label, 13, ink).Style(pnFit, s.FontFeatures(pnDigits))
	})
}

func pnPlanCycle(v *Screen, key AccountKey) {
	e := v.Expected
	bill := v.billing(key.Subscription, e)
	label := Say("月度账期", "Billing cycle")
	day := v.Settings.BillingOverride(key.Subscription, key.Account)
	if day != 0 {
		bill.basis, bill.day, bill.next = byRecord, day, nextBill(pnNow(v), day)
	}
	if e.QuotaMonth {
		label = Say("额度月", "Quota month")
	} else if day == 0 && bill.cycle == byCalendar {
		label = calendarMonth()
	}
	ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(12), s.Wrap(true)).Children(func() {
		if !e.End.IsZero() {
			pnPlanLabel("cycle", label+"  "+cycleSpan(e), pnSub)
		}
		ui.Spacer()
		pnPlanEstimate(v)
		if !bill.next.IsZero() && bill.basis != byOfficial {
			ui.Spacer()
			pnText(nextText(bill.next), 13, pnSub).Style(s.FontFeatures(pnDigits))
		}
	})
}

func pnPlanEstimate(v *Screen) {
	e := v.Expected
	used, more, _ := pnWorthUsed(e)
	group := ui.Row().Style(s.Align(s.Center), s.Gap(8))
	pnWorthCard(v).over(group, pnTipFigure).Children(func() {
		pnPlanLabel("estimate", Say("API 等价估值 · 已用", "API equivalent used"), pnSub)
		pnBold(used+more, 14, pnInk, true).Style(s.FontFeatures(pnDigits))
		if e.PeriodUSD != nil {
			whole := Say("/  整期预估 ", "/  Est. full period ") + pnTens(*e.PeriodUSD) + lowerMark(e)
			if e.Exceeded() { // which a slash before the smaller figure would deny
				whole = fmt.Sprintf(Say("·  已超过整期预估 %s", "·  above the %s estimate"), pnTens(*e.PeriodUSD))
			}
			pnText(whole, 13, pnSub).Style(s.FontFeatures(pnDigits))
		}
	})
}

// The inference applies to recorded usage, never to the provider's quota.
func pnAccountEvidence() {
	priority := Say("先看请求账号，其次看会话创建者。", "Use the request account first, then the session creator.")
	fallback := Say("两者都未知时参考额度读数，无法区分的请求不计入单个账号。", "Quota readings help when neither is known. Unresolved requests stay out of individual accounts.")
	card := tipCard{width: pnResetCardWidth, about: priority + " " + fallback}
	card.add(tipLine{icon: "request", text: priority}, tipLine{icon: "quota", text: fallback})
	card.over(pnText(Say("账号归属可能含推断", "Attribution may be inferred"), tipText, pnMute).Style(pnFit), pnTipAbove)
}
