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

// The ledger of a billing period: how far the quota of each subscription went
// day by day, then what it is worth, down to the accounts. Picking one, here
// or in the sidebar, leaves only its line lit.

const (
	pnLedgerRow     = 38
	pnLedgerAccount = 28 // the row of an account under its subscription
	pnLedgerGap     = 7
	pnLedgerLogo    = 18
)

var pnCycles = []named{{"1", words{"上期", "Last cycle"}}, {"0", words{"本期", "This cycle"}}}

func pnLedgerPage(v *Screen, nav func(Selection)) {
	pnPage("economics", func() {
		pnHeader(v, func() {
			pnSegment(pnCycles, strconv.Itoa(v.at().Cycle), func(cycle string) {
				n := v.at()
				n.Cycle, _ = strconv.Atoi(cycle)
				nav(n)
			})
		})
	}, func() {
		picked := v.ledgerPicked()
		pnLedgerDays(v, picked)
		pnSpace(18)
		pnLedgerTable(v, picked, func(sub string) {
			n := v.at()
			if n.Subscription = sub; sub == picked {
				n.Subscription = ""
			}
			nav(n)
		})
	})
}

// ledgerPicked is the subscription that is on in the sidebar. The figures are
// the same for all, so it need not wait for them.
func (v *Screen) ledgerPicked() string {
	if sel := v.at(); sel.Page == v.Select.Page {
		return sel.Subscription
	}
	return v.Select.Subscription
}

// cycleName names the period that the figures are of.
func (v *Screen) cycleName() string {
	if v.Select.Cycle == 0 {
		return Say("本期", "This cycle")
	}
	return Say("上期", "Last cycle")
}

// ---- the chart ----

func pnLedgerDays(v *Screen, picked string) {
	days := ledgerDays(v)
	lines := ledgerLines(v.Ledger, days, picked)
	ui.Column().Style(s.Width(s.Fill), s.Shrink(0), s.Gap(14)).Children(func() {
		pnPlotTitle(Say(v.cycleName()+"额度", "Quota used"), func() {
			pnText(Say("各订阅的使用比例", "share of each plan"), 12, pnMute).Style(s.NoWrap(true), s.Margin(0, 0, 0, -12))
			pnLedgerLegend(v, lines, picked)
		})
		if len(lines) == 0 {
			pnText(Say("额度数据不足，暂时无法计算使用比例", "Too few quota readings yet to work out the share used"), 13, pnMute)
			return
		}
		plot := linePlot{
			days: days, lines: lines, about: v.cycleName() + Say("各订阅的额度使用比例", ": the share used of each plan"),
			label: func(v float64) string { return plainFigure(v) + "%" },
		}
		plot.show(func(day int) chartTip { return ledgerDayTip(v.Ledger, days[day]) })
	})
}

func ledgerDays(v *Screen) []time.Time {
	var days []time.Time
	for day := index.Midnight(v.From.Local()); day.Before(v.Until); day = day.AddDate(0, 0, 1) {
		days = append(days, day)
	}
	return days
}

// ledgerLines has a line for each subscription whose quota can be valued, the
// picked one on top. A line begins the day before the first dollar.
func ledgerLines(entries []index.LedgerEntry, days []time.Time, picked string) []dayLine {
	var out []dayLine
	for _, e := range entries {
		first := slices.IndexFunc(e.Days, func(d index.LedgerDay) bool { return d.USD >= 1 })
		if first < 0 {
			continue
		}
		line := dayLine{name: e.Subscription, tone: ledgerTone(e.Subscription)}
		if picked != "" && picked != e.Subscription {
			line.tone = pnUnpickedLine
		}
		for _, d := range e.Days[max(0, first-1):] {
			line.points = append(line.points, dayPoint{daysBetween(days[0], d.Day), d.Share * 100})
		}
		out = append(out, line)
	}
	if i := slices.IndexFunc(out, func(l dayLine) bool { return l.name == picked }); i >= 0 {
		last := out[i]
		out = append(slices.Delete(out, i, i+1), last)
	}
	return out
}

func ledgerTone(sub string) s.Color {
	tone := pnTools[toolKind(sub)]
	if bright, ok := pnLineTones[tone]; ok {
		return bright
	}
	return tone
}

func pnLedgerLegend(v *Screen, lines []dayLine, picked string) {
	if picked != "" {
		if !slices.ContainsFunc(v.Ledger, func(e index.LedgerEntry) bool { return e.Subscription == picked }) {
			pnText(fmt.Sprintf(Say("%s没有 %s 的用量", "%s: no usage of %s"), v.cycleName(), SubscriptionName(picked)), 12, pnMute)
			return
		}
		ui.Row().Style(s.Align(s.Center), s.Gap(9)).Children(func() {
			brandTint(picked, 14, pnSub)
			pnSwatchName(ledgerTone(picked), SubscriptionName(picked))
		})
		return
	}
	for _, l := range lines {
		ui.Row().Style(s.Align(s.Center), s.Gap(9)).Label(SubscriptionName(l.name)).Tooltip(SubscriptionName(l.name)).Children(func() {
			ui.Box().Style(s.Width(8), s.Height(8), s.Radius(1), s.Background(l.tone))
			brandTint(l.name, 14, pnSub)
		})
	}
}

func ledgerDayTip(entries []index.LedgerEntry, day time.Time) chartTip {
	tip := chartTip{head: day.Format(dayLayout()), width: 32}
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
		tip.sum = Say("没有用量", "No usage")
	}
	return tip
}

func ledgerShare(share *float64) string {
	if share == nil {
		return "—"
	}
	return fmt.Sprintf("%.0f%%", *share*100)
}

// ---- the table ----

