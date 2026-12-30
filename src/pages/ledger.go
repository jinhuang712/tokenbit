package pages

import (
	"cmp"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/tokenbit/src/index"
)

// The ledger of a billing cycle: how far the quota of each subscription went
// day by day, then what it is worth, down to the accounts. The sidebar decides
// which of them are here at all. Picking one here is about the chart alone.

const (
	pnLedgerRow     = pnLedgerLead + pnLedgerProof
	pnLedgerLead    = 22 // the name of a subscription and its figures
	pnLedgerProof   = 16 // what was paid, and what the figures rest on
	pnLedgerAccount = 28 // the row of an account under its subscription
	pnLedgerGap     = 7
	pnLedgerLogo    = 18

	pnLedgerNoteTall = 24
)

var pnLedgerPeriods = []named{{"1", words{"上一账期", "Last billing period"}}, {"0", words{"本账期", "This billing period"}}}

func pnLedgerPage(v *Screen, nav func(Selection)) {
	pnPage("economics", func() {
		pnHeader(v, nav, func() {
			pnSegment(pnLedgerPeriods, strconv.Itoa(v.at().BillingCycle), func(before string) {
				n := v.at()
				n.BillingCycle, _ = strconv.Atoi(before)
				nav(n)
			})
		})
	}, func() {
		entries := v.ledgerShown()
		focus := newLedgerFocus(entries)
		pnLedgerDays(v, entries, focus)
		pnSpace(8)
		pnLedgerNote(v, entries, nav)
		if len(entries) > 0 {
			pnLedgerTable(v, entries, focus)
		}
	})
}

// ledgerPicked are the subscriptions that are on in the sidebar. The figures are
// the same for all, so it need not wait for them.
func (v *Screen) ledgerPicked() Subs {
	if sel := v.at(); sel.Page == v.Select.Page {
		return sel.Subscription
	}
	return v.Select.Subscription
}

// ledgerShown are the subscriptions that the sidebar leaves in.
func (v *Screen) ledgerShown() []index.LedgerEntry {
	return ledgerOf(v.Ledger, v.ledgerPicked())
}

// ledgerOf are the entries of the picked subscriptions, all without a pick.
func ledgerOf(entries []index.LedgerEntry, picked Subs) []index.LedgerEntry {
	if !picked.Any() {
		return entries
	}
	return slices.DeleteFunc(slices.Clone(entries), func(e index.LedgerEntry) bool { return !picked.Has(e.Subscription) })
}

// ledgerUnused says which of the picked subscriptions have nothing to show, or
// that there is nothing at all.
func (v *Screen) ledgerUnused() string {
	if len(v.Ledger) == 0 {
		return v.periodName() + Say("没有用量", ": no usage")
	}
	unused := v.ledgerPicked()
	for _, e := range v.Ledger {
		unused = unused.Without(e.Subscription)
	}
	if !unused.Any() {
		return ""
	}
	return fmt.Sprintf(Say("%s没有 %s 的用量", "%s: no usage of %s"), v.periodName(), unused.Names())
}

// periodName names the period that the figures are of.
func (v *Screen) periodName() string {
	if v.Select.BillingCycle == 0 {
		return Say("本期", "This period")
	}
	return Say("上期", "Last period")
}

// ---- the chart ----

func pnLedgerDays(v *Screen, entries []index.LedgerEntry, focus ledgerFocus) {
	days := ledgerDays(v)
	ui.Column().Style(s.Width(s.Fill), s.Shrink(0), s.Gap(14)).Children(func() {
		pnPlotTitle("pie", Say(v.periodName()+"额度", "Quota used"), func() {
			ui.Text(focus.about).Style(s.FontSize(12), s.TextColor(pnMute), pnFit, s.Margin(0, 0, 0, -12))
			focus.legend(ledgerLines(entries, days, ""))
		})
		if len(entries) == 0 {
			pnText(v.ledgerUnused(), 13, pnMute)
			return
		}
		ui.Dynamic(func() { pnLedgerPlot(v, entries, days, focus) })
	})
}

