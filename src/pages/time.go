package pages

import (
	"slices"
	"strconv"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// The time bar, and the panel of usual ranges that opens from it.

const (
	pnPanelPad    = 16
	pnQuickWide   = 304
	pnQuickWideEn = 344
	pnQuickRow    = 28
	pnUsedShown   = 3
	pnTimeQuick   = "quick"
	pnTimeFrom    = "from"
	pnTimeUntil   = "until"
	pnFieldTall   = 28
	pnFieldWide   = 44
	pnFieldTyped  = 4 // digits
	pnTurnPause   = 350 * time.Millisecond
)

var (
	pnPanel     = s.Hex("#283142") // what opens over the page
	pnPanelPick = s.Hex("#364359") // what is on in it
	pnPanelLit  = s.Hex("#2f3a4e") // what the pointer is on beside that
)

// timePicker is what the reader has open and typed, kept across refreshes.
type timePicker struct {
	kept   *keeper // explicit range and filters carried between pages
	shown  *ui.Signal[bool]
	part   *ui.Signal[string] // the panel that is open
	quick  countField         // how far the range goes back
	back   countField         // how far one end lies back
	ago    *ui.Signal[bool]   // an end is set as a count back from now
	month  *ui.Signal[int]    // of the calendar, counted from the one of the end
	clocks *ui.ScrollState
	used   []timeRange // the ranges picked before, the last one first
	fresh  bool        // nothing was picked since the panel opened
	ways   []way       // into the range that shows, through the charts
	turned time.Time   // when a chart led to another range last
}

var pnTime = newTimePicker()

func newTimePicker() *timePicker {
	return &timePicker{
		kept:  &keeper{},
		shown: ui.NewSignal(false), part: ui.NewSignal(""), ago: ui.NewSignal(false), month: ui.NewSignal(0),
		quick: newCountField("7", "d"), back: newCountField("1", "d"), clocks: ui.NewScrollState(),
	}
}

// A chart can lead back to a quota cycle only within its account.
func (t *timePicker) note(sel Selection) {
	t.kept = t.kept.in(ui.Current())
	if sel.ranged() && (AccountKey{sel.Subscription.One(), sel.Account}) != t.kept.plan && len(t.ways) > 0 && t.ways[0].from.Period == periodQuota {
		t.ways = nil
	}
	t.kept.note(sel)
}

// open shows a panel, or closes the one that is open.
func (t *timePicker) open(part string, v *Screen) {
	if t.shown.Peek() && t.part.Peek() == part {
		t.shown.Set(false)
		return
	}
	t.fresh = t.fresh || !t.shown.Peek()
	t.month.Set(0)
	if end, ok := partEnd(part); ok {
		r := v.at().timeRange
		seconds := -r.From
		if end == rangeUntil {
			seconds = -r.Until
		}
		t.ago.Set(r.Period == periodCustom && seconds > 0)
		if t.ago.Peek() {
			t.back.set(seconds)
		}
		t.toClock(v.span().clock(end))
	}
	t.part.Set(part)
	t.shown.Set(true)
}

func partEnd(part string) (rangeEnd, bool) {
	switch part {
	case pnTimeFrom:
		return rangeFrom, true
	case pnTimeUntil:
		return rangeUntil, true
	}
	return rangeFrom, false
}

// show goes to a range and leaves the panel open. The ones on the way to it
// are not kept.
func (t *timePicker) show(v *Screen, nav func(Selection), r timeRange) {
	t.ways = nil
	t.kept.pick(r)
	if r.Period == periodCustom && !usual(r) {
		if !t.fresh && len(t.used) > 0 {
			t.used = t.used[1:]
		}
		t.keep(r)
		t.fresh = false
	}
	n := v.at()
	n.timeRange = r
	nav(n)
}

// leave goes to a range and closes the panel.
func (t *timePicker) leave(v *Screen, nav func(Selection), r timeRange) {
	t.shown.Set(false)
	t.show(v, nav, r)
}

// into goes to a part of the range that a chart shows, and remembers the way
// back.
func (t *timePicker) into(v *Screen, nav func(Selection), r timeRange) {
	from := v.Select.timeRange
	ways := append(t.waysTo(from), t.wayInto(from, r))
	t.kept.pick(r)
	t.through(v, nav, r, ways)
}

// out leads back through a chart. A second click on it can come before the
// figures of the first.
func (t *timePicker) out(v *Screen, nav func(Selection)) {
	if v.at().timeRange != v.Select.timeRange {
		return // it is left already
	}
	t.backOut(v, nav)
}

// through goes to a range that a chart leads to. It is not among those that
// the reader picked, which stay as they are.
func (t *timePicker) through(v *Screen, nav func(Selection), r timeRange, ways []way) {
	t.ways, t.turned = ways, ui.Current().Now()
	t.shown.Set(false)
	n := v.at()
	n.timeRange = r
	nav(n)
}

// turning reports the moment after a chart led to another one. The second
// press of a double click would lead on from there.
func (t *timePicker) turning() bool {
	since := ui.Current().Now().Sub(t.turned)
	return since >= 0 && since < pnTurnPause
}

// waysTo are the ways that end at a range. One that was reached otherwise has
// none.
func (t *timePicker) waysTo(r timeRange) []way {
	ways := t.ways
	for len(ways) > 0 && ways[len(ways)-1].to != r {
		ways = ways[:len(ways)-1]
	}
	return ways
}

func (t *timePicker) keep(r timeRange) {
	t.used = slices.DeleteFunc(t.used, func(u timeRange) bool { return u == r })
	t.used = append([]timeRange{r}, t.used...)
	t.used = t.used[:min(len(t.used), pnUsedShown)]
}

// ---- the bar ----

// pnRangeBar shows the picked range. Its calendar opens the usual ranges, and
// each end opens the days to move it to.
func pnRangeBar(v *Screen, nav func(Selection)) {
	from, until := v.at().text(v.span(), pnNow(v))
	if v.Select.Period == periodQuota && !v.cycleMissing() {
		from = v.From.Local().Format(minuteLayout())
		if v.Select.Back > 0 {
			until = v.Until.Local().Format(minuteLayout())
		}
	}
	short := v.at().shortUntil(v.span(), until)
	bar := ui.Row().Style(s.Height(pnBarHeight), s.Shrink(0), s.Align(s.Center), s.Gap(2), s.Padding(0, 2), s.Radius(pnRadius), s.Background(pnTrack), pnNoHandle).Children(func() {
		pnCycleSwitch(v)
		pnTimePart(v, pnTimeQuick, Say("常用时间", "Common ranges"), func() {
			glyph("calendar", 15, pnIconLit)
			glyph("chevron-down", 12, pnArrow)
		})
		if v.cycleMissing() {
			return
		}
		pnTimePart(v, pnTimeFrom, Say("开始时间 ", "From ")+from, func() { pnText(from, 13, pnInk).Style(s.NoWrap(true), s.FontFeatures(pnDigits)) })
		glyph("arrow", 14, pnArrow)
		pnTimePart(v, pnTimeUntil, Say("结束时间 ", "Until ")+until, func() { pnText(short, 13, pnInk).Style(s.NoWrap(true), s.FontFeatures(pnDigits)) })
	})
	pnTimePopover(bar, v, nav)
}

func pnTimePopover(bar ui.Element, v *Screen, nav func(Selection)) {
	ui.PopoverBase(bar, pnTime.shown, func(panel ui.Element) {
		panel.Label(Say("时间范围", "Time range")).Style(
			s.Padding(pnPanelPad), s.Radius(pnRadius), s.Background(pnPanel),
			s.Shadow(s.BoxShadow{Y: 10, Blur: 30, Color: s.RGBA(0, 0, 0, .3)}), pnPanelIn,
		)
		ui.Dynamic(func() {
			if !v.Select.ranged() || pnTime.part.Get() == periodQuota {
				pnCyclePanel(v, nav)
				return
			}
			if end, ok := partEnd(pnTime.part.Get()); ok {
				pnEndPanel(v, nav, end)
				return
			}
			pnQuickPanel(v, nav)
		})
	}, ui.Placement{Offset: 6})
}

// shortUntil leaves out of the end what the start tells already: the day of
// hours within one, and the year. The switches need the room beside it.
func (r timeRange) shortUntil(at span, until string) string {
	if r.From <= 0 || r.Until <= 0 || at.clock(rangeFrom) == 0 {
		return until
	}
	clock := at.until.Format("15:04")
	if at.clock(rangeUntil) == minutesPerDay {
		clock = "24:00"
	}
	switch day := at.lastDay(); {
	case day.Equal(at.day(rangeFrom)):
		return clock
	case day.Year() == at.from.Year():
		return day.Format(dayLayout()) + clockAfter() + clock
	}
	return until
}

func pnTimePart(v *Screen, part, label string, body func()) {
	ui.Dynamic(func() {
		ground := pnTouch(pnCard)
		if pnTime.shown.Get() && pnTime.part.Get() == part {
			ground = pnTouchOn(pnRaise)
		}
		pnTap(ui.Row().Label(label), func() { pnTime.open(part, v) }).Children(body).
			Style(s.Height(24), s.Padding(0, 8), s.Gap(5), s.Align(s.Center), s.Radius(2.4), ground)
	})
}

// ---- the usual ranges ----

var pnUsualRanges = []struct {
	name  words
	picks timeRange
}{
	{words{"今天", "Today"}, timeRange{}},
	{words{"昨天", "Yesterday"}, timeRange{Period: periodYesterday}},
	{words{"最近 5 小时", "Last 5 hours"}, lastSeconds(5 * secondsPerHour)},
	{words{"最近 24 小时", "Last 24 hours"}, lastSeconds(secondsPerDay)},
	{words{"最近 7 天", "Last 7 days"}, lastDays(7)},
	{words{"最近 30 天", "Last 30 days"}, lastDays(30)},
	{words{"本账期", "This period"}, timeRange{Period: periodMonth}},
	{words{"上一账期", "Last period"}, timeRange{Period: periodMonth, Back: 1}},
}

func usual(r timeRange) bool {
	for _, one := range pnUsualRanges {
		if one.picks == r {
			return true
		}
	}
	return false
}

func pnQuickPanel(v *Screen, nav func(Selection)) {
	ui.Column().Style(s.Width(pnQuickWidth()-2*pnPanelPad), s.Gap(16)).Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Height(20), s.Align(s.Center)).Children(func() {
				pnPanelTitle("bolt", Say("快速选择", "Quick pick"))
				ui.Spacer()
				pnSteps(v, nav)
			})
			pnCount(pnTime.quick, countWords{before: Say("最近", "Last")}, lastCount, func(r timeRange) { pnTime.leave(v, nav, r) })
		})
		if v.Select.Period == periodCustom && len(v.cycleChoices()) > 0 {
			pnLink(Say("额度周期", "Quota cycles"), func() { pnTime.open(periodQuota, v) })
		}
		pnUsualRows(v, nav)
		if len(pnTime.used) > 0 {
			ui.Column().Style(s.Width(s.Fill), s.Gap(4)).Children(func() {
				pnPanelTitle("history", Say("最近使用", "Used before"))
				for _, r := range pnTime.used {
					pnUsedRow(v, nav, r)
				}
			})
		}
	})
}

