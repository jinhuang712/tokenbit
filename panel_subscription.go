package main

import (
	"fmt"
	"math"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/tokenbit/internal/index"
)

// The view of one subscription. It leads with what the quota of the period is
// worth, since only here can that be asked, and goes on with what is left,
// the days, and the models that used it.

const (
	pnModelRows = 5 // more models than this share the last row
	pnModelRow  = 30
)

func pnSubscription(v *screen, nav func(selection), mute func(string)) {
	if v.Expected != nil {
		pnWorth(v)
		pnSpace(26)
	}
	pnQuotaBand(v, nav, mute)
	pnSpace(26)
	ui.Row().Style(s.Width(s.Fill), s.Shrink(0)).Children(func() { pnDaily(v, nav) })
	pnSpace(18)
	pnModels(v, nav)
}

// ---- what the period is worth ----

// pnWorth is the estimate for the whole period and the part of it that is
// used, as figures and as one line of blocks. It always speaks of the
// billing period, whatever range the rest of the page shows.
func pnWorth(v *screen) {
	e := v.Expected
	whole, week, part, more := "—", "—", "—", ""
	if e.PeriodUSD != nil {
		whole, week = pnTens(*e.PeriodUSD), pnTens(pnWeek(e))
		if e.LowerBound {
			more = "+"
		}
	}
	if e.UsedShare != nil {
		part = fmt.Sprintf("%.0f%%", *e.UsedShare*100)
	}
	used, usedMore, usedTip := pnWorthUsed(e)
	ui.Column().Style(s.Width(s.Fill), s.Shrink(0), s.Gap(14)).Children(func() {
		ui.Row().Style(s.Width(s.Fill)).Children(func() {
			pnWorthFigure("cycle", say("本期预期总值", "Expected this cycle"), whole, more).Tooltip(pnWorthTip(v))
			pnWorthFigure("price", say("本期已用", "Used this cycle"), used, usedMore).Tooltip(usedTip)
			pnWorthFigure("pie", say("用掉", "Share used"), part, "").Tooltip(pnElapsed(e, pnNow(v)))
			pnWorthFigure("calendar", say("每周预期", "Expected per week"), week, more).Tooltip(pnWorthTip(v))
		})
		if e.UsedShare != nil {
			pnShareLine(*e.UsedShare, pnTools[toolKind(v.Select.Subscription)]).Label(say("本期额度用掉 ", "Quota used this cycle: ") + part)
		}
	})
}

func pnWorthFigure(icon, label, value, more string) ui.Element {
	return pnFigureAt(22, s.Of(s.Grow(1), s.Basis(0), s.MinWidth(0)), pnFigureName{icon, label}, value, more)
}