// pnLedgerPlot draws the plan that stands alone, or all of them with the one
// under the pointer brought forward.
func pnLedgerPlot(v *Screen, entries []index.LedgerEntry, days []time.Time, focus ledgerFocus) {
	only := Subs(focus.alone())
	lines := ledgerLines(entries, days, only)
	switch {
	case len(lines) == 0 && only.Any():
		ui.Row().Style(s.Height(pnModelPlot + pnPlotFoot)).Children(func() { // so that the rows below stay where they are
			pnText(only.Names()+Say("：额度数据不足，没有可画的比例", ": too few quota readings for a line"), 13, pnMute)
		})
		return
	case len(lines) == 0:
		pnText(Say("额度数据不足，暂时无法计算使用比例", "Too few quota readings yet to work out the share used"), 13, pnMute)
		return
	}
	plot := linePlot{
		line: timeline{starts: days, open: -1}, lines: bringForward(lines, focus.over.Get()), about: v.periodName() + Say("各订阅的额度使用比例", ": the share used of each plan"),
		label: func(v float64) string { return plainFigure(v) + "%" },
	}
	plot.show(func(day int) chartTip { return ledgerDayTip(ledgerOf(entries, only), days[day]) })
}

func ledgerDays(v *Screen) []time.Time {
	var days []time.Time
	for day := index.Midnight(v.From.Local()); day.Before(v.Until); day = index.MidnightAfter(day, 1) {
		days = append(days, day)
	}
	return days
}

// ledgerLines has a line for each subscription whose quota can be valued, or
// for the picked ones alone. A line begins the day before the first dollar.
func ledgerLines(entries []index.LedgerEntry, days []time.Time, picked Subs) []dayLine {
	var out []dayLine
	for _, e := range ledgerOf(entries, picked) {
		first := slices.IndexFunc(e.Days, func(d index.LedgerDay) bool { return d.USD >= 1 })
		if first < 0 {
			continue
		}
		line := dayLine{name: e.Subscription, tone: ledgerTone(e.Subscription)}
		for _, d := range e.Days[max(0, first-1):] {
			line.points = append(line.points, dayPoint{daysBetween(days[0], d.Day), d.Share * 100})
		}
		out = append(out, line)
	}
	return out
}

func ledgerTone(sub string) s.Color { return subscriptionTone(sub) }

func ledgerDayTip(entries []index.LedgerEntry, day time.Time) chartTip {
	const wide = 62 // the name of the last column
	tip := chartTip{head: day.Format(dayLayout()), width: wide, columns: [2]string{Say("等价估值", "API value"), Say("已用比例", "Share used")}}
	type figure struct {
		sub string
		index.LedgerDay
	}
	var figures []figure
	for _, e := range entries {
		i := slices.IndexFunc(e.Days, func(d index.LedgerDay) bool { return d.Day.Equal(day) })
		if i >= 0 && e.Days[i].USD >= 1 {
			figures = append(figures, figure{e.Subscription, e.Days[i]})
		}
	}
	slices.SortStableFunc(figures, func(a, b figure) int { return cmp.Compare(b.Share, a.Share) })
	for _, f := range figures {
		tip.rows = append(tip.rows, tipRow{tone: ledgerTone(f.sub), name: SubscriptionName(f.sub), aside: pnMoney(&f.USD), value: ledgerShare(&f.Share)})
	}
	if len(figures) == 0 {
		tip.sum, tip.columns = Say("没有用量", "No usage"), [2]string{}
	}
	return tip
}

func ledgerShare(share *float64) string {
	if share == nil {
		return "—"
	}
	return shareText(*share, 1)
}

// overShare stands for the share of an estimate that is less than what was used.
const overShare = ">100%"

// ---- the table ----

// pnLedgerNote says what holds for all of the rows below. Where the filter of
// the sidebar leaves none, it leads back from there.
func pnLedgerNote(v *Screen, entries []index.LedgerEntry, nav func(Selection)) {
	ui.Row().Style(s.Width(s.Fill), s.Height(pnLedgerNoteTall), s.Shrink(0), s.Align(s.Center), s.Gap(pnTitleGap)).Children(func() {
		if len(entries) > 0 {
			glyph("info", pnTitleIcon, pnIcon)
			pnText(ledgerNote(entries), 12, pnSub).Style(pnFit)
		}
		if len(entries) > 0 || !v.ledgerPicked().Any() {
			pnFocus.skip()
			return
		}
		ui.Spacer()
		pnLink(Say("显示全部", "Show all"), func() {
			all := v.at()
			all.Subscription = ""
			nav(all)
		})
	})
}

// ledgerNote says what kind of money the figures are, and that their plans are
// inferred where that goes for every row.
func ledgerNote(entries []index.LedgerEntry) string {
	text := Say("估值按 API 价格折算", "Estimates use API prices.")
	if slices.ContainsFunc(entries, func(e index.LedgerEntry) bool { return e.Paid != nil && *e.Paid > 0 }) {
		text += Say("，实付按付款记录统计", " Paid amounts come from your records.")
	}
	if ledgerInferred(entries) {
		text += Say(" · 订阅归属均按工具推断", " All usage is assigned to plans by tool.")
	}
	return text
}

