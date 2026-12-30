package pages

import (
	"fmt"
	"math"
	"slices"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/tokenbit/src/index"
)

// A window in the panel of the menu bar has a row of its own: its square, its
// period over the share that is left, and at the right the time until it comes
// back. When it may run out before that, a line below says so.

const (
	glanceLine     = 15 // the period, and the words above the time
	glanceValue    = 20 // the share and the time
	glanceLineGap  = 2
	glanceRow      = glanceLine + glanceLineGap + glanceValue
	glanceMarkGap  = 10 // from the square
	glancePartGap  = 6  // between a period and its pool, and more before an age
	glanceWordGap  = 5  // from a share to its word, and from the icon of a warning
	glanceWarnLine = 15
	glanceWarnGap  = 10
	glanceWarnIcon = 13
	glanceLitX     = 8 // how far the ground under the pointer reaches past a row
	glanceLitY     = 6
	glanceTipAway  = 2  // from that ground to a tip
	glanceShare    = 18 // type sizes
	glanceTime     = 15
	glanceWords    = 12
)

// glanceTall is the height of a window's row.
func glanceTall(w Allowance) float32 {
	if w.warns() {
		return glanceRow + glanceWarnGap + glanceWarnLine
	}
	return glanceRow
}

// pnTipFoot is over the foot of the panel for its last row, where a card hides no
// other window.
var pnTipFoot = ui.Placement{Side: ui.SideBottom, Align: s.Center, Offset: glanceTipAway}

// overRow shows a card by a row of the panel, as wide as its ground. The panel
// ends soon after its last row, and so does its window: there the card is as
// small as it takes to stay below the row.
func (c tipCard) overRow(row ui.Element) ui.Element {
	c.width, c.snug = glanceWide+2*glanceLitX, true
	return c.over(row, pnTipFoot)
}

// glanceGround is what lights up under the pointer, a little larger than a row.
var glanceGround = s.Of(s.Width(glanceWide+2*glanceLitX), s.Shrink(0), s.Margin(-glanceLitY, -glanceLitX), s.Padding(glanceLitY, glanceLitX), s.Radius(pnRadius), pnHover(pnCard))

func (a pnAccount) glanceWindow(w Allowance, way *glanceWay) {
	now := way.list.now
	row := pnWindowCard(w, now).overRow(ui.Column().Label(pnWindowLabel(w, now))).Style(glanceGround, s.Gap(glanceWarnGap))
	way.from(row, w.name(), windowDestination(w)).
		Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Height(glanceRow), s.Align(s.Center), s.Gap(glanceMarkGap)).Children(func() {
				pnSquare(glanceMoves, w, pnSmallSquare)
				ui.Column().Style(pnShare(1), s.Gap(glanceLineGap)).Children(func() {
					a.glancePeriod(w)
					a.glanceLeft(w, now)
				})
				glanceReset(w, now)
			})
			if w.warns() {
				glanceWarning(w, now)
			}
		})
}

// glancePeriod names a window and its pool.
func (a pnAccount) glancePeriod(w Allowance) {
	dim := pnMute
	if w.Stale {
		dim = pnOld
	}
	ui.Row().Style(s.Width(s.Fill), s.Height(glanceLine), s.Align(s.Center), s.Gap(glancePartGap)).Children(func() {
		pnText(periodName(w), glanceWords, dim).Style(s.NoWrap(true), s.Shrink(0))
		pnPoolLogos(w)
		if name := a.poolName(w); name != "" {
			pnText(name, glanceWords, pnOld).Style(pnFit)
		}
	})
}

// periodName is the length of a window in words.
func periodName(w Allowance) string {
	const day = minutesPerHour * hoursPerDay
	switch {
	case w.Monthly:
		return Say("每月额度", "Monthly limit")
	case w.Minutes == weeklyWindowMinutes:
		return Say("每周额度", "Weekly limit")
	case w.Minutes == day:
		return Say("每日额度", "Daily limit")
	case w.Minutes%day == 0:
		return fmt.Sprintf(Say("%d 天额度", "%d-day limit"), w.Minutes/day)
	case w.Minutes%minutesPerHour == 0:
		return fmt.Sprintf(Say("%d 小时额度", "%d-hour limit"), w.Minutes/minutesPerHour)
	}
	return fmt.Sprintf(Say("%d 分钟额度", "%d-minute limit"), w.Minutes)
}

// poolName tells a pool without a logo from the main one of the same login, which
// may have no reading: a pool that has a name of its own keeps it when alone.
func (a pnAccount) poolName(w Allowance) string {
	alone := w.PoolName == "" && !slices.ContainsFunc(a.windows, func(other Allowance) bool { return other.Pool != w.Pool })
	if alone || poolLogos(w) != nil || slices.Contains([]string{"codex", "main", "default"}, w.Pool) {
		return ""
	}
	return w.Pool
}

