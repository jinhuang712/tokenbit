package pages

import (
	"fmt"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/tokenbit/src/index"
)

// The cards of what a subscription is worth: by the figures of its own page, and
// by its row in the ledger. Each shows what the text for a reader says, the
// figures in line and the rest in words.

const (
	worthCardWide = 312
	tipAccounts   = 6  // accounts that a card names
	tipNameFits   = 10 // letters of an account beside a figure
)

// pnTipFigure is below a figure, in line with where it begins.
var pnTipFigure = ui.Placement{Side: ui.SideBottom, Align: s.Start, Offset: tipAway}

// tipFacts are lines with a figure each, and what is to say in words.
type tipFacts struct{ lines, notes []tipLine }

func (f *tipFacts) add(more tipFacts) {
	f.lines, f.notes = append(f.lines, more.lines...), append(f.notes, more.notes...)
}

func (f *tipFacts) line(l tipLine) { f.lines = append(f.lines, l) }

func (f *tipFacts) note(text string) { f.notes = append(f.notes, tipNote(text)) }

func (f tipFacts) card(about string) tipCard {
	c := tipCard{about: about, width: worthCardWide}
	c.add(f.lines...)
	c.add(f.notes...)
	return c
}

func pnWorthCard(v *Screen) tipCard {
	return worthFacts(v.Expected, pnNow(v), v.accountNames(v.Select.Subscription.One()).apart).card(pnWorthTip(v))
}

func pnUsedCard(e *index.ExpectedValue, about string) tipCard { return usedFacts(e).card(about) }

func pnBillCard(b billing, name func(account string) string) tipCard {
	return b.facts(name).card(b.tip(name))
}

func pnElapsedCard(e *index.ExpectedValue, now time.Time) tipCard {
	gone := tipLine{icon: "latest", name: Say("时间已过", "Time gone"), value: fmt.Sprintf("%.0f%%", timeGone(e, now))}
	return tipFacts{lines: []tipLine{periodLine(e), gone}}.card(pnElapsed(e, now))
}

// periodLine is periodText for a card.
func periodLine(e *index.ExpectedValue) tipLine {
	line := tipLine{icon: "calendar", name: Say("账期", "Billing cycle"), value: tipDate(e.From) + " – " + tipDate(e.End.Add(-time.Second))}
	if e.QuotaMonth {
		line.name = Say("额度月", "Quota month")
	}
	return line
}

// ---- the estimate ----

// worthFacts are what worthTip says: the figure of a week, what it rests on, and
// in words where it is wrong.
func worthFacts(e *index.ExpectedValue, now time.Time, name func(account string) string) (f tipFacts) {
	basis := tipLine{icon: "bars", name: Say("估算依据", "Basis")}
	switch {
	case e.PeriodUSD == nil:
		f.note(Say("需要同一时段的额度数据和本机用量，才能估算", "The estimate needs quota readings and local usage of the same time"))
		return f
	case e.ByLimits():
		basis.value = Say("官方公布的上限", "Published limits")
		f.lines = []tipLine{worthWeek(pnTens(*e.WeekUSD)), basis}
		f.note(fmt.Sprintf(Say("按本机使用过的 %s 计算，其他模型的上限不同", "Worked out for %s, as used here; other models have other limits"), someOf(e.Models)))
		return f
	}
	basis.value = worthBasis(e, now)
	f.lines = append(worthWeeks(e, name), basis)
	switch {
	case e.Exceeded():
		f.note(Say("已用超过此估值，额度可能主要用于其他电脑", "More was used than this estimate, so most of the quota probably went to other computers"))
		return f
	case e.LowerBound:
		f.note(lowerReason(e))
	}
	f.notes = append(f.notes, tipLine{icon: "local", text: Say("仅计本机，跨设备使用时估值可能偏低", "Excludes usage on other devices"), rank: tipKept})
	return f
}

func lowerReason(e *index.ExpectedValue) string {
	if e.AccountOver {
		return Say("有账号的已用超过其预估，实际值更高", "An account used more than its estimate, so the real figure is higher")
	}
	return Say("部分额度或用量缺少价格信息，实际值更高", "Some quota or usage has no price, so the real figure is higher")
}

func worthWeek(value string) tipLine {
	return tipLine{icon: "estimate", name: Say("每周预估", "Est. per week"), value: value, rank: tipKept}
}

// worthWeeks is the figure of a week, and under it the first accounts where there
// are several: the page has all of them.
func worthWeeks(e *index.ExpectedValue, name func(account string) string) []tipLine {
	switch len(e.Accounts) {
	case 0:
		return nil
	case 1:
		return worthAccount(e.Accounts[0], name)
	}
	lines := []tipLine{worthWeek(pnTens(pnWeek(e)) + " · " + Amount(int64(len(e.Accounts)), "个账号", "account"))}
	for _, a := range e.Accounts[:min(tipAccounts, len(e.Accounts))] {
		line := tipLine{name: name(a.Account), value: pnTens(a.WeekUSD), inset: true, rank: tipSpare}
		if apart := worthSpan(a); apart != "" {
			line.value = Say(line.value+"（"+apart+"）", line.value+" ("+apart+")")
		}
		lines = append(lines, line)
	}
	return lines
}

// worthAccount is the figure of the only account.
func worthAccount(a index.AccountValue, name func(account string) string) []tipLine {
	week := worthWeek(pnTens(a.WeekUSD))
	if who := pnCut(name(a.Account), tipNameFits); who != "" {
		week.value = Say(who+" · "+week.value, week.value+" · "+who)
	}
	lines := []tipLine{week}
	if apart := worthSpan(a); apart != "" {
		lines = append(lines, tipLine{name: Say("各时段", "Range"), value: apart, inset: true})
	}
	return lines
}