// pnWorthUsed is what the period has used so far. The official reading of a
// plan with published limits counts every machine, so it goes first.
func pnWorthUsed(e *index.ExpectedValue) (text, more, tip string) {
	if e.ByLimits() && e.UsedShare != nil {
		used := *e.UsedShare * *e.PeriodUSD
		return pnTens(used), "", say("由官方的每月读数折算，包含其他设备\n这台电脑上记录到 ", "From the official monthly reading, with other devices\nOn record on this computer: ") + pnMoney(e.Used.Estimate)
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
func pnWorthTip(v *screen) string {
	names := map[string]string{}
	for _, a := range pnAccounts(v) {
		names[a.id] = pnAccountTitle(a, v.Aliases)
	}
	return worthTip(v.Expected, pnNow(v), func(account string) string { return names[account] })
}

func worthTip(e *index.ExpectedValue, now time.Time, name func(account string) string) string {
	if e.PeriodUSD == nil {
		return say("需要同一段时间的额度读数和本机用量才能推算", "The estimate needs quota readings and local usage of the same time")
	}
	if e.ByLimits() {
		return fmt.Sprintf(say("官方公布的每月和每周上限\n按这台电脑用过的 %s 计算，换模型后上限不同", "The published limits of a month and a week\nWorked out for %s, as used on this computer; other models have other limits"), strings.Join(e.Models, say("、", ", ")))
	}
	lines := []string{say("由近 30 天的用量和额度读数推算", "Estimated from the usage and quota readings of the last 30 days")}
	if !e.End.After(now) {
		lines[0] = say("由这一期的用量和额度读数推算", "Estimated from the usage and quota readings of this cycle")
	}
	for _, a := range e.Accounts {
		line := strings.TrimSpace(fmt.Sprintf(say("%s 每周 %s", "%s %s a week"), name(a.Account), pnTens(a.WeekUSD)))
		if a.Windows > 1 {
			line += fmt.Sprintf(say("（%d 段：%s 到 %s）", " (%d stretches: %s to %s)"), a.Windows, pnTens(a.LowUSD), pnTens(a.HighUSD))
		}
		lines = append(lines, line)
	}
	switch {
	case e.Exceeded():
		return strings.Join(append(lines, say("已用超过这个估值，额度多半用在别的电脑上", "More was used than this estimate, so most of the quota probably went to other computers")), "\n")
	case e.LowerBound:
		lines = append(lines, say("有额度或用量算不出价格，实际更高", "Some quota or usage has no price, so the real figure is higher"))
	}
	return strings.Join(append(lines, say("其他电脑上的用量不在内，会使结果偏低", "Usage on other computers is not in it, which makes the result too low")), "\n")
}

// pnElapsed sets the used share against the time that has passed.
func pnElapsed(e *index.ExpectedValue, now time.Time) string {
	passed := float64(now.Sub(e.From)) / float64(e.End.Sub(e.From))
	return fmt.Sprintf(say("本期 %s 到 %s，时间过了 %.0f%%", "%s to %s, with %.0f%% of the time gone"), e.From.Local().Format(dayLayout()), e.End.Add(-time.Second).Local().Format(dayLayout()), min(max(passed, 0), 1)*100)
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
func pnQuotaBand(v *screen, nav func(selection), mute func(string)) {
	accounts := pnAccounts(v)
	ui.Column().Style(s.Width(s.Fill), s.Shrink(0), s.Gap(14)).Children(func() {
		pnPlotTitle(say("订阅额度", "Quotas"), nil)
		if len(accounts) == 0 {
			pnNoQuota(nav)
			return
		}
		for _, line := range pnQuotaLines(accounts) {
			pnBandLine(v, line, mute)
		}
	})
}

// pnBandLine draws the accounts of one line. An account that is alone has no
// name to show, but an old reading always tells its age.
func pnBandLine(v *screen, line []pnAccount, mute func(string)) {
	now, free := pnNow(v), pnQuotaCells
	ui.Row().Style(s.Width(s.Fill), s.Align(s.Start)).Children(func() {
		for _, a := range line {
			free -= len(a.windows)
			ui.Column().Style(s.Grow(float32(len(a.windows))), s.Basis(0), s.MinWidth(0), s.Gap(10)).Children(func() {
				if a.name != "" || a.old() {
					pnBandName(v, a, now)
				}
				pnBandWindows(a, now, mute)
			})
		}
		if free > 0 {
			ui.Box().Style(s.Grow(float32(free)), s.Basis(0))
		}
	})
}

// pnQuotaLines breaks the accounts into lines of at most four windows.
func pnQuotaLines(accounts []pnAccount) [][]pnAccount {
	var lines [][]pnAccount
	room := 0
	for _, a := range accounts {
		if len(a.windows) > room {
			lines = append(lines, nil)
			room = pnQuotaCells
		}
		lines[len(lines)-1] = append(lines[len(lines)-1], a)
		room -= len(a.windows)
	}
	return lines
}

func pnBandName(v *screen, a pnAccount, now time.Time) {
	ui.Row().Style(s.Height(16), s.Align(s.Center), s.Gap(8)).Children(func() {
		if title := pnAccountTitle(a, v.Aliases); title != "" {
			pnText(title, 13, pnSub).Style(s.NoWrap(true))
		}
		narrow := inEnglish.Load() && a.old() && len(a.windows) == 1 // the longer words leave no room
		if week := pnAccountWeek(v.Expected, a.id); week > 0 && !narrow {
			pnText(fmt.Sprintf(say("每周 %s", "%s a week"), pnTens(week)), 12, pnMute).Style(s.NoWrap(true))
		}
		if a.old() {
			pnText(pnAgo(a.newest(), now), 12, pnOld).Style(s.NoWrap(true))
		}
	})
}

// pnAccountTitle names an account on its own, without the subscription.
func pnAccountTitle(a pnAccount, aliases map[string]string) string {
	if a.name == "" || aliases[a.id] != "" {
		return a.name
	}
	return say("账号 ", "Account ") + a.name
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

func pnBandWindows(a pnAccount, now time.Time, mute func(string)) {
	ui.Row().Style(s.Width(s.Fill), s.Align(s.Start)).Children(func() {
		for _, w := range a.windows {
			ui.Row().Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Gap(11), s.Align(s.Start)).
				Label(pnWindowLabel(w, now)).Tooltip(pnWindowTip(w, now)).Children(func() {
				pnMoves.line(w.name(), func() { pnBandWindow(w, now, mute) })
			})
		}
	})
}

// pnBandWindow is a window with room for larger figures.
func pnBandWindow(w allowance, now time.Time, mute func(string)) {
	pnSquare(pnMoves, w, pnLargeSquare)
	ui.Column().Style(s.Gap(2)).Children(func() {
		ui.Row().Style(s.Gap(6), s.Align(s.Start)).Children(func() {
			pnWindowFigure(w, pnLargeFigure)
			pnMuteRisk(w, mute)
		})
		if !w.Stale {
			pnWindowWhen(w, now)
		}
	})
}

// ---- the models that used it ----

// pnModels lists the largest models. The rest is one row that leads to all of
// them.
func pnModels(v *screen, nav func(selection)) {
	table := usageTable(v)
	table.height, table.shown = pnModelRow, pnModelRows-1
	table.more = func() {
		nav(selection{Page: "models", Subscription: v.Select.Subscription, timeRange: v.Select.timeRange})
	}
	table.draw()
}