// glanceLeft is the share that is left. Its word stands before it in Chinese,
// and after it in English. Its age follows when only this window is old: that of
// an account whose readings are all old stands beside its name.
func (a pnAccount) glanceLeft(w Allowance, now time.Time) {
	ink, dim := pnInk, pnMute
	switch {
	case w.Stale:
		ink, dim = pnSub, pnOld
	case w.spent():
		ink = pnWarn
	}
	ui.Row().Style(s.Height(glanceValue), s.Align(s.Baseline), s.Gap(glanceWordGap)).Children(func() {
		if w.Ended {
			pnDigitsText("—", glanceShare, dim, s.Medium)
			return
		}
		word := func(shown bool) {
			if shown {
				pnText(Say("剩余", "left"), glanceWords, dim).Style(s.NoWrap(true))
			}
		}
		word(!inEnglish.Load())
		ui.Row().Style(s.Align(s.Baseline)).Children(func() {
			pnDigitsText(fmt.Sprintf("%.0f", *w.Remaining), glanceShare, ink, s.Medium)
			pnBold("%", glanceShare, ink, false)
		})
		word(inEnglish.Load())
		if w.Stale && !a.old() {
			pnText(pnAgo(w.AsOf, now), glanceWords, pnOld).Style(s.NoWrap(true), s.Margin(0, 0, 0, glancePartGap))
		}
	})
}

// glanceReset says when the reset is and counts down to it, also of a window
// that may run out before it, or says why there is none to count to.
func glanceReset(w Allowance, now time.Time) {
	w.Risk = false // which has a line of its own
	ink, dim := pnInk, pnMute
	if w.Stale {
		ink, dim = pnOld, pnOld
	}
	ui.Column().Style(s.Shrink(0), s.Align(s.End), s.Gap(glanceLineGap)).Children(func() {
		if said, ink := pnResetSaid(w); said != "" {
			pnText(said, glanceWords, ink).Style(s.NoWrap(true))
			return
		}
		ui.Row().Style(s.Height(glanceLine), s.Align(s.Center)).Children(func() {
			pnText(resetsOn(w.Reset, now), glanceWords, dim).Style(s.NoWrap(true))
		})
		ui.Row().Style(s.Height(glanceValue), s.Align(s.Center)).Children(func() {
			pnDigitsText(countdown(w.Reset, now), glanceTime, ink, s.Medium)
		})
	})
}

// resetsOn names the reset by its time today, and by its date on any other day.
func resetsOn(reset, now time.Time) string {
	at := reset.Local()
	if pnSameDay(at, now) {
		return at.Format(Say("今天 15:04 重置", "Resets today at 15:04"))
	}
	return fmt.Sprintf(Say("%s重置", "Resets %s"), tipWeekday(at))
}

// countdown is the time until then in its two largest units. A part of a minute
// counts as one, so that what is still ahead never reads as nothing.
func countdown(at, now time.Time) string {
	left := int(math.Ceil(at.Sub(now).Minutes()))
	hours, minutes := left/minutesPerHour, left%minutesPerHour
	days, rest := hours/hoursPerDay, hours%hoursPerDay
	switch {
	case days > 0 && rest > 0:
		return fmt.Sprintf(Say("%d 天 %d 小时", "%dd %dh"), days, rest)
	case days > 0:
		return fmt.Sprintf(Say("%d 天", "%dd"), days)
	case hours > 0 && minutes > 0:
		return fmt.Sprintf(Say("%d 小时 %d 分", "%dh %dm"), hours, minutes)
	case hours > 0:
		return fmt.Sprintf(Say("%d 小时", "%dh"), hours)
	}
	return fmt.Sprintf(Say("%d 分钟", "%dm"), minutes)
}

func glanceWarning(w Allowance, now time.Time) {
	ui.Row().Style(s.Width(s.Fill), s.Height(glanceWarnLine), s.Align(s.Center), s.Gap(glanceWordGap)).Children(func() {
		glyph("warning", glanceWarnIcon, pnWarn)
		pnFigureInk(pnWritten.figure(runsOut(w.Exhaust, now)), glanceWords, pnWarn).Style(pnFit)
	})
}

// runsOut says when a window may run out, as closely as pnExhaustText does: in
// minutes within two hours, at a time until tomorrow, and then on a day.
func runsOut(end, now time.Time) string {
	at, now := end.Local(), now.Local()
	var when string
	switch days := daysBetween(index.Midnight(now), index.Midnight(at)); {
	case !at.After(now):
		return Say("按当前用量，随时可能用完", "May run out any time at this pace")
	case at.Sub(now) <= soonMinutes*time.Minute:
		when = Say(" ", "in ") + countdown(at, now) + Say("后", "")
	case days == 0:
		when = at.Format(Say("今天 15:04 ", "around 15:04 today"))
	case days == 1:
		when = at.Format(Say("明天 15:04 ", "around 15:04 tomorrow"))
	default:
		when = at.Format(Say(" 1 月 2 日", "on Jan 2"))
	}
	return fmt.Sprintf(Say("按当前用量，预计%s用完", "May run out %s at this pace"), when)
}
