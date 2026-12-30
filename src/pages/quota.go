package pages

import (
	"cmp"
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// What each account has left: a row for an account, a square for each of its
// windows. An account without a window leaves no gap for it, since an empty
// place would read as a missing reading. All of it is of now, whatever range the
// rest of the page is for.

const (
	pnQuotaRow     = 64
	pnQuotaTop     = 4
	pnQuotaOldGap  = 13 // above the accounts with old readings
	pnQuotaCard    = 4  // how far the card of an account that is dragged reaches past its row
	pnQuotaFoot    = 24 // empty below the accounts, where one can be dropped too
	pnQuotaLogo    = 22
	pnQuotaCells   = 4  // the most windows an account has: two pools of two
	pnQuotaFew     = 2  // up to this many stand above the figures of the page
	pnQuotaApart   = 12 // the least space between them
	pnQuotaLineGap = 11 // between two lines of one account
	pnWhenLine     = 14
	pnBellGap      = 6 // from a share to the bell of its warning
	pnBellSide     = 20
	pnSquareSide   = 5
	pnSquareShare  = 100. / (pnSquareSide * pnSquareSide)
)

// squareSize is how large a square of 25 blocks is drawn.
type squareSize struct{ pitch, block, round float32 }

func (q squareSize) width() float32 { return (pnSquareSide-1)*q.pitch + q.block }

// figureSize is the type beside a square: the window's length, its share and
// the percent sign.
type figureSize struct{ length, share, percent, height float32 }

// windowLook is how large a window is drawn: in the row of an account, and on the
// page of a single subscription.
type windowLook struct {
	square squareSize
	figure figureSize
}

var (
	pnSmallSquare = squareSize{pitch: 7, block: 5.2, round: .7}
	pnLargeSquare = squareSize{pitch: 10.5, block: 8.2, round: 1.2}
	pnSmallFigure = figureSize{length: 12, share: 17, percent: 12, height: 19}
	pnLargeFigure = figureSize{length: 13, share: 23, percent: 14, height: 26}
	pnSmallWindow = windowLook{pnSmallSquare, pnSmallFigure}
	pnLargeWindow = windowLook{pnLargeSquare, pnLargeFigure}
)

// pnAccount is one account of a subscription with its newest windows, and with
// what else it has left.
type pnAccount struct {
	client, sub, id, name string
	windows               []Allowance
	readings              []quotaReading
}

func pnQuota(v *Screen, nav func(Selection), mute func(string), b *accountBoard) {
	now := pnNow(v)
	accounts := b.accounts(v)
	columns := pnQuotaColumns(accounts)
	ui.Column().Style(s.Width(s.Fill), s.Shrink(0)).Children(func() {
		pnQuotaTitle()
		pnSpace(pnQuotaTop)
		if len(accounts) == 0 {
			pnNoQuota(v, nav)
		}
		b.offerReset(ui.Column().Style(s.Width(s.Fill), s.Shrink(0))).Children(func() {
			b.within(pnScroll.shown)
			pnMoves.table("accounts", func(rows *tableRows) {
				b.rows(v, pnQuotaStands(accounts), pnQuotaReach, rows, func(a accountStand, handle accountHandle) {
					a.row(columns, now, mute, handle.grab, nav)
				})
			})
		})
	})
}

func pnQuotaTitle() {
	pnPlotTitle("quota", Say("当前额度", "Current quotas"), nil)
}

// pnQuotaReach is the margin of the page, and what is empty around the accounts.
var pnQuotaReach = accountReach{top: pnQuotaTop, side: pnPageSide, foot: pnQuotaFoot, card: pnQuotaCard}

// pnQuotaStands is where each account stands in the table.
func pnQuotaStands(accounts []pnAccount) []accountStand {
	out := make([]accountStand, len(accounts))
	y, old := float32(0), false
	for i, a := range accounts {
		above := float32(0)
		if a.old() && !old {
			old, above = true, pnQuotaOldGap
		}
		y += above
		out[i] = accountStand{pnAccount: a, above: above, y: y, height: a.rowHeight()}
		y += out[i].height
	}
	return out
}

// windowKey tells the readings of one window from all others.
type windowKey struct {
	sub, account, pool string
	minutes            int64
}

// An account detail never borrows another account's balances or windows.
func (sel Selection) includes(sub, account string) bool {
	return (sel.Account == "" || sel.Account == account) && (!sel.Subscription.Any() || sel.Subscription.Has(sub))
}

// pnAccounts gathers the readings by account. An account read through two
// clients is one row, and each window shows its newest reading.
func pnAccounts(v *Screen) []pnAccount {
	now := pnNow(v)
	keys, readings := groupReadings(v)
	var out []pnAccount
	for _, key := range keys {
		w := newestReading(readings[key]).settled(now)
		a := accountIn(&out, w.Client, key.sub, key.account)
		a.windows = append(a.windows, w)
	}
	for _, o := range v.Observations {
		if !v.Select.includes(o.Subscription, o.Account) {
			continue
		}
		a := accountIn(&out, o.Client, o.Subscription, o.Account)
		a.readings = append(a.readings, newReading(o, now))
	}
	for i, a := range out {
		sort.SliceStable(a.windows, func(x, y int) bool { return pnWindowBefore(a.windows[x], a.windows[y]) })
		out[i].name = a.number(v)
	}
	sort.SliceStable(out, func(a, b int) bool { return pnAccountBefore(out[a], out[b]) })
	return out
}

func groupReadings(v *Screen) ([]windowKey, map[windowKey][]Allowance) {
	var keys []windowKey
	readings := map[windowKey][]Allowance{}
	for _, w := range v.Windows {
		if !w.read() || !v.Select.includes(w.Subscription, w.Account) {
			continue
		}
		key := windowKey{w.Subscription, w.Account, w.Pool, w.Minutes}
		if len(readings[key]) == 0 {
			keys = append(keys, key)
		}
		readings[key] = append(readings[key], w)
	}
	return keys, readings
}

// accountIn finds an account in the list, or adds it to that.
func accountIn(all *[]pnAccount, client, sub, id string) *pnAccount {
	i := slices.IndexFunc(*all, func(a pnAccount) bool { return a.sub == sub && a.id == id })
	if i < 0 {
		i = len(*all)
		*all = append(*all, pnAccount{client: client, sub: sub, id: id})
	}
	return &(*all)[i]
}

// read reports a window that a reading tells something about.
func (a Allowance) read() bool { return !a.AsOf.IsZero() && a.Remaining != nil }

// newestReading is the newest of the readings of one window, whatever their
// order. Not every source says when the window comes back, so the newest one
// that does tells it instead, for as long as both speak of the same window: it
// had not come back when the others were read, and none of them has more left.
func newestReading(readings []Allowance) Allowance {
	const rounding = 1 // point, since a source can round the other way
	slices.SortStableFunc(readings, func(a, b Allowance) int {
		return cmp.Or(b.AsOf.Compare(a.AsOf), b.Reset.Compare(a.Reset), cmp.Compare(*a.Remaining, *b.Remaining), cmp.Compare(a.Origin, b.Origin))
	})
	newest := readings[0]
	i := slices.IndexFunc(readings, func(a Allowance) bool { return !a.Reset.IsZero() })
	if i < 1 {
		return newest
	}
	told := readings[i]
	low := *told.Remaining
	for j := i - 1; j >= 0; j-- {
		if !told.Reset.After(readings[j].AsOf) || *readings[j].Remaining > low+rounding {
			return newest
		}
		low = min(low, *readings[j].Remaining)
	}
	if newest.Refill.At.After(told.AsOf) {
		return newest
	}
	newest.Reset, newest.Fixed = told.Reset, told.Fixed
	newest.Start, newest.CycleGroup, newest.LastCycle = told.Start, told.CycleGroup, told.LastCycle
	return newest
}

// pnWindowBefore keeps a pool's windows together, the shorter one first.
func pnWindowBefore(a, b Allowance) bool {
	if a.Pool != b.Pool {
		return pnPoolOrder(a.Pool) < pnPoolOrder(b.Pool)
	}
	return a.Minutes < b.Minutes
}

func pnPoolOrder(pool string) int {
	if pool == "claude-gpt" {
		return 1
	}
	return 0
}

// limits is all that an account has left, as far as it can be compared.
func (a pnAccount) limits() []Allowance {
	out := slices.Clone(a.windows)
	for _, r := range a.readings {
		out = append(out, r.limit)
	}
	return out
}

// old reports an account whose every reading is out of date.
func (a pnAccount) old() bool {
	return !slices.ContainsFunc(a.limits(), func(w Allowance) bool { return !w.Stale })
}

// rowHeight has room for each line of what an account has left, and in it for
// the warnings of its windows. The rows that can be dragged go by it.
func (a pnAccount) rowHeight() float32 {
	if a.allReset() {
		return pnResetRow
	}
	var tall float32
	for _, line := range a.cellLines() {
		var more float32
		for _, c := range line {
			more = max(more, c.window.whenTall())
		}
		tall += pnQuotaRow + more
	}
	return tall
}

func (a pnAccount) newest() time.Time {
	var at time.Time
	for _, w := range a.limits() {
		if w.AsOf.After(at) {
			at = w.AsOf
		}
	}
	return at
}

// urgent is what limits work first among the current ones.
func (a pnAccount) urgent() Allowance {
	all := a.limits()
	best := all[0]
	for _, w := range all[1:] {
		if pnBefore(w, best) {
			best = w
		}
	}
	return best
}

// pnAccountBefore puts the limit that comes first on top, then the accounts
// with old readings, the newest of them first.
func pnAccountBefore(a, b pnAccount) bool {
	if a.old() != b.old() {
		return !a.old()
	}
	if a.old() {
		return a.newest().After(b.newest())
	}
	return pnBefore(a.urgent(), b.urgent())
}

// number tells the accounts of one subscription apart: by alias, else by
// number. An identifier never shows.
func (a pnAccount) number(v *Screen) string {
	names := v.accountNames(a.sub)
	switch {
	case v.Aliases[a.id] != "":
		return v.Aliases[a.id]
	case names.common > 1:
		return fmt.Sprint(slices.Index(names.ids, a.id) + 1)
	}
	return ""
}

// pnQuotaColumns are the shares of the columns that the windows and the other
// readings stand in, the same in every row. While no account fills more than a
// few, they are in line with the figures at the top of the page, and otherwise
// all alike.
func pnQuotaColumns(accounts []pnAccount) []float32 {
	most := 0
	for _, a := range accounts {
		most = max(most, a.columns())
	}
	if most <= pnQuotaFew {
		return []float32{pnFigureMidShare, pnFigureMidShare, pnFigureEndShare}
	}
	return slices.Repeat([]float32{1}, max(pnQuotaCells, most))
}

func (a pnAccount) row(columns []float32, now time.Time, mute func(string), grab s.Attr, nav func(Selection)) {
	row := ui.Row().Style(s.Width(s.Fill), s.Height(a.rowHeight()), s.Shrink(0))
	if a.allReset() {
		row.Style(s.Align(s.Center)).Children(func() {
			pnAccountName(a, now)
			pnResetSummary(a, now)
		})
		return
	}
	row.Style(s.Padding(pnCellGap, 0, 0, 0), s.Align(s.Start)).Children(func() {
		pnAccountName(a, now).Style(grab)
		ui.Column().Style(pnShare(1), s.Gap(pnQuotaLineGap)).Children(func() {
			for _, line := range a.cellLines() {
				pnCellLine(line, columns, func(c quotaCell) {
					if c.reading != nil {
						pnReading(*c.reading, now)
						return
					}
					pnWindow(c.window, now, pnSmallWindow, mute, nav)
				})
			}
		})
	})
}

func pnAccountName(a pnAccount, now time.Time) ui.Element {
	ink, dim := pnInk, float32(1)
	if a.old() {
		ink, dim = pnSub, .55
	}
	return ui.Row().Style(s.Width(pnLeadWidth), s.Shrink(0), s.Height(pnSmallSquare.width()), s.Align(s.Center), s.Gap(12)).Children(func() {
		brandTint(readingLogo(a.client, a.sub), pnQuotaLogo, pnInk).Style(s.Opacity(dim))
		ui.Column().Style(s.Grow(1), s.Basis(0), s.MinWidth(0)).Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(5)).Children(func() {
				pnBold(SubscriptionName(a.sub), 14, ink, false).Style(s.NoWrap(true), s.Shrink(0))
				pnText(a.name, 13, pnMute).Style(pnFit)
			})
			if a.ageByName() {
				pnText(pnAgo(a.newest(), now), 12, pnOld)
			}
		})
	})
}

