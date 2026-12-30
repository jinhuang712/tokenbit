package pages

import (
	"fmt"
	"math"
	"slices"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/tokenbit/src/index"
)

// The view of one subscription. It leads with what is left now, goes on with what
// the quota of the billing cycle is worth, since only here can that be asked, and
// ends with the days of the range and the models that used it.

const (
	pnModelRows = 5 // more models than this share the last row
	pnModelRow  = 30
	pnBandText  = 16 // a line of the name over the windows of an account
	pnBandLead  = 2  // between two of them
	pnBandApart = 8  // to the name beside it
)

func pnSubscription(v *Screen, nav func(Selection), mute func(string), b *accountBoard) {
	pnQuotaBand(v, nav, mute, b)
	pnSpace(26)
	if v.Expected != nil {
		pnWorth(v)
		pnSpace(22)
	}
	// The plot may still have yesterday's hours when today is empty.
	if peak, _ := pnTop(v.Usage); peak == 0 && v.Total.Requests == 0 && len(v.Models) == 0 {
		pnEmptyUsage(v)
		return
	}
	pnScope(v)
	pnSpace(pnScopeGap)
	pnDaily(v, pnPlotHeight, nav)
	pnSpace(18)
	pnModels(v, nav)
}

// ---- what the period is worth ----

func pnWorthFigure(icon, label, value, more string) ui.Element {
	return pnFigureAt(22, s.Of(s.Grow(1), s.Basis(0), s.MinWidth(0)), pnFigureName{icon, label}, value, more)
}

// pnWorthUsed is what the period has used so far. The official reading of a
// quota month counts every machine, so it goes first. Without one, the share of
// a plan with published limits is of the usage on this computer.
func pnWorthUsed(e *index.ExpectedValue) (text, more, tip string) {
	if e.QuotaMonth && e.UsedShare != nil {
		used := *e.UsedShare * *e.PeriodUSD
		return pnTens(used), "", Say("根据官方的每月用量折算，包括其他设备\n本机记录的用量为 ", "From the official monthly reading, with other devices\nOn record on this computer: ") + pnMoney(e.Used.Estimate)
	}
	t := asStats(e.Used)
	more, tip = pnUnpriced(t)
	return pnMoney(t.USD), more, tip
}

// pnTens rounds an estimate to ten dollars, and a small one to whole
// dollars: the readings are whole percents, so finer digits would claim too
// much.
func pnTens(usd float64) string {
	if usd > 0 && usd < 1 {
		return "<$1"
	}
	return "$" + pnComma(int64(pnRoundTens(usd)))
}

func pnRoundTens(usd float64) float64 {
	if usd < 100 {
		return math.Round(usd)
	}
	return math.Round(usd/10) * 10
}

// pnWeek adds the weeks of the accounts as they are written beside them, so
// that the page adds up.
func pnWeek(e *index.ExpectedValue) float64 {
	if e.ByLimits() {
		return *e.WeekUSD
	}
	var week float64
	for _, a := range e.Accounts {
		week += pnRoundTens(a.WeekUSD)
	}
	return week
}

// pnWorthTip says what the estimate rests on, and where it can be wrong.
func pnWorthTip(v *Screen) string {
	return worthTip(v.Expected, pnNow(v), v.accountNames(v.Select.Subscription.One()).apart)
}

func worthTip(e *index.ExpectedValue, now time.Time, name func(account string) string) string {
	if e.PeriodUSD == nil {
		return Say("需要同一时段的额度数据和本机用量，才能估算", "The estimate needs quota readings and local usage of the same time")
	}
	if e.ByLimits() {
		return fmt.Sprintf(Say("采用官方公布的每月和每周上限\n按本机使用过的 %s 计算，其他模型的上限不同", "The published limits of a month and a week\nWorked out for %s, as used on this computer; other models have other limits"), strings.Join(e.Models, Say("、", ", ")))
	}
	lines := []string{Say("根据近 30 天的用量和额度数据估算", "Estimated from the usage and quota readings of the last 30 days")}
	if !e.End.After(now) {
		lines[0] = Say("根据该期的用量和额度数据估算", "Estimated from the usage and quota readings of that period")
	}
	for _, a := range e.Accounts {
		line := strings.TrimSpace(fmt.Sprintf(Say("%s 每周 %s", "%s %s a week"), name(a.Account), pnTens(a.WeekUSD)))
		if a.Windows > 1 {
			line += fmt.Sprintf(Say("（共 %d 个时段，%s 至 %s）", " (%d stretches: %s to %s)"), a.Windows, pnTens(a.LowUSD), pnTens(a.HighUSD))
		}
		lines = append(lines, line)
	}
	switch {
	case e.Exceeded():
		return strings.Join(append(lines, Say("已用超过此估值，额度可能主要用于其他电脑", "More was used than this estimate, so most of the quota probably went to other computers")), "\n")
	case e.LowerBound:
		lines = append(lines, lowerReason(e))
	}
	return strings.Join(append(lines, Say("不包括其他电脑上的用量，因此结果会偏低", "Usage on other computers is not in it, which makes the result too low")), "\n")
}