// ledgerInferred reports that every request of every entry has its plan from
// the tool alone.
func ledgerInferred(entries []index.LedgerEntry) bool {
	return len(entries) > 0 && !slices.ContainsFunc(entries, func(e index.LedgerEntry) bool {
		used := e.Value.Used
		return used.Unassigned == 0 || used.Unassigned < used.Count
	})
}

func pnLedgerTable(v *Screen, entries []index.LedgerEntry, focus ledgerFocus) {
	evidence := ledgerEvidence
	if ledgerInferred(entries) { // which the note above says once
		evidence = ledgerBasis
	}
	ui.Column().Style(s.Width(s.Fill), s.Shrink(0)).Children(func() {
		pnModelLine(20, func() {
			glyph("card", 15, pnIcon)
			pnSpaceAside(7)
			pnText(Say("订阅", "Plan"), 12, pnMute)
		}, pnColumnName("price", Say("已用估值", "Value used")), pnColumnName("cycle", Say(v.periodName()+"额度预估", "Est. full period")), pnColumnName("pie", Say("已用比例", "Share used")), pnColumnName("calendar", Say("每周额度预估", "Est. full week")))
		pnSpace(5)
		for i, e := range entries {
			if i > 0 {
				pnSpace(pnLedgerGap)
			}
			pnLedgerEntry(v, e, focus, evidence(e.Value, pnNow(v)))
		}
		if unused := v.ledgerUnused(); unused != "" {
			pnSpace(pnLedgerGap)
			pnText(unused, 12, pnMute)
		}
	})
}

func pnLedgerEntry(v *Screen, e index.LedgerEntry, focus ledgerFocus, evidence string) {
	name, bill, paid := v.accountNames(e.Subscription).of, v.billing(e.Subscription, e.Value), v.ledgerPaid(e)
	proof := func() { pnLedgerEvidence(paid.words(), evidence) }
	row := pnRowGround(func() {
		focus.mark(e.Subscription)
		pnMoves.line("ledger "+e.Subscription, func() { pnLedgerGroup(e, bill, name, proof) })
	}).Label(SubscriptionName(e.Subscription))
	card := ledgerCard(e, bill, pnNow(v), name)
	paid.explain(&card)
	card.say(tipLine{icon: "pie", text: ledgerTapHint()})
	card.over(row, pnTipBelow)
	focus.bind(row, e.Subscription).Style(focus.ground(e.Subscription))
}

// pnLedgerGroup is a subscription with what proves its figures, and its accounts
// when there are several.
func pnLedgerGroup(e index.LedgerEntry, bill billing, name func(account string) string, proof func()) {
	accounts := ledgerAccounts(e)
	ui.Column().Style(s.Width(s.Fill)).Children(func() {
		used, more, _ := pnWorthUsed(e.Value)
		pnModelLine(
			pnLedgerLead, func() {
				brandTint(e.Subscription, pnLedgerLogo, pnInk)
				pnSpaceAside(pnModelIndent - pnLedgerLogo)
				pnText(SubscriptionName(e.Subscription), 14, pnInk).Style(s.NoWrap(true), s.Shrink(0))
				pnSpaceAside(8)
				pnLedgerCharge(ledgerCharge(e, bill))
			},
			ledgerFigure(used, more, pnInk), ledgerFigure(ledgerTens(e.Value.PeriodUSD), lowerMark(e.Value), pnSub),
			ledgerFigure(ledgerPart(e.Value), "", pnSub), ledgerFigure(ledgerWeek(e.Value), lowerMark(e.Value), pnSub),
		)
		proof()
		for _, a := range accounts {
			title := Say("账号未知", "No account named")
			if a.Account != "" {
				title = name(a.Account)
			}
			pnMoves.line("ledger "+e.Subscription+" of "+a.Account, func() { pnLedgerAccountRow(a, title, bill.of(a.Account)) })
		}
		if len(accounts) > 0 {
			pnSpace(4)
		}
	})
}

// ledgerCharge is the caption beside a subscription: the next charge while
// the period runs, and the days of one that is over. An account that is alone
// has no row to carry its own day, so that stands here. more is what is left
// out where the names of the figures come close.
func ledgerCharge(e index.LedgerEntry, bill billing) (text, more string) {
	if bill.over {
		if bill.cycle == byCalendar {
			more = "· " + calendarMonth()
		}
		return cycleSpan(e.Value), more
	}
	if bill.byAccount() && len(e.Accounts) == 1 && len(ledgerAccounts(e)) == 0 {
		if next, ok := bill.ownNext(e.Accounts[0].Account); ok {
			return nextText(next), ""
		}
	}
	switch {
	case bill.byAccount():
		return Say("按账号扣费", "By account"), ""
	case bill.basis == byCalendar:
		return calendarMonth(), ""
	}
	return nextText(bill.next), ""
}

