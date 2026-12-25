package pages

import (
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
// place would read as a missing reading.

const (
	pnQuotaRow    = 64
	pnQuotaOldRow = 53
	pnQuotaLogo   = 22
	pnQuotaCells  = 4  // the most windows an account has: two pools of two
	pnQuotaApart  = 12 // the least space between them
	pnWhenLine    = 14
	pnSquareSide  = 5
	pnSquareShare = 100. / (pnSquareSide * pnSquareSide)
)

// squareSize is how large a square of 25 blocks is drawn.
type squareSize struct{ pitch, block, round float32 }

func (q squareSize) width() float32 { return (pnSquareSide-1)*q.pitch + q.block }

// figureSize is the type beside a square: the window's length, its share and
// the percent sign.
type figureSize struct{ length, share, percent, height float32 }

var (
	pnSmallSquare = squareSize{pitch: 7, block: 5.2, round: .7}
	pnLargeSquare = squareSize{pitch: 10.5, block: 8.2, round: 1.2}
	pnSmallFigure = figureSize{length: 12, share: 17, percent: 12, height: 19}
	pnLargeFigure = figureSize{length: 13, share: 23, percent: 14, height: 26}
)

// pnAccount is one account of a subscription with its newest windows.
type pnAccount struct {
	client, sub, id, name string
	windows               []Allowance
}

func pnQuota(v *Screen, nav func(Selection), mute func(string)) {
	now := pnNow(v)
	accounts := pnAccounts(v)
	ui.Column().Style(s.Width(s.Fill), s.Shrink(0)).Children(func() {
		ui.Row().Style(s.Height(22), s.Align(s.Center)).Children(func() { pnBold(Say("订阅额度", "Quotas"), 14, pnInk, true) })
		pnSpace(4)
		if len(accounts) == 0 {
			pnNoQuota(nav)
			return
		}
		old := false
		for _, a := range accounts {
			if a.old() && !old {
				old = true
				pnSpace(13)
			}
			pnMoves.tableRow("account "+a.sub+a.id, func() { pnAccountRow(a, now, mute) })
		}
	})
}

func pnNoQuota(nav func(Selection)) {
	ui.Row().Style(s.Align(s.Center), s.Gap(12)).Children(func() {
		pnText(Say("暂无额度数据", "No quota readings yet"), 13, pnMute)
		pnLink(Say("前往「配置」开启自动查询", "Turn on the checks in Settings"), func() { nav(Selection{Page: "config"}) })
	})
}

// pnAccounts gathers the readings by account. An account read through two
// clients is one row, and each window shows its newest reading.
func pnAccounts(v *Screen) []pnAccount {
	sel := v.Select
	at := map[string]int{}
	var out []pnAccount
	for _, w := range v.Windows {
		if w.AsOf.IsZero() || w.Remaining == nil || sel.Subscription != "" && w.Subscription != sel.Subscription {
			continue
		}
		key := w.Subscription + "\x00" + w.Account
		i, ok := at[key]
		if !ok {
			i = len(out)
			at[key] = i
			out = append(out, pnAccount{client: w.Client, sub: w.Subscription, id: w.Account})
		}
		out[i].add(w.settled(pnNow(v)))
	}
	for i := range out {
		sort.SliceStable(out[i].windows, func(a, b int) bool { return pnWindowBefore(out[i].windows[a], out[i].windows[b]) })
	}
	pnNameAccounts(out, v.Aliases)
	sort.SliceStable(out, func(a, b int) bool { return pnAccountBefore(out[a], out[b]) })
	return out
}

func (a *pnAccount) add(w Allowance) {
	i := slices.IndexFunc(a.windows, func(o Allowance) bool { return o.Minutes == w.Minutes && o.Pool == w.Pool })
	switch {
	case i < 0:
		a.windows = append(a.windows, w)
	case w.AsOf.After(a.windows[i].AsOf):
		a.windows[i] = w
	}
}

// settled is the window as far as it is known now. Once it has started again
// since it was read, its share says nothing any more.
func (a Allowance) settled(now time.Time) Allowance {
	reset := !a.Reset.IsZero() && !a.Reset.After(now)
	if reset || now.Sub(a.AsOf) > time.Duration(a.Minutes)*time.Minute {
		none := 0.0
		a.Remaining, a.Ended, a.Stale, a.Risk = &none, true, true, false
	}
	return a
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

// old reports an account whose every reading is out of date.
func (a pnAccount) old() bool {
	return !slices.ContainsFunc(a.windows, func(w Allowance) bool { return !w.Stale })
}

// lines reports a line of words below the windows: when they come back, or
// that they have.
func (a pnAccount) lines() bool {
	return slices.ContainsFunc(a.windows, func(w Allowance) bool { return !w.Stale || w.Ended })
}

func (a pnAccount) newest() time.Time {
	var at time.Time
	for _, w := range a.windows {
		if w.AsOf.After(at) {
			at = w.AsOf
		}
	}
	return at
}

// urgent is the window that limits work first among the current ones.
func (a pnAccount) urgent() Allowance {
	best := a.windows[0]
	for _, w := range a.windows[1:] {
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

// pnNameAccounts tells the accounts of one subscription apart: by alias, else
// by number in the order of their identifiers. An identifier never shows.
func pnNameAccounts(accounts []pnAccount, aliases map[string]string) {
	ids := map[string][]string{}
	for _, a := range accounts {
		ids[a.sub] = append(ids[a.sub], a.id)
	}
	for i, a := range accounts {
		same := ids[a.sub]
		slices.Sort(same)
		switch {
		case aliases[a.id] != "":
			accounts[i].name = aliases[a.id]
		case len(same) > 1:
			accounts[i].name = fmt.Sprint(slices.Index(same, a.id) + 1)
		}
	}
}

func pnAccountRow(a pnAccount, now time.Time, mute func(string)) {
	height := float32(pnQuotaRow)
	if !a.lines() {
		height = pnQuotaOldRow
	}
	ui.Row().Style(s.Width(s.Fill), s.Height(height), s.Shrink(0), s.Padding(6, 0, 0, 0), s.Align(s.Start)).Children(func() {
		pnAccountName(a, now)
		ui.Row().Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Align(s.Start)).Children(func() {
			for i := range max(pnQuotaCells, len(a.windows)) {
				ui.Column().Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Gap(6), s.Padding(0, pnQuotaApart, 0, 0)).Children(func() {
					if i < len(a.windows) {
						pnMoves.line(a.windows[i].name(), func() { pnWindow(a.windows[i], now, mute) })
					}
				})
			}
		})
	})
}

func pnAccountName(a pnAccount, now time.Time) {
	ink, dim := pnInk, float32(1)
	if a.old() {
		ink, dim = pnSub, .55
	}
	ui.Row().Style(s.Width(pnLeadWidth), s.Shrink(0), s.Height(pnSmallSquare.width()), s.Align(s.Center), s.Gap(12)).Children(func() {
		brandTint(a.client, pnQuotaLogo, pnInk).Style(s.Opacity(dim))
		ui.Column().Style(s.Grow(1), s.Basis(0), s.MinWidth(0)).Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(5)).Children(func() {
				pnBold(SubscriptionName(a.sub), 14, ink, false).Style(s.NoWrap(true), s.Shrink(0))
				pnText(a.name, 13, pnMute).Style(pnFit)
			})
			if a.old() {
				pnText(pnAgo(a.newest(), now), 12, pnOld)
			}
		})
	})
}