// pnElapsed sets the used share against the time that has passed.
func pnElapsed(e *index.ExpectedValue, now time.Time) string {
	return periodText(e) + fmt.Sprintf(Say("，时间已过 %.0f%%", ", with %.0f%% of the time gone"), timeGone(e, now))
}

// timeGone is how much of the period has passed, in percent.
func timeGone(e *index.ExpectedValue, now time.Time) float64 {
	passed := float64(now.Sub(e.From)) / float64(e.End.Sub(e.From))
	return min(max(passed, 0), 1) * 100
}

// periodText names the period of an estimate with its first and last day.
func periodText(e *index.ExpectedValue) string {
	text := Say("账期 %s 至 %s", "Billing cycle: %s to %s")
	if e.QuotaMonth {
		text = Say("额度月 %s 至 %s", "Quota month: %s to %s")
	}
	return fmt.Sprintf(text, e.From.Local().Format(dayLayout()), e.End.Add(-time.Second).Local().Format(dayLayout()))
}

// pnShareLine is one line of blocks across the page, lit up to share.
func pnShareLine(share float64, tone s.Color) ui.Element {
	lit := pnMoves.to("share", 0, float32(share))
	return ui.Box().Style(s.Width(s.Fill), s.Height(pnBlock)).Draw(func(p *ui.Painter, r ui.Rect) {
		n, share := max(2, int(r.W/pnBlockPitch)), lit.now(p)
		pitch := (r.W - pnBlock) / float32(n-1) // the last block ends at the edge
		for i := range n {
			c := pnOff
			if float32(i) < share*float32(n) {
				c = tone.Alpha(.8)
			}
			p.Fill(ui.Rect{X: r.X + float32(i)*pitch, Y: r.Y, W: pnBlock, H: pnBlock}, c, pnBlockRound)
		}
	})
}

// ---- what is left ----

// pnQuotaBand sets the windows of every account side by side, four to a line.
func pnQuotaBand(v *Screen, nav func(Selection), mute func(string), b *accountBoard) {
	accounts := b.accounts(v)
	ui.Column().Style(s.Width(s.Fill), s.Shrink(0), s.Gap(14)).Children(func() {
		pnQuotaTitle()
		if len(accounts) == 0 {
			pnNoQuota(v, nav)
			return
		}
		for _, line := range pnQuotaLines(accounts) {
			pnBandLine(v, line, mute)
		}
	})
}

// pnBandLine draws the accounts of one line. An account that is alone has no
// name to show, but an old reading always tells its age, and a billing day of
// its own when that is. The names are a row of their own, so that one with two
// lines moves all the windows alike.
func pnBandLine(v *Screen, line []pnAccount, mute func(string)) {
	now, bill := pnNow(v), v.billing(v.Select.Subscription.One(), v.Expected)
	row := func(cell func(a pnAccount)) {
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Start)).Children(func() {
			free := pnQuotaCells
			for _, a := range line {
				free -= a.columns()
				ui.Column().Style(s.Grow(float32(a.columns())), s.Basis(0), s.MinWidth(0)).Children(func() { cell(a) })
			}
			if free > 0 {
				ui.Box().Style(s.Grow(float32(free)), s.Basis(0))
			}
		})
	}
	ui.Column().Style(s.Width(s.Fill), s.Gap(10)).Children(func() {
		if slices.ContainsFunc(line, func(a pnAccount) bool {
			return a.name != "" || a.ageByName() || bill.of(a.id) != "" || (a.allReset() && pnAccountWeek(v.Expected, a.id) > 0)
		}) {
			row(func(a pnAccount) { pnBandName(v, a, bill.of(a.id), now) })
		}
		row(func(a pnAccount) { pnBandWindows(a, now, mute, Led(v.Select)) })
	})
}

// pnQuotaLines breaks the accounts into lines of at most four windows.
func pnQuotaLines(accounts []pnAccount) [][]pnAccount {
	var lines [][]pnAccount
	room := 0
	for _, a := range accounts {
		if a.columns() > room {
			lines = append(lines, nil)
			room = pnQuotaCells
		}
		lines[len(lines)-1] = append(lines[len(lines)-1], a)
		room -= a.columns()
	}
	return lines
}