func pnUsualRows(v *Screen, nav func(Selection)) {
	ui.Column().Style(s.Width(s.Fill), s.Gap(4)).Children(func() {
		pnPanelTitle("star", Say("常用", "Common"))
		for row := range slices.Chunk(pnUsualRanges, 2) {
			ui.Row().Style(s.Width(s.Fill), s.Gap(16)).Children(func() {
				for _, r := range row {
					pnRangeRow(v, nav, r.picks, func() { pnText(r.name.String(), 13, pnInk) })
				}
			})
		}
	})
}

// lastCount is the range over a count of hours, or of days with today.
func lastCount(n int64, unit string) (timeRange, bool) {
	if unit == "h" {
		return lastSeconds(n * secondsPerHour), true
	}
	return lastDays(int(n * backSeconds[unit] / secondsPerDay)), true
}

func pnPanelTitle(icon, name string) {
	ui.Row().Style(s.Height(20), s.Align(s.Center), s.Gap(7)).Children(func() {
		glyph(icon, 14, pnIcon)
		pnText(name, 12, pnMute)
	})
}

// pnRangeRow leads to a range, and is lit while that range is on.
func pnRangeRow(v *Screen, nav func(Selection), r timeRange, body func()) {
	ground := pnTouch(pnPanelLit)
	if v.at().timeRange == r {
		ground = pnTouchOn(pnPanelPick)
	}
	pnTap(ui.Row(), func() { pnTime.leave(v, nav, r) }).Children(body).Style(
		s.Grow(1), s.Basis(0), s.Height(pnQuickRow), s.Margin(0, -8), s.Padding(0, 8), s.Gap(6), s.Align(s.Center),
		s.Radius(2.4), ground,
	)
}