// pnWindow is one quota window: its square, its length and share, and below
// them when it comes back, when it may run out, or that it has come back.
func pnWindow(a Allowance, now time.Time, mute func(string)) {
	ui.Row().Style(s.Height(pnSmallSquare.width()), s.Gap(11)).Label(pnWindowLabel(a, now)).Tooltip(pnWindowTip(a, now)).Children(func() {
		pnSquare(pnMoves, a, pnSmallSquare)
		pnWindowFigure(a, pnSmallFigure)
		pnMuteRisk(a, mute)
	})
	pnWindowWhen(a, now)
}

// pnWindowFigure is a window's length over the share that is left.
func pnWindowFigure(a Allowance, size figureSize) {
	ink, dim := pnInk, pnMute
	switch {
	case a.Stale:
		ink, dim = pnSub, pnOld
	case a.Risk:
		ink = pnWarn
	}
	ui.Column().Children(func() {
		ui.Row().Style(s.Height(14), s.Align(s.Center), s.Gap(6)).Children(func() {
			pnText(a.Length, size.length, dim)
			pnPoolLogos(a)
		})
		ui.Row().Style(s.Height(size.height), s.Align(s.Baseline)).Children(func() {
			if a.Ended {
				pnDigitsText("—", size.share, dim, s.Medium)
				return
			}
			pnDigitsText(fmt.Sprintf("%.0f", *a.Remaining), size.share, ink, s.Medium)
			pnText("%", size.percent, ink)
		})
	})
}

