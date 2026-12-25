package pages

import (
	"cmp"
	"fmt"
	"math"
	"slices"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/tokenbit/src/index"
)

const (
	pnReportRow    = 31
	pnReportSub    = 24
	pnReportGap    = 4
	pnReportModels = 3 // models that a change of tokens names
	pnReportSpeeds = 2 // models that the speed names
	pnManyTimes    = 4 // a change from here on reads better in times than in percent
)

// reportRow is a key figure of both weeks, and what it is made of.
type reportRow struct {
	icon, logo, name, unit string
	before, now, change    string
	more                   string // after the figure of the week
	tip                    string
	parts                  []reportRow
}

func pnReportTable(v *Screen) {
	ui.Column().Style(s.Width(s.Fill), s.Shrink(0)).Children(func() {
		before, now := v.weekBefore(), Say("上周", "Last week")
		if v.Select.Week == 0 {
			before, now = Say("上周同期", "Last week by now"), Say("本周", "This week")
		}
		pnModelLine(20, func() {
			glyph("report", 15, pnIcon)
			pnSpaceAside(7)
			pnText(Say("关键指标", "Key figures"), 12, pnMute)
		}, pnColumnName("history", before), pnColumnName("calendar", now), pnColumnName("change", Say("变化", "Change")))
		pnSpace(4)
		for i, row := range reportRows(v) {
			if i > 0 {
				pnSpace(pnReportGap)
			}
			pnMoves.line("report "+row.name, row.draw)
		}
	})
}

func (r reportRow) draw() {
	ui.Column().Style(s.Width(s.Fill)).Children(func() {
		pnModelLine(pnReportRow, func() {
			glyph(r.icon, 17, pnIconLit)
			pnSpaceAside(pnModelIndent - 17)
			pnBold(r.name, 14, pnInk, false)
			pnSpaceAside(9)
			pnText(r.unit, 12, pnMute)
		}, ledgerFigure(r.before, "", pnSub), ledgerFigure(r.now, r.more, pnInk), ledgerFigure(r.change, "", pnSub))
		for _, p := range r.parts {
			pnMoves.line("report "+r.name+p.name, p.drawPart)
		}
	}).Tooltip(r.tip)
}

// drawPart is a row that says what the one above it is made of.
func (r reportRow) drawPart() {
	pnModelLine(pnReportSub, func() {
		pnSpaceAside(pnModelIndent)
		if r.logo == "" {
			glyph("info", 14, pnIcon)
		} else {
			brandTint(r.logo, 14, pnMute)
		}
		pnSpaceAside(9)
		pnText(r.name, 13, pnMute).Style(s.MaxLines(1))
	}, ledgerFigure(r.before, "", pnMute), ledgerFigure(r.now, r.more, pnMute), ledgerFigure(r.change, "", pnMute))
}

// reportRows has a row for each page that has figures in either week.
func reportRows(v *Screen) []reportRow {
	w := v.Weekly
	if w == nil {
		return nil
	}
	rows := []reportRow{tokenRow(v), moneyRow(v), speedRow(v)}
	if w.Quota != (index.Change{}) {
		rows = append(rows, weekQuotaRow(w))
	}
	if w.Refusals != (index.Change{}) {
		row := newReportRow(w.Refusals, func(n float64) string { return fmt.Sprintf(Say("%.0f 次", "%.0f"), n) }, pointsText)
		row.icon, row.name, row.unit = "stop", Say("触发限额", "Stopped by a limit"), "Claude"
		row.tip = Say("同一额度窗口内只计一次\n仅 Claude Code 的日志包含此项记录", "Counted once per quota window\nOnly the logs of Claude Code record it")
		rows = append(rows, row)
	}
	return rows
}

func newReportRow(c index.Change, figure func(float64) string, change func(before, now float64) string) reportRow {
	row := reportRow{before: "—", now: "—", change: "—"}
	if c.Before != nil {
		row.before = figure(*c.Before)
	}
	if c.Now != nil {
		row.now = figure(*c.Now)
	}
	if c.Before != nil && c.Now != nil {
		row.change = change(*c.Before, *c.Now)
	}
	return row
}

func tokenRow(v *Screen) reportRow {
	before, now := float64(v.Previous.Token), float64(v.Total.Token)
	row := newReportRow(index.Change{Before: &before, Now: &now}, tokenFigure, percentText)
	row.icon, row.name = "token", Say("用量", "Usage")
	row.tip = fmt.Sprintf(Say("列出用量变化最大的模型\n请求数由 %s 次变为 %s 次", "Lists the models that changed most\nFrom %s to %s requests"), pnComma(v.Previous.Requests), pnComma(v.Total.Requests))
	moved := slices.Clone(v.Weekly.Models[:min(pnReportModels, len(v.Weekly.Models))])
	sortByNow(moved)
	for _, m := range moved {
		part := newReportRow(m.Tokens, tokenFigure, percentText)
		part.logo, part.name = modelLogo(m.Model, v.Select.Subscription), m.Model
		row.parts = append(row.parts, part)
	}
	return row
}