func pnLedgerTable(v *Screen, picked string, pick func(sub string)) {
	names := ledgerNames(v)
	ui.Column().Style(s.Width(s.Fill), s.Shrink(0)).Children(func() {
		pnModelLine(20, func() {
			glyph("card", 15, pnIcon)
			pnSpaceAside(7)
			pnText(Say("订阅", "Plan"), 12, pnMute)
		}, pnColumnName("price", Say("已用", "Used")), pnColumnName("cycle", Say(v.cycleName()+"预估", "Est. cycle")), pnColumnName("pie", Say("使用比例", "Share used")), pnColumnName("calendar", Say("每周预估", "Est. week")))
		if len(v.Ledger) == 0 {
			pnSpace(10)
			pnText(v.cycleName()+Say("没有用量", ": no usage"), 13, pnMute)
			return
		}
		pnSpace(5)
		for i, e := range v.Ledger {
			if i > 0 {
				pnSpace(pnLedgerGap)
			}
			ground := s.Transparent
			if e.Subscription == picked {
				ground = pnCard
			}
			name := func(account string) string { return names(e.Subscription, account) }
			row := pnRowGround(ground, func() { pnMoves.line("ledger "+e.Subscription, func() { pnLedgerGroup(e, name) }) }).
				Label(SubscriptionName(e.Subscription)).Tooltip(ledgerTip(e, pnNow(v), name))
			pnTap(row, func() { pick(e.Subscription) }).Style(pnHover(pnCard))
		}
	})
}

// pnLedgerGroup is a subscription, and its accounts when there are several.
func pnLedgerGroup(e index.LedgerEntry, name func(account string) string) {
	accounts := ledgerAccounts(e)
	ui.Column().Style(s.Width(s.Fill)).Children(func() {
		used, more, _ := pnWorthUsed(e.Value)
		pnModelLine(
			pnLedgerRow, func() {
				brandTint(e.Subscription, pnLedgerLogo, pnInk)
				pnSpaceAside(pnModelIndent - pnLedgerLogo)
				pnText(SubscriptionName(e.Subscription), 14, pnInk).Style(s.MaxLines(1))
			},
			ledgerFigure(used, more, pnInk), ledgerFigure(ledgerTens(e.Value.PeriodUSD), lowerMark(e.Value), pnSub),
			ledgerFigure(ledgerShare(e.Value.UsedShare), "", pnSub), ledgerFigure(ledgerWeek(e.Value), lowerMark(e.Value), pnSub),
		)
		for _, a := range accounts {
			title := Say("账号未知", "No account named")
			if a.Account != "" {
				title = name(a.Account)
			}
			pnMoves.line("ledger "+e.Subscription+" of "+a.Account, func() { pnLedgerAccountRow(a, title) })
		}
		if len(accounts) > 0 {
			pnSpace(4)
		}
	})
}

func pnLedgerAccountRow(a index.LedgerAccount, title string) {
	more := ""
	if a.Priced < a.Count {
		more = "+"
	}
	pnModelLine(
		pnLedgerAccount, func() {
			pnSpaceAside(pnModelIndent)
			pnText(title, 13, pnMute).Style(s.MaxLines(1))
		},
		ledgerFigure(pnMoney(&a.USD), more, pnMute), ledgerFigure(ledgerTens(a.PeriodUSD), "", pnMute),
		ledgerFigure(ledgerShare(accountShare(a)), "", pnMute), ledgerFigure(ledgerTens(a.WeekUSD), "", pnMute),
	)
}

// accountShare is what an account used of its own quota, unknown without an
// estimate and when it used more than that.
func accountShare(a index.LedgerAccount) *float64 {
	if a.PeriodUSD == nil || a.USD > *a.PeriodUSD {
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

// lowerMark marks an estimate that leaves something out.
func lowerMark(e *index.ExpectedValue) string {
	if e.LowerBound {
		return "+"
	}
	return ""
}

// ledgerNames gives an account its alias, else its number, the same one as on
// the other pages. Accounts that only the requests name come after those.
func ledgerNames(v *Screen) func(sub, account string) string {
	all := *v
	all.Select.Subscription = ""
	ids := map[string][]string{}
	for _, a := range pnAccounts(&all) {
		ids[a.sub] = append(ids[a.sub], a.id)
	}
	for _, known := range ids {
		slices.Sort(known)
	}
	for _, e := range v.Ledger {
		for _, a := range e.Accounts {
			if !slices.Contains(ids[e.Subscription], a.Account) {
				ids[e.Subscription] = append(ids[e.Subscription], a.Account)
			}
		}
	}
	return func(sub, account string) string {
		if alias := v.Aliases[account]; alias != "" {
			return pnCut(alias, 10)
		}
		return fmt.Sprintf(Say("账号 %d", "Account %d"), slices.Index(ids[sub], account)+1)
	}
}

// ledgerTip says which days the figures of a subscription are of, and what
// they rest on.
func ledgerTip(e index.LedgerEntry, now time.Time, name func(account string) string) string {
	v := e.Value
	lines := []string{fmt.Sprintf(Say("账期 %s 至 %s", "Billing cycle: %s to %s"), v.From.Local().Format(dayLayout()), v.End.Add(-time.Second).Local().Format(dayLayout()))}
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
	if e.Paid != nil {
		paid := Say("已付 ", "Paid ") + pnUSD(e.Paid)
		if v.Used.Estimate != nil {
			paid += fmt.Sprintf(Say("，已用为实付的 %.1f 倍", ", used %.1f times as much"), *v.Used.Estimate / *e.Paid)
		}
		lines = append(lines, paid)
	}
	return strings.Join(append(lines, worthTip(v, now, name)), "\n")
}
