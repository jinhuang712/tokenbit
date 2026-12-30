package pages

import (
	"cmp"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/tokenbit/src/index"
	"github.com/jinhuang712/tokenbit/src/meter"
)

const (
	pnReportHead   = 32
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
	moreBefore, more       string // after the figures, where they leave something out
	tip                    string
	parts                  []reportRow
}

func pnReportTable(v *Screen) {
	ui.Column().Style(s.Width(s.Fill), s.Shrink(0)).Children(func() {
		before, now := v.weekNames()
		pnModelLine(pnReportHead, reportColumn(Say("关键指标", "Key figures"), "", s.Start),
			reportColumn(before, weekSpan(v.From.AddDate(0, 0, -pnDaysInWeek), v.Until.AddDate(0, 0, -pnDaysInWeek)), s.End),
			reportColumn(now, weekSpan(v.From, v.Until), s.End), reportColumn(Say("变化", "Change"), "", s.End))
		for i, row := range reportRows(v) {
			if i > 0 {
				pnSpace(pnReportGap)
			}
			pnMoves.line("report "+row.name, row.draw)
		}
	})
}

// weekNames are the names of the two spans that the table compares. A week that
// still runs is set beside the same part of the last one.
func (v *Screen) weekNames() (before, now string) {
	if v.Select.Week == 0 {
		return Say("上周同期", "Last week by now"), Say("本周", "This week")
	}
	return v.weekBefore(), Say("上周", "Last week")
}

// weekSpan names the first day of a span and its end: the minute, or the last
// day where that is whole.
func weekSpan(from, until time.Time) string {
	if from.IsZero() || until.IsZero() {
		return ""
	}
	from, until = from.Local(), until.Local()
	end := until.Format(minuteLayout())
	if until.Equal(index.Midnight(until)) {
		end = until.Add(-time.Second).Format(dayLayout())
	}
	return from.Format(dayLayout()) + " – " + end
}

// reportColumn is the name of a column over the days that it is of.
func reportColumn(name, span string, side s.Alignment) func() {
	return func() {
		ui.Column().Style(s.Height(pnReportHead), s.Align(side)).Children(func() {
			pnText(name, 12, pnMute).Style(s.NoWrap(true))
			if span != "" {
				pnText(span, 11, pnMute).Style(s.NoWrap(true), s.FontFeatures(pnDigits))
			}
		})
	}
}

func (r reportRow) draw() {
	ui.Column().Style(s.Width(s.Fill)).Children(func() {
		pnModelLine(pnReportRow, func() {
			glyph(r.icon, 17, pnIconLit)
			pnSpaceAside(pnModelIndent - 17)
			pnBold(r.name, 14, pnInk, false)
			pnSpaceAside(9)
			pnText(r.unit, 12, pnMute)
		}, ledgerFigure(r.before, r.moreBefore, pnSub), ledgerFigure(r.now, r.more, pnInk), ledgerFigure(r.change, "", pnSub))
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
			pnSpaceAside(14)
		} else {
			brandTint(r.logo, 14, pnMute)
		}
		pnSpaceAside(9)
		pnText(r.name, 13, pnMute).Style(s.MaxLines(1))
	}, ledgerFigure(r.before, r.moreBefore, pnMute), ledgerFigure(r.now, r.more, pnMute), ledgerFigure(r.change, "", pnMute))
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
		rows = append(rows, refusalRow(w))
	}
	return rows
}

// refusalRow names the subscriptions that refused, and whose logs tell of it.
func refusalRow(w *index.Weekly) reportRow {
	var subs, logs []string
	for _, client := range w.RefusedBy {
		sub := pnClientName(client)
		if id := pnCatalog().Candidate(client, meter.DefaultConnection); id != "" {
			sub = SubscriptionName(id)
		}
		if !slices.Contains(subs, sub) {
			subs = append(subs, sub)
		}
		if client == "claude" {
			logs = append(logs, "Claude Code") // the client is called Claude everywhere else
		} else {
			logs = append(logs, pnClientName(client))
		}
	}
	and := Say("、", ", ")
	row := newReportRow(w.Refusals, func(n float64) string { return fmt.Sprintf(Say("%.0f 次", "%.0f"), n) }, timesText)
	row.icon, row.name, row.unit = "stop", Say("触发限额", "Stopped by a limit"), strings.Join(subs, and)
	row.tip = Say("同一额度窗口内只计一次", "Counted once per quota window")
	if len(logs) > 0 {
		row.tip += "\n" + fmt.Sprintf(Say("仅 %s 的日志包含此项记录", "Only the logs of %s record it"), strings.Join(logs, and))
	}
	return row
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
		part.logo, part.name = modelLogo(m.Model, v.Select.Subscription.One()), m.Model
		row.parts = append(row.parts, part)
	}
	return row
}

