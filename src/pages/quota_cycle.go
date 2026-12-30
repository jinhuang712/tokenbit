package pages

import (
	"fmt"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/tokenbit/src/index"
)

const (
	cyclePanelWidth = 356
	cycleRowHeight  = 52
	cycleRowGap     = 4
	cycleRowsShown  = 6
)

func quotaRange(group string, back int) timeRange {
	return timeRange{Period: periodQuota, CycleGroup: group, Back: back}
}

// The window supplies a clock for the account. The log cannot say which
// pool paid for a request, and several windows can cover the same request.
func (w Allowance) cycleSelection(page, view string) Selection {
	sel := windowDestination(w).Selection()
	if page == "models" {
		sel.Page, sel.View = page, view
	}
	return sel
}

func (w Allowance) cycleBack() int {
	if w.LastCycle != nil || w.Ended {
		return 1
	}
	return 0
}

func (v *Screen) cycleMissing() bool {
	return v.Select.Period == periodQuota && (v.Cycle == nil || !v.Cycle.Available)
}

func (v *Screen) cycleChoices() []Allowance {
	var choices []Allowance
	for _, a := range pnAccounts(v) {
		for _, w := range a.windows {
			if w.CycleGroup != "" {
				choices = append(choices, w)
			}
		}
	}
	return choices
}

// Prefer the same length when switching accounts. Never carry a reset or
// historical selection from the other account.
func (v *Screen) planRange(key AccountKey, from Selection) timeRange {
	if key.Account == "" {
		return lastDays(pnDaysInWeek)
	}
	if from.Period == periodQuota && from.Account == key.Account && from.Subscription.One() == key.Subscription {
		return from.timeRange
	}
	next := *v
	next.Select = Selection{Subscription: Subs(key.Subscription), Account: key.Account}
	return next.defaultCycle(v.Cycle)
}

func (v *Screen) defaultCycle(c *index.QuotaCycle) timeRange {
	var best Allowance
	for _, w := range v.cycleChoices() {
		if w.cycleBack() > 0 {
			continue
		}
		if c != nil && w.Minutes == c.Minutes && w.Monthly == c.Monthly {
			return quotaRange(w.CycleGroup, 0)
		}
		if best.CycleGroup == "" || w.Minutes == weeklyWindowMinutes {
			best = w
		}
	}
	if best.CycleGroup != "" {
		return quotaRange(best.CycleGroup, 0)
	}
	return lastDays(pnDaysInWeek)
}

func cycleLength(minutes int64) string {
	switch {
	case minutes%minutesPerDay == 0:
		return fmt.Sprintf(Say("%d 天", "%dd"), minutes/minutesPerDay)
	case minutes%minutesPerHour == 0:
		return fmt.Sprintf(Say("%d 小时", "%dh"), minutes/minutesPerHour)
	default:
		return fmt.Sprintf(Say("%d 分钟", "%dm"), minutes)
	}
}

func (w Allowance) cycleTitle(back int) string {
	if w.Monthly {
		if back > 0 {
			return Say("上一轮月额度", "Last monthly quota")
		}
		return Say("本轮月额度", "Monthly quota")
	}
	prefix := Say("本轮 ", "Current ")
	if back > 0 {
		prefix = Say("上一轮 ", "Previous ")
	}
	return prefix + cycleLength(w.Minutes)
}

func cycleStamp(at time.Time) string {
	return pnWeekdayName(at) + " " + at.Local().Format(minuteLayout())
}

func (w Allowance) cycleSpan() string {
	if w.LastCycle != nil {
		w.Start, w.Reset = w.LastCycle.Start, w.LastCycle.Reset
	}
	if pnSameDay(w.Start.Local(), w.Reset.Local()) {
		return cycleStamp(w.Start) + " → " + w.Reset.Local().Format("15:04")
	}
	return cycleStamp(w.Start) + " → " + cycleStamp(w.Reset)
}

// cycleReset names both ends as the resets of other windows do, short enough
// for the narrowest account page.
func (w Allowance) cycleReset(now time.Time) string {
	end := pnMomentText(w.Reset, now, words{" 重置", "Resets"})
	if pnSameDay(w.Start.Local(), w.Reset.Local()) {
		end.day, end.date, end.week = "", "", false // the start has said it
	}
	start := pnMomentText(w.Start, now, words{})
	if pnSameDay(w.Start.Local(), now.Local()) {
		start.day = Say("今天", "Today") // it begins the line
	}
	return start.String() + " → " + end.String()
}

func (w Allowance) cycleName() string {
	title := w.cycleTitle(w.cycleBack())
	if w.PoolName != "" {
		title = w.PoolName + " · " + title
	}
	return title
}

func (v *Screen) cycleLabel() string {
	if c := v.Cycle; c != nil && c.Available {
		return (Allowance{Minutes: c.Minutes, Monthly: c.Monthly}).cycleTitle(c.Back)
	}
	if !v.Select.ranged() {
		return Say("查看额度周期", "Open quota cycle")
	}
	return Say("额度周期", "Quota cycles")
}

