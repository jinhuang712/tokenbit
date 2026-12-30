package pages

import (
	"fmt"
	"slices"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/tokenbit/src/index"
)

// ledgerPaid is the money that a plan really cost in a period, as its owner
// recorded it. Every other amount of the ledger is what usage would be worth.
type ledgerPaid struct {
	total float64
	extra float64 // the part beside the plan itself: extra usage and bought resets
	times float64 // how many times as much was used, zero where that would mislead
	why   string  // it would
}

// paidRecords are the payments for one plan in one period.
type paidRecords struct {
	plan     float64  // for the plan itself
	accounts []string // that it was paid for
	noFee    bool     // a reset was bought, and nobody recorded for how much
}

func (v *Screen) ledgerPaid(e index.LedgerEntry) ledgerPaid {
	if e.Paid == nil || *e.Paid <= 0 {
		return ledgerPaid{}
	}
	records := v.paidRecords(e)
	p := ledgerPaid{total: *e.Paid, extra: max(*e.Paid-records.plan, 0), why: records.gap(e)}
	if p.why == "" {
		p.times = *e.Value.Used.Estimate / p.total
	}
	return p
}

func (v *Screen) paidRecords(e index.LedgerEntry) (r paidRecords) {
	until := e.Value.End
	if now := pnNow(v); now.Before(until) {
		until = now
	}
	in := func(sub string, at time.Time) bool {
		return sub == e.Subscription && !at.Before(e.Value.From) && at.Before(until)
	}
	for _, p := range v.Settings.Payments {
		if in(p.Subscription, p.At) && p.Kind == "subscription" {
			r.plan += float64(p.Cents) / centsPerUSD
			r.accounts = append(r.accounts, p.Account)
		}
	}
	for _, reset := range v.Settings.Resets {
		r.noFee = r.noFee || in(reset.Subscription, reset.At) && reset.Kind == "paid" && reset.Cents == 0
	}
	return r
}

// gap is why the usage cannot be set against the payments, empty when it can.
func (r paidRecords) gap(e index.LedgerEntry) string {
	switch used := e.Value.Used; {
	case e.Value.QuotaMonth && e.Value.UsedShare != nil:
		return Say("官方读数包括其他设备，不与实付相比", "The official reading has other devices in it, so it is not set against the payment")
	case used.Estimate == nil || *used.Estimate <= 0:
		return Say("没有可计价的用量，不计算倍数", "No usage has a price, so there is no multiple")
	case used.Priced < used.Count:
		return Say("部分请求缺少价格，不计算倍数", "Some requests have no price, so there is no multiple")
	case r.plan <= 0:
		return Say("未登记本期的订阅费，不计算倍数", "The fee of the plan is not on record, so there is no multiple")
	case r.noFee:
		return Say("有额外重置未登记费用，不计算倍数", "A bought reset has no fee on record, so there is no multiple")
	case e.Unnamed > 0:
		return Say("部分用量归属未知，不计算倍数", "Some usage has no known account. No multiple is shown.")
	case !r.cover(e.Accounts):
		return Say("部分账号未登记付款，不计算倍数", "Some accounts have no payment on record, so there is no multiple")
	}
	return ""
}

// cover reports a payment for each account that was used. One that names no
// account is only clear while there is a single one.
func (r paidRecords) cover(accounts []index.LedgerAccount) bool {
	used := slices.DeleteFunc(slices.Clone(accounts), func(a index.LedgerAccount) bool { return a.Count == 0 && a.USD == 0 })
	return !slices.ContainsFunc(used, func(a index.LedgerAccount) bool {
		return !slices.Contains(r.accounts, a.Account) && (len(used) > 1 || !slices.Contains(r.accounts, ""))
	})
}

const leastCent = .005

// words are the payment as the row says it, empty without one.
func (p ledgerPaid) words() string {
	if p.total <= 0 {
		return ""
	}
	text := Say("实付 ", "Paid ") + pnUSD(&p.total)
	if p.extra >= leastCent {
		text += fmt.Sprintf(Say("（含额外费用 %s）", " (incl. %s extra)"), pnUSD(&p.extra))
	}
	if p.times > 0 {
		text += fmt.Sprintf(Say(" · 已用估值为实付的 %.1f 倍", " · value used %.1f× that"), p.times)
	}
	return text
}

// explain puts the payment on the card of a row, apart from what usage is worth.
func (p ledgerPaid) explain(c *tipCard) {
	if p.total <= 0 {
		return
	}
	paid := tipLine{icon: "price", name: Say("实付", "Paid"), value: pnUSD(&p.total)}
	if p.times > 0 {
		paid.value += fmt.Sprintf(Say(" · 已用 %.1f 倍", " · used %.1f×"), p.times)
	}
	lines, said := []tipLine{paid}, []string{c.about, p.words()}
	if p.extra >= leastCent {
		lines = append(lines, tipLine{name: Say("其中额外费用", "Extra charges"), value: pnUSD(&p.extra), inset: true})
	}
	if p.why != "" {
		lines, said = append(lines, tipNote(p.why)), append(said, p.why)
	}
	c.parts, c.about = slices.Insert(c.parts, min(1, len(c.parts)), lines), strings.Join(said, "\n")
}

// say adds a line that is also heard.
func (c *tipCard) say(l tipLine) {
	c.add(l)
	c.about += "\n" + l.text
}

// ledgerEvidence is ledgerBasis, and how much of the usage has its plan from
// the tool alone.
func ledgerEvidence(e *index.ExpectedValue, now time.Time) string {
	basis := ledgerBasis(e, now)
	if e.Used.Unassigned > 0 {
		basis += " · " + pnInferredShare(asStats(e.Used)) + Say("按工具推断归属", " assigned by tool")
	}
	return basis
}

// ledgerBasis is what the estimate of a plan rests on, and where it falls
// short, in a few words.
func ledgerBasis(e *index.ExpectedValue, now time.Time) string {
	var facts []string
	switch {
	case e.PeriodUSD == nil:
		facts = append(facts, Say("缺少额度数据，无法预估", "No quota readings to estimate from"))
	case e.ByLimits():
		facts = append(facts, Say("按官方公布的上限预估", "By published limits"))
	default:
		facts = append(facts, Say("依据", "Basis: ")+worthBasis(e, now))
	}
	if e.QuotaMonth && e.UsedShare != nil {
		facts = append(facts, Say("已用为官方读数", "used is the official reading"))
	}
	switch {
	case e.Exceeded():
		facts = append(facts, Say("已用超过预估", "used more than estimated"))
	case e.LowerBound:
		facts = append(facts, Say("现有数据只能估算下限", "the estimate is a lower bound"))
	}
	return strings.Join(facts, " · ")
}

func pnLedgerEvidence(paid, evidence string) {
	ui.Row().Style(s.Width(s.Fill), s.Height(pnLedgerProof), s.Align(s.Center), s.Gap(4), s.Padding(0, 0, 0, pnModelIndent)).Children(func() {
		if paid != "" {
			pnText(paid, 12, pnSub).Style(s.NoWrap(true), s.Shrink(0), s.FontFeatures(pnDigits))
			evidence = "· " + evidence
		}
		pnText(evidence, 12, pnMute).Style(pnFit, s.FontFeatures(pnDigits))
	})
}