// pnWindow is one quota window: its square, its length and share, and below them
// when it comes back, when it may run out, or that it has come back.
func pnWindow(a Allowance, now time.Time, size windowLook, mute func(string), nav func(Selection)) {
	cell := ui.Column().Style(s.Width(s.Fill), s.Gap(pnCellGap)).Label(pnWindowLabel(a, now))
	pnWindowCard(a, now).over(cell, pnTipAbove).Children(func() {
		ui.Row().Style(s.Height(size.square.width()), s.Gap(pnMarkGap)).Children(func() {
			if nav != nil && a.CycleGroup != "" {
				pnCycleTap(ui.Row(), a, nav).Children(func() { pnSquare(pnMoves, a, size.square) })
			} else {
				pnSquare(pnMoves, a, size.square)
			}
			pnWindowFigure(a, size.figure, func() { pnWindowBell(a, mute) })
		})
		size.when(a, now)
	})
}

// pnWindowFigure is a window's length over the share that is left, with what
// goes after that.
func pnWindowFigure(a Allowance, size figureSize, after ...func()) {
	ink, dim := pnInk, pnMute
	switch {
	case a.Stale:
		ink, dim = pnSub, pnOld
	case a.Risk || a.spent():
		ink = pnWarn
	}
	ui.Column().Children(func() {
		ui.Row().Style(s.Height(14), s.Align(s.Center), s.Gap(4)).Children(func() {
			pnText(a.Length, size.length, dim)
			if !a.Ended {
				pnText("·", size.length, dim)
				pnText(Say("剩余", "left"), size.length-1, dim).Style(s.NoWrap(true))
			}
			if a.Minutes < weeklyWindowMinutes { // once, on the shorter one beside it
				pnPoolLogos(a)
			}
		})
		ui.Row().Style(s.Height(size.height), s.Align(s.Center), s.Gap(pnBellGap)).Children(func() {
			ui.Row().Style(s.Height(size.height), s.Align(s.Baseline)).Children(func() {
				pnShareValue(a, size, ink, dim)
			})
			for _, draw := range after {
				draw()
			}
		})
	})
}

