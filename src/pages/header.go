package pages

import (
	"fmt"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const pnBarHeight = 28

var pnPeriods = []named{{"", words{"今天", "Today"}}, {"7d", words{"7 天", "7 days"}}, {periodMonth, words{"账期", "Cycle"}}}

// pnHeader is the time of the page at the left and its switches at the right.
func pnHeader(v *Screen, switches ...func()) {
	pnHeaderRow(v, func() { pnTimeBar(v) }, switches)
}

// pnRangeHeader has a time bar to pick a range with, and the switch for the
// usual ones.
func pnRangeHeader(v *Screen, nav func(Selection), switches ...func()) {
	pnHeaderRow(v, func() { pnRangeBar(v, nav) }, append(switches, pnPeriodSwitch(v, nav)))
}

func pnHeaderRow(v *Screen, bar func(), switches []func()) {
	ui.Row().Style(s.Width(s.Fill), s.Height(pnBarHeight), s.Shrink(0), s.Align(s.Center), s.Gap(10)).Children(func() {
		bar()
		pnHeaderNotes(v)
		ui.Spacer()
		for _, one := range switches {
			one()
		}
	})
}

func pnPeriodSwitch(v *Screen, nav func(Selection)) func() {
	return func() {
		on := v.at().timeRange
		if on.Back > 0 {
			on.Period = periodCustom // an earlier period is none of the usual ones
		}
		pnSegment(pnPeriods, on.Period, func(period string) {
			pnTime.leave(v, nav, timeRange{Period: period})
		})
	}
}

func pnTimeBar(v *Screen) {
	from, until := pnSpan(v)
	if from == "" {
		return
	}
	ui.Row().Style(s.Height(pnBarHeight), s.Shrink(0), s.Align(s.Center), s.Gap(10), s.Padding(0, 12), s.Radius(pnRadius), s.Background(pnTrack)).Children(func() {
		glyph("calendar", 15, pnIconLit)
		pnText(from, 13, pnInk)
		glyph("arrow", 14, pnArrow)
		pnText(until, 13, pnInk)
	})
}

// pnSpan names the first and the last day of the range, 现在 while it runs.
func pnSpan(v *Screen) (from, until string) {
	if v.From.IsZero() {
		return "", ""
	}
	from = dateText(v.From.Local(), pnNow(v))
	if v.Until.IsZero() || !v.Until.Before(pnNow(v)) {
		return from, Say("现在", "Now")
	}
	return from, dateText(v.Until.Add(-time.Second).Local(), pnNow(v))
}

// pnFit shortens a text where its line is full.
var pnFit = s.Of(s.MaxLines(1), s.Shrink(1), s.MinWidth(0))

// pnHeaderNotes says what the figures rest on, and only when there is
// something to say: a subscription that was inferred, usage that has no
// account yet, and gaps in the records.
func pnHeaderNotes(v *Screen) {
	t := v.Total
	switch {
	case v.Select.Subscription != "" && t.Unbound > 0:
		pnText(pnInferredShare(t)+Say("按工具推断", " inferred from the tool"), 12, pnMute).Style(pnFit).
			Tooltip(Amount(t.Unbound, "次请求无法确认归属，已根据工具和连接方式归入 ", "request") + Say("", " without a confirmed plan, counted as ") + SubscriptionName(v.Select.Subscription))
	case t.Attribution != nil && *t.Attribution > 0 && *t.Attribution < 1:
		pnText(fmt.Sprintf(Say("已归属 %s", "%s assigned"), pnFrac(t.Attribution)), 12, pnMute).Style(pnFit).
			Tooltip(fmt.Sprintf(Say("已归属 %s，未归属 %s Token", "%s tokens assigned to a plan, %s not"), pnCompact(t.Attributed), pnCompact(t.Unattributed)))
	}
	if v.Notice != "" {
		ui.Row().Style(s.Align(s.Center), s.Gap(5), s.Shrink(1), s.MinWidth(0)).Label(v.Notice).Tooltip(v.Notice).Children(func() {
			glyph("info", 14, pnMute)
			pnText(Say("记录不完整", "Records incomplete"), 12, pnMute).Style(pnFit)
		})
	}
}

// pnInferredShare is the part of the requests whose subscription was inferred.
// It never rounds a part to all or to none.
func pnInferredShare(t stats) string {
	if t.Unbound >= t.Requests {
		return Say("全部", "All")
	}
	share := float64(t.Unbound) / float64(t.Requests) * 100
	return fmt.Sprintf(Say("%.0f%% ", "%.0f%%"), min(max(share, 1), 99))
}
