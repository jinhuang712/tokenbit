package pages

import (
	"cmp"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/tokenbit/src/index"
	"github.com/jinhuang712/tokenbit/src/meter"
)

// What an account has left where no window of time counts it: money that was
// paid in, a budget, or things to use one by one. They stand beside the windows
// and look like them.

const (
	pnTight      = 10 // percent left, from which on it is short
	pnMoneyWide  = 2  // columns, for an amount and what it is of
	pnWholeMoney = 1e4
	pnShortMoney = 1e7
	pnWildMoney  = 1e15
	isoCurrency  = 3 // letters; a longer name is a unit of the service
	pnMarkGap    = 11
	pnCellGap    = 6 // above the line below a window
	pnTitleLine  = 14
)

var (
	pnExpires     = words{"到期", "expires"}
	currencySigns = map[string]string{"USD": "$", "CNY": "¥", "EUR": "€", "GBP": "£", "JPY": "JP¥", "HKD": "HK$"}
	readingKinds  = map[meter.ObservationKind]struct {
		name words
		icon string
	}{
		meter.ObservationBalance:   {words{"余额", "Balance"}, "card"},
		meter.ObservationBudget:    {words{"预算", "Budget"}, "pie"},
		meter.ObservationInventory: {words{"重置机会", "Resets"}, "cycle"},
	}
)

// quotaReading is such a reading, and what it has in common with a window.
type quotaReading struct {
	index.ObservationView
	limit Allowance
}

func newReading(o index.ObservationView, now time.Time) quotaReading {
	left, known := shareLeft(o)
	a := Allowance{
		Account: o.Account, Profile: o.Profile, Client: o.Client, Subscription: o.Subscription, Pool: o.Pool, Minutes: o.Minutes,
		Length:    strings.Join([]string{string(o.Kind), o.Currency, o.ResetType, strconv.FormatInt(o.Minutes, 10), o.Client, o.Profile}, " "),
		Remaining: &left, AsOf: o.AsOf, Stale: o.Stale, Risk: !o.Stale && known && left <= pnTight,
	}
	if o.Kind == meter.ObservationBudget {
		a.Reset = o.Reset
	}
	if !a.Reset.IsZero() && !a.Reset.After(now) {
		left, a.Ended, a.Stale, a.Risk = 0, true, true, false
	}
	return quotaReading{o, a}
}

// shareLeft is what is left in percent, or all of it where nothing says how much
// there was.
func shareLeft(o index.ObservationView) (left float64, known bool) {
	switch {
	case o.UsedPercent != nil:
		left = wholeShare - *o.UsedPercent
	case o.RemainingAmount != nil && *o.RemainingAmount <= 0:
		return 0, true
	case o.RemainingAmount != nil && o.TotalAmount != nil && *o.TotalAmount > 0:
		left = *o.RemainingAmount / *o.TotalAmount * wholeShare
	default:
		return wholeShare, false
	}
	return min(max(left, 0), wholeShare), true
}

const wholeShare = 100.

// title is what the service calls it, or else what it is.
func (r quotaReading) title() string {
	pool := r.Pool
	if pool == "main" || pool == "default" || pool == string(r.Kind) {
		pool = ""
	}
	return cmp.Or(r.Label, pool, readingKinds[r.Kind].name.String())
}

// figure is what is left or used, and what stands small behind it.
func (r quotaReading) figure() (figure, more string) {
	money := func(amount, of *float64) (string, string) {
		if amount == nil {
			return "—", ""
		}
		text, unit := moneyText(*amount, r.Currency)
		if of != nil {
			whole, _ := moneyText(*of, r.Currency)
			more = " / " + strings.TrimSuffix(whole, ".00")
		}
		if unit != "" {
			more += " " + unit
		}
		return text, more
	}
	switch {
	case r.Kind == meter.ObservationBalance:
		return money(r.RemainingAmount, r.TotalAmount)
	case r.Kind == meter.ObservationBudget:
		if figure, more = money(r.UsedAmount, r.LimitAmount); r.limit.Ended {
			figure = "—"
		}
		return figure, more
	case r.Available != nil:
		return pnComma(int64(*r.Available)), Say(" 次可用", " available")
	}
	return "—", ""
}

// moneyText writes an amount with the sign of its currency. One without a sign
// has its name behind it, as unit.
func moneyText(v float64, currency string) (text, unit string) {
	sign, known := currencySigns[currency]
	if !known {
		unit = currency
	}
	if v > 0 && v < .005 {
		return "<" + sign + "0.01", unit
	}
	text = moneyDigits(v)
	if len(currency) > isoCurrency && strings.Contains(text, ".") && v < pnWholeMoney {
		text = strings.TrimSuffix(strings.TrimRight(text, "0"), ".")
	}
	return sign + text, unit
}

// moneyDigits leaves the cents out where they tell nothing.
func moneyDigits(v float64) string {
	switch {
	case v >= pnWildMoney:
		return fmt.Sprintf("%.1e", v)
	case v >= pnShortMoney:
		return pnTotal(int64(v))
	case v >= pnWholeMoney:
		return pnComma(int64(math.Round(v)))
	}
	all := int64(math.Round(v * wholeShare))
	return pnComma(all/wholeShare) + fmt.Sprintf(".%02d", all%wholeShare)
}