func pnUsedRow(v *Screen, nav func(Selection), r timeRange) {
	at := r.at(pnNow(v))
	from, until := r.text(at, pnNow(v))
	ui.Row().Style(s.Width(s.Fill)).Children(func() {
		pnRangeRow(v, nav, r, func() {
			pnDigitsText(from, 13, pnInk, s.Regular)
			glyph("arrow", 13, pnArrow)
			pnDigitsText(until, 13, pnInk, s.Regular)
			ui.Spacer()
			if used, ok := v.used(at); ok {
				pnDigitsText(pnTotal(used), 12, pnMute, s.Regular)
			}
		})
	})
}

// pnSteps moves the range by its own length.
func pnSteps(v *Screen, nav func(Selection)) {
	r, now := v.at().timeRange, pnNow(v)
	at := v.span()
	var back, on func()
	if r.Period == periodQuota {
		pnCycleStep(v, nav)
		return
	}
	if len(v.Days) > 0 && at.from.After(v.Days[0].At) {
		back = func() { pnTime.show(v, nav, r.step(at, -1, now)) }
	}
	if !r.running() {
		on = func() { pnTime.show(v, nav, r.step(at, 1, now)) }
	}
	pnStep("chevron-left", Say("上一时段", "Earlier"), back)
	pnStep("chevron-right", Say("下一时段", "Later"), on)
}

