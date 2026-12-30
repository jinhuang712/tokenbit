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
	glanceWide  = GlanceWidth - 2*glancePad
	glanceMost  = 700 // the height of the quotas, which scroll beyond it
	glanceApart = 25  // between two accounts, with a line in the middle
	glanceGap   = 13  // between the parts of one
	glanceName  = 18
	glanceWhy   = 15
	GlanceFoot  = 46 // the line at the foot, with today
	glanceLogo  = 17
	GlanceEmpty = 64             // the height without any quota
	glanceFresh = 24 * time.Hour // an account that was not read for longer is left out
)

var glancePage glancePanel

// glancePanel is what stays of the panel while new figures make it anew.
type glancePanel struct {
	standing
	window  *ui.Context
	scroll  *ui.ScrollState // how far the quotas are scrolled
	focused string          // what has the keyboard focus, by name
	goes    string          // and what had it before the panel is made anew
}

// enter is before the panel is made anew, which takes the focus. One that opens
// starts at the top and without a focus.
func (p *glancePanel) enter() {
	if c := ui.Current(); p.window != c {
		p.window, p.scroll, p.focused = c, ui.NewScrollState(), ""
	}
	p.goes = p.focused
}

// keep gives the focus back to the element of that name. MyGo gives it to the
// one at the same place, where another account may stand by now.
func (p *glancePanel) keep(name string, el ui.Element) ui.Element {
	if p.goes == name {
		el.AutoFocus(ui.FocusOptions{PreventScroll: true})
	}
	return el.OnFocus(func(on bool) {
		if on {
			p.focused = name
		} else if p.focused == name {
			p.focused = ""
		}
	})
}

// GlancePanel draws the panel, anew with each screen. The accounts stand in the
// user's order, and can be dragged into another one.
func GlancePanel(view *ui.Signal[*Screen], trouble func() string, open func(), order *AccountOrder) {
	GlancePanelWith(view, trouble, GlanceWays{Open: open}, order)
}

// GlancePanelWith is GlancePanel with rows that lead to what they are about.
func GlancePanelWith(view *ui.Signal[*Screen], trouble func() string, ways GlanceWays, order *AccountOrder) {
	type shown struct {
		view    *Screen
		trouble string
		order   *accountOrderState
	}
	b := newAccountBoard(order)
	showHeld(b, func() shown { return shown{view.Get(), trouble(), order.snapshot()} }, func(now shown) {
		b.show(now.order)
		glanceWith(now.view, now.trouble, ways, b)
	})
}

// Glance draws the panel. Without a screen it says that there is none yet.
func Glance(v *Screen, trouble string, open func()) { glance(v, trouble, open, nil) }

func glance(v *Screen, trouble string, open func(), b *accountBoard) {
	glanceWith(v, trouble, GlanceWays{Open: open}, b)
}

func glanceWith(v *Screen, trouble string, ways GlanceWays, b *accountBoard) {
	pnInit()
	if v != nil {
		UseCatalog(v.Catalog)
	}
	glanceMoves.turn("glance")
	glancePage.enter()
	glancePage.next(ui.Themed(pnTheme())).Style(s.Width(GlanceWidth), s.MaxHeight(s.Fill)).Children(func() {
		ui.Column().Style(s.Width(GlanceWidth), s.MaxHeight(s.Fill), s.Background(pnBase)).Children(func() {
			switch {
			case trouble != "":
				glanceNote(trouble, pnWarn)
			case v == nil:
				glanceNote(Say("正在读取本机用量…", "Reading local usage…"), pnMute)
			default:
				glanceQuota(v, ways, b)
			}
			glanceRule()
			ui.Row().Style(s.Width(s.Fill), s.Height(GlanceFoot), s.Shrink(0), s.Padding(0, glancePad), s.Gap(16), s.Align(s.Center)).Children(func() {
				if v != nil {
					glanceToday(v)
				}
				ui.Spacer()
				glanceOpen(ways.Open)
			})
		})
	})
}

func glanceNote(text string, ink s.Color) {
	ui.Row().Style(s.Width(s.Fill), s.Height(GlanceEmpty), s.Shrink(0), s.Padding(0, glancePad), s.Align(s.Center)).Children(func() { pnText(text, 13, ink) })
}

func glanceQuota(v *Screen, ways GlanceWays, b *accountBoard) {
	now := pnNow(v)
	accounts := glanceAccounts(b.accounts(v), now)
	if len(accounts) == 0 {
		glanceNote(Say("24 小时内没有额度数据", "No quota readings within a day"), pnMute)
		return
	}
	place := glancePage.scroll
	view := ui.ScrollView().TrackScroll(place).Style(s.Width(s.Fill), s.MaxHeight(glanceMost))
	b.within(scrollView{view, place})
	view.Children(func() {
		b.offerReset(ui.Column().Style(s.Width(s.Fill), s.Shrink(0), s.Padding(glancePad))).Children(func() {
			glanceMoves.table("accounts", func(rows *tableRows) {
				glanceList{view: v, board: b, lead: ways.Lead, now: now}.draw(glanceStands(v, accounts), rows)
			})
		})
	})
}

// glanceReach is the margin around the accounts.
var glanceReach = accountReach{top: glancePad, side: glancePad, foot: glancePad, card: glanceLitY, ruled: true}

