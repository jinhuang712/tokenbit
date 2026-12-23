package main

import (
	"slices"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// The small panel under the menu bar icon: what each account has left, and
// what today has used.

const (
	glanceWidth = 336
	glancePad   = 16
	glanceCells = 3 // windows side by side
	glanceFoot  = 46
	glanceLogo  = 17
	glanceEmpty = 64
	glanceFresh = 24 * time.Hour // an account that was not read for longer is left out
)

// glance draws the panel. Without a screen it says that there is none yet.
func glance(v *screen, trouble string, open func()) {
	pnInit()
	glanceMoves.turn("glance")
	ui.Themed(pnTheme()).Style(s.Width(glanceWidth)).Children(func() {
		ui.Column().Style(s.Width(glanceWidth), s.Background(pnBase)).Children(func() {
			switch {
			case trouble != "":
				glanceNote(trouble, pnWarn)
			case v == nil:
				glanceNote(say("正在读取本机用量…", "Reading local usage…"), pnMute)
			default:
				glanceQuota(v)
			}
			ui.Box().Style(s.Width(s.Fill), s.Height(1), s.Shrink(0), s.Background(pnRule))
			ui.Row().Style(s.Width(s.Fill), s.Height(glanceFoot), s.Shrink(0), s.Padding(0, glancePad), s.Gap(16), s.Align(s.Center)).Children(func() {
				if v != nil {
					glanceToday(v)
				}
				ui.Spacer()
				glanceOpen(open)
			})
		})
	})
}

func glanceNote(text string, ink s.Color) {
	ui.Row().Style(s.Width(s.Fill), s.Height(glanceEmpty), s.Shrink(0), s.Padding(0, glancePad), s.Align(s.Center)).Children(func() { pnText(text, 13, ink) })
}

func glanceQuota(v *screen) {
	now := pnNow(v)
	accounts := glanceAccounts(pnAccounts(v), now)
	if len(accounts) == 0 {
		glanceNote(say("一天内没有额度读数", "No quota readings within a day"), pnMute)
		return
	}
	ui.Column().Style(s.Width(s.Fill), s.Padding(glancePad), s.Gap(18)).Children(func() {
		for _, a := range accounts {
			glanceMoves.tableRow("account "+a.sub+a.id, func() { glanceAccount(a, now) })
		}
	})
}

func glanceAccount(a pnAccount, now time.Time) {
	ui.Column().Style(s.Width(s.Fill), s.Gap(10)).Children(func() {
		glanceName(a)
		for _, row := range glanceRows(a.windows) {
			glanceRow(row, now)
		}
	})
}

func glanceRow(row []allowance, now time.Time) {
	ui.Row().Style(s.Width(s.Fill), s.Align(s.Start)).Children(func() {
		for i := range max(glanceCells, len(row)) {
			ui.Column().Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Gap(6)).Children(func() {
				if i < len(row) {
					glanceMoves.line(row[i].name(), func() { glanceWindow(row[i], now) })
				}
			})
		}
	})
}

// glanceAccounts keeps what still says something about now: accounts that were
// read within a day, without the windows that have started again since.
func glanceAccounts(accounts []pnAccount, now time.Time) []pnAccount {
	var out []pnAccount
	for _, a := range accounts {
		if now.Sub(a.newest()) > glanceFresh {
			continue
		}
		a.windows = slices.DeleteFunc(slices.Clone(a.windows), func(w allowance) bool {
			reset := !w.Reset.IsZero() && !w.Reset.After(now)
			return reset || now.Sub(w.AsOf) > time.Duration(w.Minutes)*time.Minute
		})
		if len(a.windows) > 0 {
			out = append(out, a)
		}
	}
	return out
}

// glanceRows gives each pool of an account a row of its own.
func glanceRows(windows []allowance) [][]allowance {
	var rows [][]allowance
	for i, w := range windows {
		if i == 0 || w.Pool != windows[i-1].Pool {
			rows = append(rows, nil)
		}
		rows[len(rows)-1] = append(rows[len(rows)-1], w)
	}
	return rows
}

func glanceName(a pnAccount) {
	ink, dim := pnInk, float32(1)
	if a.old() {
		ink, dim = pnSub, .55
	}
	ui.Row().Style(s.Width(s.Fill), s.Height(18), s.Align(s.Center), s.Gap(9)).Children(func() {
		brandTint(a.client, glanceLogo, pnInk).Style(s.Opacity(dim))
		ui.Row().Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Align(s.Center), s.Gap(5)).Children(func() {
			pnBold(subName(a.sub), 13.5, ink, false).Style(s.NoWrap(true), s.Shrink(0))
			pnText(a.name, 12.5, pnMute).Style(pnFit)
		})
	})
}

// glanceWindow is a window as the overview draws it, without the words: the
// clock says that a time is a reset, and the hourglass that it is the end.
func glanceWindow(a allowance, now time.Time) {
	ui.Row().Style(s.Height(pnSmallSquare.width()), s.Gap(9)).Label(pnWindowLabel(a, now)).Tooltip(pnWindowTip(a, now)).Children(func() {
		pnSquare(glanceMoves, a, pnSmallSquare)
		pnWindowFigure(a, pnSmallFigure)
	})
	if a.Stale {
		pnText(pnAgo(a.AsOf, now), 11.5, pnOld).Style(s.NoWrap(true))
		return
	}
	next := pnNextMoment(a, now)
	next.when.what = words{}
	next.draw()
}

func glanceToday(v *screen) { glanceMoves.line("today", func() { glanceUsed(v) }) }

func glanceUsed(v *screen) {
	figure := func(icon, value, more string) ui.Element {
		return ui.Row().Style(s.Align(s.Center), s.Gap(6)).Children(func() {
			glyph(icon, 14, pnIcon)
			ui.Row().Children(func() {
				pnDigitsText(value, 14, pnInk, s.Medium)
				if more != "" {
					pnText(more, 14, pnMute)
				}
			})
		})
	}
	pnText(say("今天", "Today"), 12, pnMute)
	figure("token", pnFigureText(v.Total, pnTotal(v.Total.Token)), "").Label(say("今天的 Token", "Tokens today"))
	more, why := pnUnpriced(v.Total)
	figure("price", pnMoney(v.Total.USD), more).Label(say("今天的等价估值", "API value today")).Tooltip(why)
}

// glanceOpen leads to the main window. It stays out of pnFocus, which counts
// the elements of that window.
func glanceOpen(open func()) {
	ui.Row().Role(ui.RoleButton).Label(say("打开 Tokenbit", "Open Tokenbit")).OnClick(open).Focusable().
		Style(s.Height(28), s.Padding(0, 6, 0, 10), s.Margin(0, -6, 0, 0), s.Gap(4), s.Align(s.Center), s.Radius(pnRadius), pnHover(pnCard)).
		Children(func() {
			pnText(say("打开", "Open"), 12.5, pnSub)
			glyph("chevron-right", 13, pnIcon)
		})
}
