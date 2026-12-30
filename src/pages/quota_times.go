package pages

import (
	"fmt"
	"math"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Keep the reset above the forecast on both pages. The time between them
// is in the tooltip and also on the page of a single subscription.

const pnWhenLead = 2 // between two lines

var pnRunsOutWords = words{"用完", "runs out"}

func (size windowLook) when(a Allowance, now time.Time) {
	ui.Column().Style(s.Width(s.Fill), s.Gap(pnWhenLead)).Children(func() {
		pnWindowReset(a, now)
		if a.warns() {
			windowMoment{when: pnRunsOut(a.Exhaust, now), early: true}.draw()
		}
		if size == pnLargeWindow && a.fallsShort() {
			ui.Row().Style(s.Height(pnWhenLine), s.Shrink(0), s.Align(s.Center), s.Padding(0, 0, 0, pnWhenIcon+pnWhenGap)).Children(func() {
				pnText(pnEarlyText(a, now), pnWhenWords, pnWarn).Style(s.NoWrap(true), s.FontFeatures(pnDigits))
			})
		}
	})
}

// whenTall is the extra space reserved for a forecast in the overview.
func (a Allowance) whenTall() float32 {
	if a.warns() {
		return pnWhenLine + pnWhenLead
	}
	return 0
}

// fallsShort reports a window that may run out at a known time before the one of
// its reset.
func (a Allowance) fallsShort() bool { return a.warns() && a.Reset.After(a.Exhaust) }

func pnWindowReset(a Allowance, now time.Time) {
	if said, ink := pnResetSaid(a); said != "" {
		ui.Row().Style(s.Height(pnWhenLine), s.Shrink(0), s.Align(s.Center)).Children(func() {
			pnText(said, pnWhenSize, ink).Style(s.NoWrap(true))
		})
		return
	}
	if a.Reset.After(now) {
		windowMoment{when: pnMomentText(a.Reset, now, pnResets).short(), old: a.Stale}.draw()
	}
}

// pnRunsOut says about when a window may run out, by the clock like the reset
// above it. Past tomorrow it names only the day: a forecast that far ahead has no
// minutes.
func pnRunsOut(end, now time.Time) whenText {
	if !end.After(now) {
		return whenText{what: words{pnEmpty.zh, pnRunsOutWords.en}, at: Say("随时", "any time")}
	}
	when := pnMomentText(end, now, pnRunsOutWords)
	switch {
	case when.week:
		when.date, when.at = "", ""
	case when.date != "":
		when.day, when.at = "", ""
	case inEnglish.Load() && pnSameDay(end, now):
		when.day = "" // the hour is what counts, and takes its room
	}
	switch {
	case when.day != "":
		when.day = Say("预计", "~") + when.day
	case when.date != "":
		when.date = Say("预计 ", "~") + when.date
	default:
		when.at = "~" + when.at
	}
	return when
}

// pnEarlyText is how long an account would have to do without the window.
func pnEarlyText(a Allowance, now time.Time) string {
	from := a.Exhaust
	if from.Before(now) {
		from = now
	}
	return fmt.Sprintf(Say("比重置早约 %s", "~%s before reset"), roughTime(a.Reset.Sub(from)))
}

// roughTime rounds a time to what an estimate can tell.
func roughTime(d time.Duration) string {
	const half, dayAndHalf = hoursPerDay / 2, 36 * time.Hour
	switch {
	case d < soonMinutes*time.Minute:
		return fmt.Sprintf(Say("%.0f 分钟", "%.0fm"), max(1, math.Round(d.Minutes())))
	case d < dayAndHalf:
		return fmt.Sprintf(Say("%.0f 小时", "%.0fh"), math.Round(d.Hours()))
	}
	return fmt.Sprintf(Say("%s 天", "%sd"), pnDec(math.Round(d.Hours()/half)/2))
}