// glanceStands is where each account stands in the panel.
func glanceStands(v *Screen, accounts []pnAccount) []accountStand {
	out := make([]accountStand, len(accounts))
	y := float32(0)
	for i, a := range accounts {
		above := float32(0)
		if i > 0 {
			above = glanceApart
		}
		y += above
		out[i] = accountStand{pnAccount: a, above: above, y: y, height: a.glanceHeight(whyOld(v, a))}
		y += out[i].height
	}
	return out
}

func glanceAccount(a pnAccount, why configText, way *glanceWay) {
	ui.Column().Style(s.Width(s.Fill), s.Gap(glanceGap)).Children(func() {
		glanceHead(a, way.list.now).Style(way.grab)
		for _, w := range a.windows {
			glanceMoves.line(w.name(), func() { a.glanceWindow(w, way) })
		}
		for _, r := range a.readings {
			glanceMoves.line(r.limit.name(), func() { glanceReadingRow(r, way) })
		}
		glanceReason(why)
	})
}

// glanceHeight is how tall glanceAccount is, which tells where the next one
// stands.
func (a pnAccount) glanceHeight(why configText) float32 {
	tall := float32(glanceName)
	for _, w := range a.windows {
		tall += glanceGap + glanceTall(w)
	}
	tall += float32(len(a.readings)) * (glanceGap + pnSmallSquare.width())
	if why.text != "" {
		tall += glanceGap + glanceWhy
	}
	return tall
}

func glanceRule() {
	ui.Box().Style(s.Width(s.Fill), s.Height(1), s.Shrink(0), s.Background(pnRule))
}

// whyOld is what keeps an account from a new reading.
func whyOld(v *Screen, a pnAccount) configText {
	if !a.old() {
		return configText{}
	}
	why := whyOff(v, a.sub)
	for _, state := range v.Quota {
		if !state.Enabled || state.Subscription != a.sub {
			continue
		}
		if why = (configText{warns: quotaFails(state)}); why.warns || quotaWaits(state.Code) {
			why.text = stateMessage(state)
			return why
		}
	}
	if blocked := neverRead(v, a.sub); external(a.sub) && blocked != "" {
		why.text = blocked
	}
	return why
}

// whyOff is why nobody is asked for a subscription.
func whyOff(v *Screen, sub string) configText {
	if stopped := stoppedText(v.Quota, sub); stopped != "" {
		return configText{text: stopped, warns: true}
	}
	return configText{text: Say("未开启额度查询", "Quota checks are off")}
}

// glanceReason says under the windows of an account what keeps it from a reading.
func glanceReason(why configText) {
	if why.text == "" {
		return
	}
	ink := pnMute
	if why.warns {
		ink = pnWarn
	}
	ui.Row().Style(s.Width(s.Fill), s.Height(glanceWhy), s.Align(s.Center)).Children(func() { pnText(why.text, 11.5, ink).Style(pnFit) })
}

// glanceAccounts keeps the accounts that still say something about now: they
// were read within a day, and something of them has not ended.
func glanceAccounts(accounts []pnAccount, now time.Time) []pnAccount {
	var out []pnAccount
	for _, a := range accounts {
		if now.Sub(a.newest()) > glanceFresh {
			continue
		}
		if slices.ContainsFunc(a.limits(), func(w Allowance) bool { return !w.Ended }) {
			out = append(out, a)
		}
	}
	return out
}

func glanceHead(a pnAccount, now time.Time) ui.Element {
	ink, dim := pnInk, float32(1)
	if a.old() {
		ink, dim = pnSub, .55
	}
	return ui.Row().Style(s.Width(s.Fill), s.Height(glanceName), s.Align(s.Center), s.Gap(9)).Children(func() {
		brandTint(readingLogo(a.client, a.sub), glanceLogo, pnInk).Style(s.Opacity(dim))
		ui.Row().Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Align(s.Center), s.Gap(5)).Children(func() {
			pnBold(SubscriptionName(a.sub), 13.5, ink, false).Style(s.NoWrap(true), s.Shrink(0))
			pnText(a.name, 12.5, pnMute).Style(pnFit)
			if a.old() {
				pnText(pnAgo(a.newest(), now), 12, pnOld).Style(s.NoWrap(true), s.Shrink(0))
			}
		})
	})
}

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
	figure("token", pnFigureText(v.Total, pnTotal(v.Total.Token)), "").Label(Say("今日 Token", "Tokens today"))
	more, why := pnUnpriced(v.Total)
	figure("price", pnMoney(v.Total.USD), more).Label(Say("今日等价估值", "API value today")).Tooltip(why)
}

// glanceOpen leads to the main window. It stays out of pnFocus, which counts
// the elements of that window.
func glanceOpen(open func()) {
	row := ui.Row().Role(ui.RoleButton).Label(Say("打开 Tokenbit", "Open Tokenbit")).OnClick(open).Focusable()
	glancePage.keep("open", row).
		Style(s.Height(28), s.Padding(0, 6, 0, 10), s.Margin(0, -6, 0, 0), s.Gap(4), s.Align(s.Center), s.Radius(pnRadius), pnTouch(pnCard)).
		Children(func() {
			pnText(Say("打开", "Open"), 12.5, pnSub)
			glyph("chevron-right", 13, pnIcon)
		})
}