// The calendar and the cycle menu share a single popover and dismissal state.
func pnCycleSwitch(v *Screen) {
	if v.Select.Period == periodCustom || v.Select.ranged() && v.Select.Period != periodQuota && len(v.cycleChoices()) == 0 {
		return
	}
	bg := pnTouch(pnCard)
	if v.Select.Period == periodQuota {
		bg = pnTouchOn(pnRaise)
	}
	pnTap(ui.Row().Label(Say("选择额度周期", "Choose quota cycle")), func() { pnTime.open(periodQuota, v) }).
		Style(s.Height(pnBarHeight), s.Shrink(0), s.Align(s.Center), s.Padding(0, 9), s.Gap(6), s.Radius(pnRadius), s.Background(pnTrack), pnNoHandle, bg).Children(func() {
		pnCycleIcon(v.Cycle)
		pnText(v.cycleLabel(), 13, pnInk).Style(s.NoWrap(true))
		glyph("chevron-down", 12, pnArrow)
	})
}

func pnCycleIcon(c *index.QuotaCycle) {
	if c != nil && c.Available {
		pool := Allowance{Subscription: c.Subscription, Pool: c.Pool}
		if len(poolLogos(pool)) > 0 {
			pnPoolLogos(pool)
			return
		}
	}
	glyph("cycle", 14, pnIconLit)
}

func pnCyclePanel(v *Screen, nav func(Selection)) {
	windows := v.cycleChoices()
	ui.Column().Style(s.Width(cyclePanelWidth), s.Gap(10)).Children(func() {
		pnPanelTitle("cycle", Say("额度周期", "Quota cycles"))
		if len(windows) == 0 {
			pnMissingCycle()
			return
		}
		ui.ScrollView().Style(s.Width(s.Fill), s.MaxHeight(cycleRowsShown*(cycleRowHeight+cycleRowGap)-cycleRowGap)).Children(func() {
			ui.Column().Style(s.Width(s.Fill), s.Shrink(0), s.Gap(cycleRowGap)).Children(func() {
				for _, w := range windows {
					pnCycleChoice(v, w, nav)
				}
			})
		})
		pnText(Say("按所选周期统计这个账号的全部用量。", "Includes all account usage within the selected cycle."), 12, pnMute)
	})
}

func pnCycleChoice(v *Screen, w Allowance, nav func(Selection)) {
	target := w.cycleSelection(v.Select.Page, v.Select.View)
	name := v.planName(AccountKey{w.Subscription, w.Account})
	label := w.cycleName()
	bg := pnTouch(pnPanelLit)
	if target == v.Select {
		bg = pnTouchOn(pnPanelPick)
	}
	pnTap(ui.Row().Label(name+" · "+label), func() { pnTime.selectCycle(nav, target) }).
		Style(s.Height(cycleRowHeight), s.Width(s.Fill), s.Padding(0, 8), s.Gap(10), s.Align(s.Center), s.Radius(pnRadius), bg).Children(func() {
		brandTint(w.Subscription, 18, pnIconLit)
		ui.Column().Style(pnShare(1), s.Gap(3)).Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
				pnText(name, 13, pnInk).Style(pnFit).TooltipTruncated()
				ui.Spacer()
				pnText(label, 13, pnInk).Style(pnFit).TooltipTruncated()
			})
			pnDigitsText(w.cycleSpan(), 12, pnSub, s.Regular)
		})
	})
}

func (t *timePicker) selectCycle(nav func(Selection), sel Selection) {
	t.shown.Set(false)
	t.ways = nil
	t.kept.pick(sel.timeRange)
	nav(sel)
}

func pnCycleStep(v *Screen, nav func(Selection)) {
	c := v.Cycle
	if c == nil {
		return
	}
	if c.Back == 0 && c.HasPrevious {
		pnLink(Say("上一轮", "Previous"), func() { pnTime.leave(v, nav, quotaRange(c.Group, 1)) })
	} else if c.Back > 0 && v.hasCurrentCycle(c) {
		pnLink(Say("回到本轮", "Current"), func() { pnTime.leave(v, nav, quotaRange(c.Group, 0)) })
	}
}

func (v *Screen) hasCurrentCycle(c *index.QuotaCycle) bool {
	for _, w := range v.cycleChoices() {
		if w.CycleGroup == c.Group && w.cycleBack() == 0 {
			return true
		}
	}
	return false
}

func pnMissingCycle() {
	pnText(Say("暂时无法确认这个周期的起止时间。可选择其他周期或日期。", "Cycle boundaries unavailable. Choose another cycle or date range."), 13, pnSub)
}

func pnCycleTap(row ui.Element, w Allowance, nav func(Selection)) ui.Element {
	return pnTap(row.Label(Say("查看", "View ")+w.cycleName()), func() { pnTime.selectCycle(nav, w.cycleSelection("", "")) }).
		Style(s.Radius(pnRadius), pnTouch(pnRaise), s.Cursor(s.CursorPointer))
}

func (a pnAccount) planPeriod(w Allowance, now time.Time) {
	if w.CycleGroup == "" || w.cycleBack() > 0 {
		a.glancePeriod(w)
		return
	}
	name := periodName(w)
	if w.Minutes > minutesPerDay {
		day := 1 + int(now.Sub(w.Start)/(hoursPerDay*time.Hour))
		name += fmt.Sprintf(Say(" · 第 %d 天", " · Day %d"), day)
	}
	ui.Row().Style(s.Width(s.Fill), s.Height(glanceLine), s.Gap(glancePartGap), s.Align(s.Center)).Children(func() {
		pnText(name, glanceWords, pnSub).Style(pnFit)
		pnPoolLogos(w)
		if pool := a.poolName(w); pool != "" {
			pnText(pool, glanceWords, pnMute).Style(pnFit)
		}
	})
}