// next is when a budget starts again, or when the first thing expires. A balance
// does neither.
func (r quotaReading) next(now time.Time) whenText {
	at := r.nextAt(now)
	switch {
	case at.IsZero():
		return whenText{}
	case r.Kind != meter.ObservationInventory:
		return pnResetText(at, now)
	}
	return pnUntil(at, now, pnExpires)
}

// nextAt is the time of what comes next, or zero.
func (r quotaReading) nextAt(now time.Time) time.Time {
	coming := slices.Clone(r.Expiries)
	if r.Kind != meter.ObservationInventory {
		coming = []time.Time{r.limit.Reset}
	}
	coming = slices.DeleteFunc(coming, func(at time.Time) bool { return !at.After(now) })
	if r.limit.Stale || len(coming) == 0 {
		return time.Time{}
	}
	return slices.MinFunc(coming, time.Time.Compare)
}

// about reads a reading out.
func (r quotaReading) about(now time.Time) string {
	figure, more := r.figure()
	parts := []string{r.title() + " " + figure + more, fmt.Sprintf(Say("%s读取", "read %s"), pnAgo(r.AsOf, now))}
	if when := r.next(now); when != (whenText{}) {
		parts = append(parts, when.String())
	}
	return strings.Join(parts, Say("，", ", "))
}

// tip says what the figure is and where it comes from, and the whole time of what
// the page says in short.
func (r quotaReading) tip(now time.Time) string {
	parts := []string{readingKinds[r.Kind].name.String()}
	if left, known := shareLeft(r.ObservationView); known && !r.limit.Ended {
		parts = append(parts, fmt.Sprintf(Say("剩余 %.0f%%", "%.0f%% left"), left))
	}
	parts = append(parts, adapterOrigin(r.Client, r.Subscription), fmt.Sprintf(Say("%s 读取", "read %s"), QuotaMoment(r.AsOf, now)))
	if when := r.next(now); when != when.short() {
		parts = append(parts, when.String())
	}
	if r.Reason != "" && r.Reason != "expired" {
		parts = append(parts, adapterMessage(r.Client, r.Reason))
	}
	return strings.Join(parts, " · ")
}

// card shows what tip says, with the whole time of what comes next.
func (r quotaReading) card(now time.Time) tipCard {
	c := tipCard{about: r.tip(now), width: windowCardWide}
	kind := readingKinds[r.Kind]
	what := tipLine{icon: kind.icon, name: kind.name.String()}
	if left, known := shareLeft(r.ObservationView); known && !r.limit.Ended {
		what.value = fmt.Sprintf(Say("剩余 %.0f%%", "%.0f%% left"), left)
	}
	lines := []tipLine{what}
	if at := r.nextAt(now); !at.IsZero() {
		next := tipLine{icon: "history", name: Say("重置", "Resets"), value: tipMoment(at, now), rank: tipKept}
		if r.Kind == meter.ObservationInventory {
			next.name = Say("最早到期", "Next expires")
		}
		lines = append(lines, next)
	} else if r.limit.Ended {
		lines = append(lines, tipLine{icon: "history", name: Say("重置", "Resets"), value: Say("已重置", "Has reset")})
	}
	if r.Reason != "" && r.Reason != "expired" {
		lines = append(lines, tipNote(adapterMessage(r.Client, r.Reason)))
	}
	c.add(lines...)
	c.add(tipSource("", adapterOrigin(r.Client, r.Subscription), tipRead(r.AsOf, now)))
	return c
}

// ---- how they are drawn ----

// quotaCell is one thing that an account has left, beside the others.
type quotaCell struct {
	window  Allowance
	reading *quotaReading // nil for a window
	wide    int           // how many columns it takes
}

func (c quotaCell) name() string {
	if c.reading != nil {
		return c.reading.limit.name()
	}
	return c.window.name()
}

// cellLines breaks what an account has left into lines of four columns. Windows
// alone always share one.
func (a pnAccount) cellLines() [][]quotaCell {
	line := make([]quotaCell, 0, len(a.windows)+len(a.readings))
	for _, w := range a.windows {
		line = append(line, quotaCell{window: w, wide: 1})
	}
	lines, free := [][]quotaCell{line}, pnQuotaCells-len(line)
	for i := range a.readings {
		c := quotaCell{reading: &a.readings[i], wide: pnMoneyWide}
		if c.reading.Kind == meter.ObservationInventory {
			c.wide = 1
		}
		if last := len(lines) - 1; c.wide <= free || len(lines[last]) == 0 {
			lines[last] = append(lines[last], c)
		} else {
			lines, free = append(lines, []quotaCell{c}), pnQuotaCells
		}
		free -= c.wide
	}
	return lines
}

// columns is how many columns the widest line of an account takes.
func (a pnAccount) columns() int {
	if a.allReset() {
		return 2 // one summary with room for the age, even after a single window
	}
	widest := 0
	for _, line := range a.cellLines() {
		wide := 0
		for _, c := range line {
			wide += c.wide
		}
		widest = max(widest, wide)
	}
	return widest
}