// pnBandName is an account over its windows. A long alias is cut, and never
// hides the age beside it. charge is the next one of the account, when that is
// on another day than for the subscription: where it has no room it takes a
// second line. What the account is worth is left out before that.
func pnBandName(v *Screen, a pnAccount, charge string, now time.Time) {
	height := float32(pnBandText)
	if charge != "" {
		height = 2*pnBandText + pnBandLead
	}
	ui.Row().Style(s.Width(s.Fill), s.MaxHeight(height), s.Padding(0, pnBandApart, 0, 0), s.GapX(8), s.GapY(pnBandLead), s.Wrap(true), s.Overflow(s.ClipY)).Children(func() {
		pnBandLeadItem(pnAccountTitle(a, v.Aliases), a, now)
		pnBandChargeItem(charge)
		pnBandWeekItem(pnAccountWeek(v.Expected, a.id))
	})
}

func pnBandPart(body func()) {
	ui.Row().Style(s.Height(pnBandText), s.MinWidth(0), s.Gap(8), s.Align(s.Center)).Children(body)
}

func pnBandLeadItem(title string, a pnAccount, now time.Time) {
	showAge := a.ageByName()
	if title == "" && !showAge {
		return
	}
	pnBandPart(func() {
		if title != "" {
			pnText(title, 13, pnSub).Style(pnFit)
		}
		if showAge {
			pnText(pnAgo(a.newest(), now), 12, pnOld).Style(s.NoWrap(true), s.Shrink(0))
		}
	})
}

func pnBandChargeItem(charge string) {
	if charge == "" {
		return
	}
	pnBandPart(func() { pnText(charge, 12, pnMute).Style(s.NoWrap(true), s.FontFeatures(pnDigits)) })
}

func pnBandWeekItem(week float64) {
	if week <= 0 {
		return
	}
	pnBandPart(func() {
		pnText(fmt.Sprintf(Say("每周 %s", "%s a week"), pnTens(week)), 12, pnMute).Style(s.NoWrap(true))
	})
}

// pnAccountTitle names an account on its own, without the subscription.
func pnAccountTitle(a pnAccount, aliases map[string]string) string {
	if a.name == "" || aliases[a.id] != "" {
		return a.name
	}
	return Say("账号 ", "Account ") + a.name
}

func pnAccountWeek(e *index.ExpectedValue, account string) float64 {
	var week float64
	if e == nil {
		return 0
	}
	for _, a := range e.Accounts {
		if a.Account == account {
			week += a.WeekUSD
		}
	}
	return week
}

func pnBandWindows(a pnAccount, now time.Time, mute func(string), at Arrival) {
	account := ui.Column().Style(s.Width(s.Fill), s.Gap(pnQuotaLineGap))
	reset := a.allReset()
	if at.HasAccount(a.sub, a.id) && (reset || !slices.ContainsFunc(a.windows, at.HasWindow)) {
		at.mark(account)
	}
	account.Children(func() {
		if reset {
			pnResetSummary(a, now)
			return
		}
		columns := slices.Repeat([]float32{1}, a.columns())
		for _, line := range a.cellLines() {
			pnCellLine(line, columns, func(c quotaCell) {
				if !at.HasWindow(c.window) {
					pnBandCell(c, now, mute)
					return
				}
				target := ui.Column().Style(s.Width(s.Fill))
				at.mark(target)
				target.Children(func() { pnBandCell(c, now, mute) })
			})
		}
	})
}

// pnBandCell says of itself what it holds, a window or another reading.
func pnBandCell(c quotaCell, now time.Time, mute func(string)) {
	if c.reading == nil {
		pnWindow(c.window, now, pnLargeWindow, mute, nil)
		return
	}
	cell := ui.Row().Style(s.Width(s.Fill), s.Gap(pnMarkGap), s.Align(s.Start)).Label(c.reading.about(now))
	c.reading.card(now).over(cell, pnTipAbove).Children(func() { pnBandReading(*c.reading, now) })
}

// ---- the models that used it ----

// pnModels lists the largest models. The rest is one row that leads to all of
// them.
func pnModels(v *Screen, nav func(Selection)) {
	table := usageTable(v)
	table.height, table.shown = pnModelRow, pnModelRows-1
	table.more = func() {
		sel := v.at()
		nav(Selection{Page: "models", Subscription: sel.Subscription, timeRange: sel.timeRange})
	}
	table.draw()
}
