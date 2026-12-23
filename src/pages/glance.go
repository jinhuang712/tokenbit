package pages

import (
	"slices"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// The small panel under the menu bar icon: what each account has left, and
// what today has used.

// The panel under the menu bar.
const (
	GlanceWidth = 336
	glancePad   = 16
	glanceCells = 3  // windows side by side
	GlanceFoot  = 46 // the line at the foot, with today
	glanceLogo  = 17
	GlanceEmpty = 64             // the height without any quota
	glanceFresh = 24 * time.Hour // an account that was not read for longer is left out
)

// Glance draws the panel. Without a screen it says that there is none yet.
func Glance(v *Screen, trouble string, open func()) {
	pnInit()
	glanceMoves.turn("glance")
	ui.Themed(pnTheme()).Style(s.Width(GlanceWidth)).Children(func() {
		ui.Column().Style(s.Width(GlanceWidth), s.Background(pnBase)).Children(func() {
			switch {
			case trouble != "":
				glanceNote(trouble, pnWarn)
			case v == nil:
				glanceNote(Say("正在读取本机用量…", "Reading local usage…"), pnMute)
			default:
				glanceQuota(v)
			}
			ui.Box().Style(s.Width(s.Fill), s.Height(1), s.Shrink(0), s.Background(pnRule))
			ui.Row().Style(s.Width(s.Fill), s.Height(GlanceFoot), s.Shrink(0), s.Padding(0, glancePad), s.Gap(16), s.Align(s.Center)).Children(func() {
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
	ui.Row().Style(s.Width(s.Fill), s.Height(GlanceEmpty), s.Shrink(0), s.Padding(0, glancePad), s.Align(s.Center)).Children(func() { pnText(text, 13, ink) })
}

func glanceQuota(v *Screen) {
	now := pnNow(v)
	accounts := glanceAccounts(pnAccounts(v), now)
	if len(accounts) == 0 {
		glanceNote(Say("一天内没有额度读数", "No quota readings within a day"), pnMute)
		return
	}
	ui.Column().Style(s.Width(s.Fill), s.Padding(glancePad), s.Gap(18)).Children(func() {
		for _, a := range accounts {
			glanceMoves.tableRow("account "+a.sub+a.id, func() { glanceAccount(a, whyOld(v, a), now) })
		}
	})
}

func glanceAccount(a pnAccount, why configText, now time.Time) {
	ui.Column().Style(s.Width(s.Fill), s.Gap(10)).Children(func() {
		glanceName(a)
		for _, row := range glanceRows(a.windows) {
			glanceRow(row, now)
		}
		glanceWhy(why)
	})
}

func glanceRow(row []Allowance, now time.Time) {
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

// whyOld is what keeps an account from a new reading.
func whyOld(v *Screen, a pnAccount) configText {
	if !a.old() {
		return configText{}
	}
	why := configText{text: Say("额度查询未开启", "Quota checks are off")}
	for _, state := range v.Quota {
		if !state.Enabled || state.Subscription != a.sub {
			continue
		}
		if why = (configText{warns: quotaFails(state)}); why.warns || state.Code == "relay_stale" {
			why.text = quotaMessage(state.Client, state.Code)
			return why
		}
	}
	return why
}

// glanceWhy says under the windows of an account what keeps it from a reading.
func glanceWhy(why configText) {
	if why.text == "" {
		return
	}
	ink := pnMute
	if why.warns {
		ink = pnWarn
	}
	pnText(why.text, 11.5, ink).Style(pnFit, s.AlignSelf(s.Start))
}

// ended reports a window that has started again since it was read, so that
// nobody knows what is left of it.
func (a Allowance) ended(now time.Time) bool {
	reset := !a.Reset.IsZero() && !a.Reset.After(now)
	return reset || now.Sub(a.AsOf) > time.Duration(a.Minutes)*time.Minute
}

// glanceAccounts keeps the accounts that still say something about now: they
// were read within a day, and one of their windows has not ended.
func glanceAccounts(accounts []pnAccount, now time.Time) []pnAccount {
	var out []pnAccount
	for _, a := range accounts {
		if now.Sub(a.newest()) > glanceFresh {
			continue
		}
		if slices.ContainsFunc(a.windows, func(w Allowance) bool { return !w.ended(now) }) {
			out = append(out, a)
		}
	}
	return out
}

// glanceRows gives each pool of an account a row of its own.
func glanceRows(windows []Allowance) [][]Allowance {
	var rows [][]Allowance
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
			pnBold(SubscriptionName(a.sub), 13.5, ink, false).Style(s.NoWrap(true), s.Shrink(0))
			pnText(a.name, 12.5, pnMute).Style(pnFit)
		})
	})
}

// glanceWindow is a window as the overview draws it, without the words: the
// clock says that a time is a reset, and the hourglass that it is the end.
func glanceWindow(a Allowance, now time.Time) {
	if a.ended(now) {
		glanceEnded(a, now)
		return
	}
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

// glanceEnded keeps the place of a window that nobody has read since its reset.
func glanceEnded(a Allowance, now time.Time) {
	none := 0.0
	a.Remaining, a.Stale = &none, true
	ui.Row().Style(s.Height(pnSmallSquare.width()), s.Gap(9)).Label(a.Length + " " + glanceReset()).Tooltip(pnAgo(a.AsOf, now)).Children(func() {
		pnSquare(glanceMoves, a, pnSmallSquare)
		ui.Column().Children(func() {
			ui.Row().Style(s.Height(14), s.Align(s.Center), s.Gap(6)).Children(func() {
				pnText(a.Length, pnSmallFigure.length, pnOld)
				pnPoolLogos(a)
			})
			ui.Row().Style(s.Height(pnSmallFigure.height), s.Align(s.Baseline)).Children(func() { pnDigitsText("—", pnSmallFigure.share, pnOld, s.Medium) })
		})
	})
	pnText(glanceReset(), 11.5, pnOld).Style(s.NoWrap(true))
}

func glanceReset() string { return Say("已重置", "has reset") }

func glanceToday(v *Screen) { glanceMoves.line("today", func() { glanceUsed(v) }) }

func glanceUsed(v *Screen) {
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
	pnText(Say("今天", "Today"), 12, pnMute)
	figure("token", pnFigureText(v.Total, pnTotal(v.Total.Token)), "").Label(Say("今天的 Token", "Tokens today"))
	more, why := pnUnpriced(v.Total)
	figure("price", pnMoney(v.Total.USD), more).Label(Say("今天的等价估值", "API value today")).Tooltip(why)
}

// glanceOpen leads to the main window. It stays out of pnFocus, which counts
// the elements of that window.
func glanceOpen(open func()) {
	ui.Row().Role(ui.RoleButton).Label(Say("打开 Tokenbit", "Open Tokenbit")).OnClick(open).Focusable().
		Style(s.Height(28), s.Padding(0, 6, 0, 10), s.Margin(0, -6, 0, 0), s.Gap(4), s.Align(s.Center), s.Radius(pnRadius), pnHover(pnCard)).
		Children(func() {
			pnText(Say("打开", "Open"), 12.5, pnSub)
			glyph("chevron-right", 13, pnIcon)
		})
}