// pnCellLine sets a line of what an account has left into columns of these
// shares. A cell keeps the space to the next one within its column, whose width
// that space would change otherwise.
func pnCellLine(line []quotaCell, columns []float32, draw func(quotaCell)) {
	ui.Row().Style(s.Width(s.Fill), s.Align(s.Start)).Children(func() {
		free := columns
		for _, c := range line {
			share := float32(0)
			for _, one := range free[:c.wide] {
				share += one
			}
			free = free[c.wide:]
			ui.Column().Style(pnShare(share)).Children(func() {
				ui.Column().Style(s.Width(s.Fill), s.Gap(pnCellGap), s.Padding(0, pnQuotaApart, 0, 0)).Children(func() {
					pnMoves.line(c.name(), func() { draw(c) })
				})
			})
		}
		for _, share := range free {
			ui.Column().Style(pnShare(share))
		}
	})
}

// pnReading is a reading as a window is drawn: its mark, its name over its
// figure, and below them how old it is or what comes next.
func pnReading(r quotaReading, now time.Time) {
	r.card(now).over(ui.Row().Style(s.Width(s.Fill), s.Height(pnSmallSquare.width()), s.Gap(pnMarkGap)).Label(r.about(now)), pnTipAbove).Children(func() {
		pnReadingMark(pnMoves, r, pnSmallSquare)
		pnReadingFigure(r, pnSmallFigure).Style(s.Grow(1), s.Basis(0))
	})
	pnReadingWhen(r, now)
}

// pnBandReading is a reading with room for larger figures.
func pnBandReading(r quotaReading, now time.Time) {
	pnReadingMark(pnMoves, r, pnLargeSquare)
	ui.Column().Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Gap(2)).Children(func() {
		pnReadingFigure(r, pnLargeFigure).Style(s.Width(s.Fill))
		pnReadingWhen(r, now)
	})
}

// glanceReading is a reading in the panel, where it has a line of its own.
func glanceReading(r quotaReading, now time.Time) {
	r.card(now).overRow(ui.Row().Style(s.Width(s.Fill), s.Height(pnSmallSquare.width()), s.Gap(glanceMarkGap)).Label(r.about(now))).Children(func() {
		pnReadingMark(glanceMoves, r, pnSmallSquare)
		pnReadingFigure(r, pnSmallFigure).Style(s.Grow(1), s.Basis(0))
		ui.Column().Style(s.Shrink(0), s.AlignSelf(s.End)).Children(func() { pnReadingWhen(r, now) })
	})
}

// pnReadingMark is a square of what is left where that is known, and else the
// icon of its kind.
func pnReadingMark(m *moves, r quotaReading, size squareSize) {
	if _, known := shareLeft(r.ObservationView); known {
		pnSquare(m, r.limit, size)
		return
	}
	ink := pnIconLit
	if r.limit.Stale {
		ink = pnOld
	}
	ui.Row().Style(s.Width(size.width()), s.Height(size.width()), s.Shrink(0), s.Align(s.Center), s.Justify(s.Center), s.Radius(pnRadius), s.Background(pnCard)).
		Children(func() { glyph(readingKinds[r.Kind].icon, size.width()/2, ink) })
}

func pnReadingFigure(r quotaReading, size figureSize) ui.Element {
	ink, dim := pnInk, pnMute
	switch {
	case r.limit.Stale:
		ink, dim = pnSub, pnOld
	case r.limit.Risk:
		ink = pnWarn
	}
	figure, more := r.figure()
	return ui.Column().Style(s.MinWidth(0)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Height(pnTitleLine), s.Align(s.Center)).Children(func() { pnText(r.title(), size.length, dim).Style(pnFit) })
		ui.Row().Style(s.Width(s.Fill), s.Height(size.height), s.Align(s.Baseline)).Children(func() {
			pnFigureInk(pnWritten.figure(figure), size.share, ink).Style(s.Shrink(0))
			pnText(more, size.percent, dim).Style(pnFit, s.FontFeatures(pnDigits))
		})
	})
}

// pnReadingWhen says what comes next, or how old the reading is: money that was
// paid in does not come back by itself.
func pnReadingWhen(r quotaReading, now time.Time) {
	next := r.next(now).short()
	switch {
	case r.limit.Ended:
		pnText(pnHasReset(), pnWhenSize, pnOld).Style(s.NoWrap(true))
	case next != (whenText{}):
		windowMoment{when: next}.draw()
	case r.limit.Stale:
		pnReadAt(r.AsOf, now, pnOld)
	default:
		pnReadAt(r.AsOf, now, pnMute)
	}
}

func pnReadAt(at, now time.Time, ink s.Color) {
	ui.Row().Style(s.Height(pnWhenLine), s.Align(s.Center), s.Gap(pnWhenGap)).Children(func() {
		glyph("history", pnWhenIcon, ink)
		pnText(pnAgo(at, now), pnWhenSize, ink).Style(s.NoWrap(true), s.FontFeatures(pnDigits))
	})
}