func sortByNow(models []index.WeekModel) {
	slices.SortStableFunc(models, func(a, b index.WeekModel) int { return cmp.Compare(*b.Tokens.Now, *a.Tokens.Now) })
}

func moneyRow(v *Screen) reportRow {
	row := newReportRow(index.Change{Before: spent(v.Previous), Now: spent(v.Total)}, moneyFigure, percentText)
	row.icon, row.name = "price", Say("等价估值", "API value")
	row.more, row.tip = pnUnpriced(v.Total)
	for _, sub := range v.Weekly.Subscriptions {
		if max(orZero(sub.USD.Before), orZero(sub.USD.Now)) < 1 {
			continue
		}
		part := newReportRow(sub.USD, moneyFigure, percentText)
		part.name = SubscriptionName(sub.Subscription)
		if sub.Subscription != "unknown" {
			part.logo = sub.Subscription
		}
		if sub.Partial {
			part.more = "+"
		}
		row.parts = append(row.parts, part)
	}
	if len(row.parts) == 1 {
		row.parts = nil // it would only repeat the sum
	}
	return row
}

// spent is unknown only when something was used and nothing of it has a price.
func spent(t stats) *float64 {
	if t.Requests == 0 {
		return new(float64)
	}
	return t.USD
}

func orZero(p *float64) float64 {
	if p == nil {
		return 0
	}
	return *p
}

func speedRow(v *Screen) reportRow {
	row := newReportRow(v.Weekly.Speed, pnSpeed, percentText)
	row.icon, row.name, row.unit, row.tip = "gauge", Say("平均速度", "Average speed"), Say("每秒 Token", "tokens/s"), pnSpeedMeaning.String()
	most := slices.Clone(v.Weekly.Models)
	sortByNow(most)
	for _, m := range most[:min(pnReportSpeeds, len(most))] {
		if *m.Tokens.Now == 0 {
			break
		}
		part := newReportRow(m.Speed, pnSpeed, percentText)
		part.logo, part.name = modelLogo(m.Model, v.Select.Subscription), m.Model
		row.parts = append(row.parts, part)
	}
	return row
}

func weekQuotaRow(w *index.Weekly) reportRow {
	row := newReportRow(w.Quota, shareFigure, pointsText)
	row.icon, row.name, row.unit = "pie", Say("每周额度", "Weekly quota"), Say("最高使用比例", "highest use")
	row.tip = Say("该周读取到的最高值，两次读取之间的实际值可能更高", "The highest reading of the week, which may miss a higher one in between")
	subs := slices.DeleteFunc(slices.Clone(w.Subscriptions), func(s index.WeekSubscription) bool { return s.Quota == index.Change{} })
	slices.SortStableFunc(subs, func(a, b index.WeekSubscription) int { return cmp.Compare(orZero(b.Quota.Now), orZero(a.Quota.Now)) })
	if len(subs) < 2 {
		return row
	}
	for _, sub := range subs {
		part := newReportRow(sub.Quota, shareFigure, pointsText)
		part.logo, part.name = sub.Subscription, SubscriptionName(sub.Subscription)
		row.parts = append(row.parts, part)
	}
	return row
}

// ---- figures ----

func tokenFigure(n float64) string {
	if n == 0 {
		return "—"
	}
	return pnTotal(int64(n))
}

func moneyFigure(usd float64) string {
	if usd == 0 {
		return "—"
	}
	return pnDollars(usd)
}

// pnDollars leaves out the cents, which say nothing beside a change.
func pnDollars(usd float64) string {
	if usd < 1 {
		return "<$1"
	}
	return "$" + pnComma(int64(math.Round(usd)))
}

func shareFigure(percent float64) string { return fmt.Sprintf("%.0f%%", percent) }

// percentText is a change in percent, in times when it is large, and in words
// when there was nothing before.
func percentText(before, now float64) string {
	switch {
	case before == 0 && now == 0:
		return "—"
	case before == 0:
		return Say("新增", "new")
	case now/before >= pnManyTimes:
		return fmt.Sprintf(Say("%.0f 倍", "%.0f×"), now/before)
	}
	percent := (now/before - 1) * 100
	if now > 0 && percent < -99.5 {
		return fmt.Sprintf("−%.1f%%", math.Min(-percent, 99.9)) // something is left
	}
	return signed(percent) + "%"
}

// pointsText is a change of a share or a count.
func pointsText(before, now float64) string { return signed(math.Round(now) - math.Round(before)) }

func signed(n float64) string {
	switch n = math.Round(n); {
	case n > 0:
		return fmt.Sprintf("+%.0f", n)
	case n < 0:
		return fmt.Sprintf("−%.0f", -n)
	}
	return "0"
}