func pnShareValue(a Allowance, size figureSize, ink, dim s.Color) {
	if a.Ended {
		pnDigitsText("—", size.share, dim, s.Medium)
		return
	}
	pnDigitsText(fmt.Sprintf("%.0f", *a.Remaining), size.share, ink, s.Medium)
	pnText("%", size.percent, ink)
}

// pnWindowBell mutes the warning of a window. A bell on a ground of its own is
// what a click mutes, and one that is struck out says that it is muted.
func pnWindowBell(a Allowance, mute func(string)) {
	switch {
	case a.Risk && a.Key != "":
		pnMuteButton(func() { mute(a.Key) })
	case a.muted():
		muted := Say("已关闭提醒", "Warning muted")
		ui.Row().Style(s.Height(pnBellSide), s.Align(s.Center)).Label(muted).Tooltip(muted).Children(func() { glyph("bell-off", 13, pnMute) })
	}
}

// spent reports a window with nothing left until it resets.
func (a Allowance) spent() bool {
	return !a.Stale && !a.Ended && a.Remaining != nil && *a.Remaining <= 0
}

// muted reports a warning that the owner has muted. One that can still be muted
// has a key, and an old reading warns of nothing.
func (a Allowance) muted() bool { return a.Risk && !a.Stale && a.Key == "" && a.Note != "" }