func pnMuteRisk(a Allowance, mute func(string)) {
	if a.Risk && a.Key != "" {
		pnMuteButton(func() { mute(a.Key) })
	}
}

func pnMuteButton(tap func()) {
	mute := Say("本次不再提醒", "Mute this warning")
	pnTap(ui.Row(), tap).Style(s.Width(20), s.Height(20), s.Align(s.Center), s.Justify(s.Center), s.Radius(pnRadius), pnHover(pnCard)).
		Label(mute).Tooltip(mute).Children(func() { glyph("bell-off", 14, pnWarn) })
}

// pnPoolLogos marks the pool of a login that has more than one, once, on its
// shortest window.
func pnPoolLogos(a Allowance) {
	if a.Minutes >= weeklyWindowMinutes {
		return
	}
	logos := map[string][]string{"gemini": {"gemini"}, "claude-gpt": {"claude", "openai"}}[a.Pool]
	for _, name := range logos {
		el := brandTint(name, 12, pnSub)
		if a.Stale {
			el.Style(s.Opacity(.55))
		}
	}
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

// pnWindowWhen is the line below a window. An old reading has none: its age
// stands beside the name of the account.
func pnWindowWhen(a Allowance, now time.Time) {
	switch {
	case a.Ended:
		pnText(pnHasReset(), 11.5, pnOld).Style(s.NoWrap(true))
	case !a.Stale:
		pnNextMoment(a, now).draw()
	}
}

func pnHasReset() string { return Say("已重置", "has reset") }

// windowMoment is what happens to a window next: it comes back, or it may run
// out before that.
type windowMoment struct {
	when  whenText
	early bool // it may run out first
}

func pnNextMoment(a Allowance, now time.Time) windowMoment {
	if a.Risk && !a.Exhaust.IsZero() {
		return windowMoment{pnExhaustText(a.Exhaust, now), true}
	}
	return windowMoment{when: pnResetText(a.Reset, now)}
}

// draw names the time beside a clock, or beside an hourglass when the window
// may run out first. The words after the time in Chinese, and before it in
// English, are left out where the column has no room for them.
func (m windowMoment) draw() {
	if m.when.at == "" {
		return
	}
	icon, ink, strong, tint := "clock", pnMute, pnSub, pnClock
	if m.early {
		icon, ink, strong, tint = "hourglass", pnWarn, pnWarn, pnWarn
	}
	words, first := m.when.after(), false
	if before := m.when.before(); before != "" {
		words, first = before, true
	}
	side := s.Start
	if first {
		side = s.End // of a row that runs the other way
	}
	line := s.Of(s.Height(pnWhenLine), s.Align(s.Center), s.Shrink(0), s.Gap(4))
	ui.Row().Style(s.Height(pnWhenLine), s.Align(s.Center), s.Gap(5)).Children(func() {
		glyph(icon, 12, tint)
		ui.Row().Style(s.Height(pnWhenLine), s.MinWidth(0), s.Shrink(1), s.Gap(4), s.Wrap(true), s.Overflow(s.ClipY), s.Reverse(first), s.Justify(side)).Children(func() {
			ui.Row().Style(line).Children(func() {
				if m.when.day != "" {
					pnText(m.when.day, 11.5, ink).Style(s.NoWrap(true))
				}
				pnDigitsText(m.when.at, 11.5, strong, s.Medium)
			})
			if words != "" {
				ui.Row().Style(line).Children(func() { pnText(words, 10.5, ink).Style(s.NoWrap(true)) })
			}
		})
	})
}