// pnStep is a small button with an arrow. Without a tap it leads nowhere and
// is dim.
func pnStep(icon, label string, tap func()) {
	look := s.Of(s.Width(24), s.Height(20), s.Align(s.Center), s.Justify(s.Center), s.Radius(2.4))
	if tap == nil {
		ui.Row().Style(look).Children(func() { glyph(icon, 14, pnPanelPick) })
		return
	}
	pnTap(ui.Row().Label(label), tap).Style(look, pnTouch(pnPanelPick)).Children(func() { glyph(icon, 14, pnIconLit) })
}

// pnQuickWidth holds the count with its words, which are longer in English.
func pnQuickWidth() float32 {
	if inEnglish.Load() {
		return pnQuickWideEn
	}
	return pnQuickWide
}

// ---- a count and its unit ----

type countField struct {
	count, unit *ui.Signal[string]
}

func newCountField(count, unit string) countField {
	return countField{ui.NewSignal(count), ui.NewSignal(unit)}
}

func (c countField) set(seconds int64) {
	count, unit := backParts(seconds)
	c.count.Set(strconv.FormatInt(count, 10))
	c.unit.Set(unit)
}

// typed is what was typed, and whether it is a count.
func (c countField) typed() (n int64, ok bool) {
	n, err := strconv.ParseInt(c.count.Get(), 10, 32)
	return n, err == nil && n > 0
}

// pnUnits is the switch of the units, narrower than the ones of the page.
func pnUnits(unit *ui.Signal[string]) {
	ui.Row().Style(s.Height(pnFieldTall), s.Padding(0, 2), s.Gap(2), s.Radius(pnRadius), s.Background(pnBase), s.Align(s.Center)).Children(func() {
		for _, u := range backUnits {
			ground, ink := pnTouch(pnPanel), pnGroupInk(pnMute, pnSub)
			name := u.name.String()
			if u.key == unit.Get() {
				ground, ink = s.Background(pnPanelPick), s.TextColor(pnInk)
			}
			pnTap(ui.Row().Group().Label(name), func() { unit.Set(u.key) }).Children(func() { pnText(name, 13, pnMute).Style(s.NoWrap(true), ink) }).
				Style(s.Height(24), s.Padding(0, 7), s.Align(s.Center), s.Radius(2.4), ground)
		}
	})
}

// countWords make a sentence of a count.
type countWords struct{ before, after string }

// pnCount asks for a count of hours, days or weeks. to is the range it leads
// to.
func pnCount(field countField, words countWords, to func(int64, string) (timeRange, bool), apply func(timeRange)) {
	result := func() (timeRange, bool) {
		n, ok := field.typed()
		if !ok {
			return timeRange{}, false
		}
		return to(n, field.unit.Get())
	}
	enter := func() {
		if r, ok := result(); ok {
			apply(r)
		}
	}
	ui.Row().Style(s.Width(s.Fill), s.Height(pnFieldTall), s.Align(s.Center), s.Gap(8)).Children(func() {
		if words.before != "" {
			pnText(words.before, 13, pnSub).Style(s.NoWrap(true))
		}
		ui.TextInputBase(field.count).MaxLength(pnFieldTyped).OnSubmit(enter).Label(Say("数量", "Count")).Style(
			s.Width(pnFieldWide), s.Height(pnFieldTall), s.Padding(0, 10), s.Align(s.Center), s.Radius(pnRadius), s.Background(pnBase),
			s.FontSize(13), s.TextColor(pnInk), s.FontFeatures(pnDigits),
		)
		ui.Dynamic(func() { pnUnits(field.unit) })
		if words.after != "" {
			pnText(words.after, 13, pnSub).Style(s.NoWrap(true))
		}
		ui.Spacer()
		ui.Dynamic(func() {
			ground, ink := pnTouchOn(pnPanelPick), pnInk
			if _, ok := result(); !ok {
				ground, ink = s.Background(pnBase), pnMute
			}
			label := Say("应用", "Apply")
			pnTap(ui.Row().Label(label), enter).Children(func() { pnText(label, 13, ink).Style(s.NoWrap(true)) }).
				Style(s.Height(pnFieldTall), s.Padding(0, 12), s.Align(s.Center), s.Radius(pnRadius), ground)
		})
	})
}