func pnMuteButton(tap func()) {
	mute := Say("本次不再提醒", "Mute this warning")
	pnTap(ui.Row(), tap).Style(s.Width(pnBellSide), s.Height(pnBellSide), s.Shrink(0), s.Align(s.Center), s.Justify(s.Center), s.Radius(pnRadius), pnTouchOn(pnRaise)).
		Label(mute).Tooltip(mute).Children(func() { glyph("bell", 13, pnWarn) })
}

// pnPoolLogos marks the pool of a login that has more than one.
func pnPoolLogos(a Allowance) {
	for _, name := range poolLogos(a) {
		el := brandTint(name, 12, pnSub)
		if a.Stale {
			el.Style(s.Opacity(.55))
		}
	}
}

// poolLogos are those of the two pools of Antigravity. An adapter may call a pool
// the same, and means something else.
func poolLogos(a Allowance) []string {
	if external(a.Subscription) {
		return nil
	}
	return map[string][]string{"gemini": {"gemini"}, "claude-gpt": {"claude", "openai"}}[a.Pool]
}

// name tells the window from all others.
func (a Allowance) name() string {
	return strings.Join([]string{"left", a.Subscription, a.Account, a.Pool, a.Length}, " ")
}

// pnSquare fills 25 blocks from the bottom row up, 4% each. The block that
// the share ends in takes a tone between lit and dark.
func pnSquare(m *moves, a Allowance, size squareSize) {
	lit := pnQuotaInk
	switch {
	case a.Stale:
		lit = pnOld
	case a.Risk:
		lit = pnWarn
	}
	left := m.to(a.name(), 0, float32(*a.Remaining/pnSquareShare))
	ui.Box().Style(s.Width(size.width()), s.Height(size.width()), s.Shrink(0)).Draw(func(p *ui.Painter, r ui.Rect) {
		share := left.now(p)
		for i := range pnSquareSide * pnSquareSide {
			box := ui.Rect{X: r.X + float32(i%pnSquareSide)*size.pitch, Y: r.Y + float32(pnSquareSide-1-i/pnSquareSide)*size.pitch, W: size.block, H: size.block}
			p.Fill(box, pnOff, size.round)
			switch f := share - float32(i); {
			case f >= 1:
				p.Fill(box, lit, size.round)
			case f > 0:
				p.Fill(box, lit.Alpha(.2+.6*f), size.round)
			}
		}
	})
}