func sortByNow(models []index.WeekModel) {
	slices.SortStableFunc(models, func(a, b index.WeekModel) int { return cmp.Compare(*b.Tokens.Now, *a.Tokens.Now) })
}

func moneyRow(v *Screen) reportRow {
	row := newReportRow(index.Change{Before: spent(v.Previous), Now: spent(v.Total)}, moneyFigure, moneyChange)
	row.icon, row.name = "price", Say("等价估值", "API value")
	var before, now string
	row.moreBefore, before = pnUnpriced(v.Previous)
	row.more, now = pnUnpriced(v.Total)
	row.tip = v.unpricedWeeks(before, now)
	if row.moreBefore+row.more != "" {
		row.change = "—"
	}
	for _, sub := range v.Weekly.Subscriptions {
		if max(orZero(sub.USD.Before), orZero(sub.USD.Now)) < 1 {
			continue
		}
		row.parts = append(row.parts, planMoneyRow(sub))
	}
	if len(row.parts) == 1 {
		row.parts = nil // it would only repeat the sum
	}
	return row
}

func planMoneyRow(sub index.WeekSubscription) reportRow {
	part := newReportRow(sub.USD, moneyFigure, moneyChange)
	part.name = SubscriptionName(sub.Subscription)
	if sub.Subscription != "unknown" {
		part.logo = sub.Subscription
	}
	if sub.PartialBefore && sub.USD.Before != nil {
		part.moreBefore = "+"
	}
	if sub.PartialNow && sub.USD.Now != nil {
		part.more = "+"
	}
	if sub.Partial {
		part.change = "—"
	}
	return part
}

// A sub-cent amount cannot be reconstructed from its display. Do not
// present a multiplier with an invisible denominator.
func moneyChange(before, now float64) string {
	if before > 0 && before < .01 {
		return "—"
	}
	return percentText(before, now)
}

// unpricedWeeks says for each of the two weeks what its value leaves out.
func (v *Screen) unpricedWeeks(before, now string) string {
	nameBefore, nameNow := v.weekNames()
	var lines []string
	for _, week := range [][2]string{{nameBefore, before}, {nameNow, now}} {
		if week[1] != "" {
			lines = append(lines, week[0]+Say("：", ": ")+week[1])
		}
	}
	if len(lines) > 0 {
		lines = append(lines, Say("缺价时不计算变化", "Missing prices prevent comparison"))
	}
	return strings.Join(lines, "\n")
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

// usedModels are the models of this week, the most used first.
func usedModels(w *index.Weekly) []index.WeekModel {
	used := slices.DeleteFunc(slices.Clone(w.Models), func(m index.WeekModel) bool { return *m.Tokens.Now == 0 })
	sortByNow(used)
	return used
}

func speedRow(v *Screen) reportRow {
	row := newReportRow(v.Weekly.Speed, pnSpeed, percentText)
	row.icon, row.name, row.unit, row.tip = "gauge", Say("平均速度", "Average speed"), Say("每秒 Token · 全部模型", "tokens/s · all models"), pnSpeedMeaning.String()
	most := usedModels(v.Weekly)
	for _, m := range most[:min(pnReportSpeeds, len(most))] {
		part := newReportRow(m.Speed, pnSpeed, percentText)
		part.logo, part.name = modelLogo(m.Model, v.Select.Subscription.One()), m.Model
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
	if usd < 1 {
		return pnUSD(&usd)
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

func shareFigure(percent float64) string { return fmt.Sprintf("%.0f%%", math.Round(percent)) }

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

// pointsText is a change of a share, in points and not in percent of it.
func pointsText(before, now float64) string {
	return signed(math.Round(now)-math.Round(before)) + Say(" 个百分点", " pp")
}

// timesText is a change of a count.
func timesText(before, now float64) string { return signed(math.Round(now) - math.Round(before)) }

func signed(n float64) string {
	switch n = math.Round(n); {
	case n > 0:
		return fmt.Sprintf("+%.0f", n)
	case n < 0:
		return fmt.Sprintf("−%.0f", -n)
	}
	return "0"
}