// worthSpan is how far the figures of an account lie apart, where they do.
func worthSpan(a index.AccountValue) string {
	low, high := pnTens(a.LowUSD), pnTens(a.HighUSD)
	if a.Windows < 2 || low == high {
		return ""
	}
	return low + " – " + high
}

// worthBasis counts the periods of time that an estimate goes by.
func worthBasis(e *index.ExpectedValue, now time.Time) string {
	var periods int64
	for _, a := range e.Accounts {
		periods += int64(a.Windows)
	}
	over := !e.End.After(now)
	switch {
	case periods == 0 && over:
		return Say("该期的数据", "Data of that cycle")
	case periods == 0:
		return Say("近 30 天的数据", "Data of 30 days")
	case over:
		return fmt.Sprintf(Say("该期的 %s", "%s in that cycle"), Amount(periods, "个时段", "period"))
	}
	return fmt.Sprintf(Say("近 30 天的 %s", "%s in 30 days"), Amount(periods, "个时段", "period"))
}

// someOf names the first of the models, and counts them all where there are more.
func someOf(models []string) string {
	const most, fits = 2, 40
	var names []string
	for _, model := range models[:min(most, len(models))] {
		names = append(names, pnCut(model, fits))
	}
	said := strings.Join(names, Say("、", ", "))
	if len(models) > most {
		said = fmt.Sprintf(Say("%s 等 %d 个模型", "%s and others (%d models)"), said, len(models))
	}
	return said
}

// ---- what is used and paid ----

// usedFacts are what the tip of pnWorthUsed says.
func usedFacts(e *index.ExpectedValue) (f tipFacts) {
	if e.QuotaMonth && e.UsedShare != nil {
		f.line(tipLine{icon: "local", name: Say("本机用量", "On this computer"), value: pnMoney(e.Used.Estimate)})
		f.note(Say("已用根据官方的每月用量折算，包括其他设备", "What is used comes from the official monthly reading, with other devices"))
	} else if _, why := pnUnpriced(asStats(e.Used)); why != "" {
		f.note(why)
	}
	return f
}

// facts are what tip says: what the next charge or the period that is over goes
// by, the accounts that are charged on another day, and the rest in words.
func (b billing) facts(name func(account string) string) (f tipFacts) {
	basis, day, said := b.basis, b.day, b.otherCycle
	if b.over {
		basis, day, said = b.cycle, b.cycleDay, func() []string { return nil }
	}
	how := Say("默认扣费日", "default day")
	if basis == byRecord {
		how = Say("已登记", "recorded")
	}
	next := tipLine{icon: "card", name: Say("下次扣费", "Next bill")}
	switch {
	case basis == byCalendar || b.over && basis == byOfficial:
		said = b.calendarLines
	case b.over:
		f.line(tipLine{icon: "card", name: Say("扣费日", "Billing day"), value: fmt.Sprintf(Say("每月 %d 日 · %s", "Day %d · %s"), day, how)})
	case basis == byOfficial:
		next.value = tipDate(b.month) + " " + tipClock(b.month)
		f.line(next)
		f.note(Say("依据 OpenCode Go 官方的每月额度重置时间", "By the official monthly quota of OpenCode Go"))
	default:
		next.value = tipDate(b.next) + " · " + how
		f.line(next)
	}
	if len(b.own) > 0 {
		f.line(b.apart(name))
	}
	for _, text := range said() {
		f.note(text)
	}
	return f
}

// apart is the account that is charged on another day, or how many they are:
// their rows on the page have the days.
func (b billing) apart(name func(account string) string) tipLine {
	line := tipLine{icon: "card", name: Say("单独扣费", "Billed apart"), value: Amount(int64(len(b.own)), "个账号", "account")}
	if len(b.own) == 1 {
		line.value = fmt.Sprintf(Say("%s · 每月 %d 日", "%s · day %d"), pnCut(name(b.own[0].account), tipNameFits), b.own[0].day)
	}
	return line
}

// ---- the ledger ----

// ledgerCard shows what ledgerTip says. The recorded day of the next charge is
// left out, which the row has already.
func ledgerCard(e index.LedgerEntry, bill billing, now time.Time, name func(account string) string) tipCard {
	c := tipCard{about: ledgerTip(e, bill, now, name), width: worthCardWide}
	f := ledgerFacts(e, bill, now, name)
	c.add(periodLine(e.Value))
	c.add(f.lines...)
	c.add(f.notes...)
	return c
}

func ledgerFacts(e index.LedgerEntry, bill billing, now time.Time, name func(account string) string) (f tipFacts) {
	v := e.Value
	if bill.over || bill.basis != byRecord || bill.cycle != byRecord || len(bill.own) > 0 {
		f.add(bill.facts(name))
	}
	f.add(worthFacts(v, now, name))
	f.add(usedFacts(v))
	if v.Used.Unassigned > 0 {
		f.line(tipLine{icon: "split", name: Say("请求归属", "Attribution"), value: inferredText(asStats(v.Used))})
	}
	if e.ByReadings && len(ledgerAccounts(e)) > 0 {
		f.line(tipLine{icon: "database", name: Say("账号归属", "Accounts"), value: Say("按当时的额度数据", "By quota readings")})
	}
	return f
}

// inferredText is how much of the requests has no confirmed plan, only a tool.
func inferredText(t stats) string {
	if t.Unbound >= t.Requests {
		return Say("按工具推断", "Inferred from tool")
	}
	return pnInferredShare(t) + Say("按工具推断", " inferred from tool")
}