func pnLedgerCharge(text, more string) {
	ui.Row().Style(s.Height(16), s.MinWidth(0), s.Shrink(1), s.Gap(4), s.Wrap(true), s.Overflow(s.ClipY)).Children(func() {
		for _, part := range []string{text, more} {
			if part == "" {
				continue
			}
			ui.Row().Style(s.Height(16), s.Shrink(0), s.Align(s.Center)).Children(func() {
				pnText(part, 12, pnMute).Style(s.NoWrap(true), s.FontFeatures(pnDigits))
			})
		}
	})
}

func pnLedgerAccountRow(a index.LedgerAccount, title, charge string) {
	value, more := accountValue(a)
	share, lower := ledgerShare(accountShare(a)), ""
	if a.Exceeded() {
		share, lower = overShare, "+"
	}
	pnModelLine(
		pnLedgerAccount, func() {
			pnSpaceAside(pnModelIndent)
			pnText(title, 13, pnMute).Style(pnFit)
			if charge != "" {
				pnSpaceAside(8)
				pnText(charge, 12, pnMute).Style(s.NoWrap(true), s.Shrink(0), s.FontFeatures(pnDigits))
			}
		},
		ledgerFigure(value, more, pnMute), ledgerFigure(ledgerTens(a.PeriodUSD), lower, pnMute),
		ledgerFigure(share, "", pnMute), ledgerFigure(ledgerTens(a.WeekUSD), lower, pnMute),
	)
}

func accountValue(a index.LedgerAccount) (string, string) {
	if a.Count > 0 && a.Priced == 0 {
		return "—", ""
	}
	more := ""
	if a.Priced < a.Count {
		more = "+"
	}
	return pnMoney(&a.USD), more
}

// accountShare is what an account used of its own quota, unknown without an
// estimate and when it used more than that.
func accountShare(a index.LedgerAccount) *float64 {
	if a.PeriodUSD == nil || *a.PeriodUSD <= 0 || a.USD > *a.PeriodUSD || a.Count > 0 && a.Priced == 0 {
		return nil
	}
	share := a.USD / *a.PeriodUSD
	return &share
}

// ledgerAccounts are the rows under a subscription. One alone would only
// repeat it.
func ledgerAccounts(e index.LedgerEntry) []index.LedgerAccount {
	out := slices.Clone(e.Accounts)
	if e.Unnamed >= 1 {
		out = append(out, index.LedgerAccount{USD: e.Unnamed})
	}
	if len(out) < 2 {
		return nil
	}
	return out
}

func ledgerFigure(text, more string, ink s.Color) func() {
	weight := s.Regular
	if ink == pnInk {
		weight = s.Medium
	}
	return func() {
		ui.Row().Children(func() {
			pnDigitsText(text, 13, ink, weight)
			if more != "" {
				pnText(more, 13, pnOld)
			}
		})
	}
}

func ledgerTens(usd *float64) string {
	if usd == nil {
		return "—"
	}
	return pnTens(*usd)
}

func ledgerWeek(e *index.ExpectedValue) string {
	if e.WeekUSD == nil {
		return "—"
	}
	return pnTens(pnWeek(e))
}

// ledgerPart is the share of a subscription.
func ledgerPart(e *index.ExpectedValue) string {
	if e.Exceeded() {
		return overShare
	}
	return ledgerShare(e.UsedShare)
}

// lowerMark marks an estimate that leaves something out.
func lowerMark(e *index.ExpectedValue) string {
	if e.LowerBound {
		return "+"
	}
	return ""
}

// ledgerTip says which days the figures of a subscription are of, why those,
// and what the figures rest on.
func ledgerTip(e index.LedgerEntry, bill billing, now time.Time, name func(account string) string) string {
	v := e.Value
	lines := []string{periodText(v), bill.tip(name)}
	_, _, why := pnWorthUsed(v)
	if why != "" {
		lines = append(lines, why)
	}
	if v.Used.Unassigned > 0 {
		lines = append(lines, pnInferredShare(asStats(v.Used))+Say("的请求按工具推断归属", " of the requests were assigned by their tool"))
	}
	if e.ByReadings && len(ledgerAccounts(e)) > 0 {
		lines = append(lines, Say("请求中没有账号信息，已根据当时的额度数据归入对应账号", "The requests name no account, so the quota readings of the time decide"))
	}
	return strings.Join(append(lines, worthTip(v, now, name)), "\n")
}
