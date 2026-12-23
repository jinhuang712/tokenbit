package main

import (
	"fmt"
	"slices"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/tokenbit/internal/meter"
	"github.com/jinhuang712/tokenbit/internal/quota"
)

const (
	pnConfigRow    = 46
	pnConfigLogo   = 18
	pnConfigMiddle = 150 // the billing day, and whom a notice is about
	pnConfigHow    = 330
	pnConfigSwitch = 60
	pnSwitchWidth  = 30
	pnSwitchHeight = 16
	pnKnob         = 12
	pnKnobSlide    = 120 * time.Millisecond
)

var pnSwitchOn, pnSwitchOffKnob = s.Hex("#56677f"), s.Hex("#66748a")

// pnConfig is the one page that changes something, and only what changes no
// figure. Everything else is recorded through the command line.
func pnConfig(v *screen) {
	pnPage("config", func() {}, func() {
		configLine{
			height: pnBarHeight,
			name:   func() { configHead("card", say("订阅", "Plan")) },
			middle: func() { configHead("calendar", say("账单日", "Billing day")) },
			how: func() {
				configHead("sync", say("自动查询额度", "Automatic quota checks")).Style(s.Margin(0, -pnConfigSwitch, 0, 0))
			},
		}.draw()
		pnSpace(13)
		for _, one := range quotaSwitches(v) {
			quotaSwitchRow(v, one).draw()
		}
		configSection("bell", say("通知", "Notifications"), noticeRows(v))
		configSection("power", say("启动", "Startup"), loginRows(v))
		if v.Broken != "" {
			pnSpace(30)
			ui.Row().Style(s.Align(s.Center), s.Gap(7)).Children(func() {
				glyph("info", 14, pnWarn)
				pnText(v.Broken, 12, pnWarn)
			})
		}
	})
}

func configSection(icon, name string, rows []configRow) {
	if len(rows) == 0 {
		return
	}
	pnSpace(37)
	configLine{height: 18, name: func() { configHead(icon, name) }}.draw()
	pnSpace(10)
	for _, row := range rows {
		row.draw()
	}
}

func configHead(icon, name string) ui.Element {
	return ui.Row().Style(s.Align(s.Center), s.Gap(7), s.Shrink(0)).Children(func() {
		glyph(icon, 15, pnIcon)
		pnText(name, 12, pnMute)
	})
}

// configLine holds the columns of the page, for the heads and the rows.
type configLine struct {
	height                float32
	name, middle, how, on func()
}

func (l configLine) draw() {
	ui.Row().Style(s.Width(s.Fill), s.Height(l.height), s.Shrink(0), s.Align(s.Center)).Children(func() {
		ui.Row().Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Align(s.Center)).Children(orNothing(l.name))
		ui.Row().Style(s.Width(pnConfigMiddle), s.Shrink(0), s.Justify(s.End)).Children(orNothing(l.middle))
		ui.Row().Style(s.Width(pnConfigHow), s.Shrink(1), s.Justify(s.End)).Children(orNothing(l.how))
		ui.Row().Style(s.Width(pnConfigSwitch), s.Shrink(0), s.Justify(s.End)).Children(orNothing(l.on))
	})
}

func orNothing(body func()) func() {
	if body == nil {
		return func() {}
	}
	return body
}

// configRow is one thing that can be switched on and off.
type configRow struct {
	mark        func() // the logo or the icon
	name        string
	middle, how configText
	on          bool
	flip        func() // nil when there is nothing to switch
}

type configText struct {
	text, tip string
	warns     bool
}

func (c configText) draw() {
	ink := pnSub
	if c.warns {
		ink = pnWarn
	}
	el := pnText(c.text, 13.5, ink).Style(s.NoWrap(true), s.FontFeatures(pnDigits))
	if c.tip != "" {
		el.Tooltip(c.tip)
	}
}

func (r configRow) draw() {
	configLine{
		height: pnConfigRow,
		name: func() {
			r.mark()
			pnSpaceAside(11)
			pnBold(r.name, 14, pnInk, false)
		},
		middle: r.middle.draw,
		how:    r.how.draw,
		on:     r.control,
	}.draw()
}

func (r configRow) control() {
	if r.flip == nil {
		switchLook{off: pnUnpicked}.draw(pnMoves.jump("switch "+r.name, 0))
		return
	}
	on := ui.NewSignal(r.on)
	control := ui.SwitchBase(on).Label(r.name).FocusRing(false).Style(s.Height(pnConfigRow), s.Width(pnConfigSwitch), s.Justify(s.End), s.Align(s.Center))
	control.Children(func() {
		ui.Dynamic(func() {
			at := float32(0)
			if on.Get() {
				at = 1
			}
			switchLook{off: pnSwitchOffKnob, ring: control.FocusVisible()}.draw(pnMoves.to("switch "+r.name, at, at).over(pnSoftTime))
		})
	})
	pnFocus.keep(control)
	ui.Watch(on.Get, func(now, _ bool) {
		if now != r.on {
			r.flip()
		}
	})
}

type switchLook struct {
	off  s.Color // of the knob while it is off
	ring bool    // the keyboard is on it
}

// draw sets the knob between the two ends of the switch.
func (l switchLook) draw(at *move) {
	ui.Box().Style(s.Width(pnSwitchWidth), s.Height(pnSwitchHeight), s.Shrink(0)).Draw(func(p *ui.Painter, r ui.Rect) {
		const in = (pnSwitchHeight - pnKnob) / 2
		on := at.now(p)
		x := r.X + in + on*(pnSwitchWidth-pnSwitchHeight)
		p.Fill(r, pnOff.Mix(pnSwitchOn, on), pnRadius)
		p.Fill(ui.Rect{X: x, Y: r.Y + in, W: pnKnob, H: pnKnob}, l.off.Mix(pnBright, on), 1.8)
		if l.ring {
			p.FocusRing(r, pnRadius)
		}
	})
}

// ---- the subscriptions ----

func quotaSwitchRow(v *screen, one quotaSwitch) configRow {
	row := configRow{
		mark: func() { brandTint(one.sub, pnConfigLogo, pnInk) }, name: subName(one.sub),
		middle: billingText(v, one.sub), how: quotaHow(one, pnNow(v)), on: len(one.on) > 0,
	}
	if row.on || len(one.offer) > 0 {
		row.flip = func() {
			for _, action := range one.actions() {
				v.quotaAction(action)
			}
		}
	}
	return row
}

func billingText(v *screen, sub string) configText {
	day := v.Settings.BillingDays[sub]
	out := configText{text: fmt.Sprintf(say("每月 %d 日", "Day %d"), day), tip: say("账期从这一天开始", "A billing cycle starts on this day of the month")}
	if day == 0 {
		day = max(1, v.Settings.BillingDays["default"])
		out = configText{text: fmt.Sprintf(say("默认 %d 日", "Day %d by default"), day), tip: say("还没有登记账单日\n告诉 Agent 哪天扣款，由它登记", "No billing day is on record\nTell your agent which day you are charged, and it records the day")}
	}
	var own []string
	for key, day := range v.Settings.BillingDays {
		if account, ok := strings.CutPrefix(key, sub+":"); ok {
			own = append(own, fmt.Sprintf(say("%s：每月 %d 日", "%s: day %d"), accountName(account, v.Aliases), day))
		}
	}
	slices.Sort(own)
	out.tip = strings.Join(append([]string{out.tip}, own...), "\n")
	return out
}

// quotaHow names what a query reads with, or what keeps it from reading.
func quotaHow(one quotaSwitch, now time.Time) configText {
	if len(one.on) == 0 {
		if len(one.offer) == 0 {
			return configText{text: one.blocked}
		}
		return configText{text: quotaWay(one.offer[0]), tip: quotaWayTip(one.offer[0])}
	}
	state := one.on[0]
	if i := slices.IndexFunc(one.on, quotaFails); i >= 0 {
		state = one.on[i]
	}
	out := configText{text: quotaWay(state.Source), tip: quotaTimes(state, now), warns: quotaFails(state)}
	switch {
	case out.warns:
		out.text = quotaMessage(state.Code)
	case state.Code == "pending", state.Code == "relay_missing":
		out.text = quotaMessage(state.Code)
	}
	switch state.Code {
	case "account_mismatch", "account_changed":
		out.tip = joinLines(say("关掉再打开，就改查现在登录的账号", "Turn it off and on again to check the account that is signed in now"), out.tip)
	case "credential_changed":
		out.tip = joinLines(say("关掉再打开，就改用新的密钥，旧密钥的读数会清掉", "Turn it off and on again to use the new key, which clears the readings of the old one"), out.tip)
	}
	return out
}

// quotaFails reports a query that brings no reading. Local logs that are new
// enough stand in for one.
func quotaFails(state quota.State) bool {
	switch state.Code {
	case "ok", "local", "pending", "relay_missing":
		return false
	}
	return state.LocalAsOf.IsZero()
}

func quotaTimes(state quota.State, now time.Time) string {
	var lines []string
	read := state.LastSuccess
	if state.LocalAsOf.After(read) {
		read = state.LocalAsOf
	}
	if !read.IsZero() {
		lines = append(lines, say("上次读到 ", "Last read ")+pnStamp(read, now))
	}
	next := state.Next
	if state.RetryAt.After(next) {
		next = state.RetryAt
	}
	if next.After(now) {
		lines = append(lines, fmt.Sprintf(say("%s 再查", "Next check %s"), pnStamp(next, now)))
	}
	return strings.Join(lines, "\n")
}

func joinLines(lines ...string) string {
	return strings.Join(slices.DeleteFunc(lines, func(line string) bool { return line == "" }), "\n")
}

// ---- the notices ----

func noticeRows(v *screen) []configRow {
	row := func(icon, name string, middle, how configText, on bool, change func(*meter.Notices)) configRow {
		return configRow{
			mark: func() { glyph(icon, pnConfigLogo, pnIconLit) }, name: name, middle: middle, how: how, on: on,
			flip: func() { v.saveNotices(change) },
		}
	}
	now := v.Settings.Notices()
	return []configRow{
		row("hourglass", say("额度可能提前用完", "Quota at risk"), configText{text: say("全部订阅", "All plans")}, configText{text: say("预计在重置前耗尽时", "When it may run out before its reset")}, now.RunOut, func(n *meter.Notices) { n.RunOut = !now.RunOut }),
		row("cycle", say("重置机会快到期", "Quota reset expiring"), configText{text: "ChatGPT"}, configText{text: say("到期前 24 小时", "24 hours before it expires"), tip: creditsTip(v)}, now.Credits, func(n *meter.Notices) { n.Credits = !now.Credits }),
	}
}

// loginRows is the switch that has the app start with the computer.
func loginRows(v *screen) []configRow {
	if v.setAtLogin == nil {
		return nil
	}
	return []configRow{{
		mark: func() { glyph("menu-bar", pnConfigLogo, pnIconLit) }, name: say("登录时自动启动", "Open at login"),
		how: configText{text: say("只出现在菜单栏", "Shows in the menu bar only")}, on: v.AtLogin,
		flip: func() { v.setAtLogin(!v.AtLogin) },
	}}
}

// creditsTip tells how many chances to reset the quota are left.
func creditsTip(v *screen) string {
	i := slices.IndexFunc(v.Quota, func(state quota.State) bool { return state.Client == "codex" && state.Enabled })
	if i < 0 {
		return say("先打开 ChatGPT 的自动查询，才知道有几次机会", "Turn on the checks of ChatGPT to learn how many resets are left")
	}
	inv := v.Quota[i].Inventory
	if inv == nil {
		return say("Codex 还没有报告重置机会", "Codex has not reported any resets yet")
	}
	left := amount(int64(inv.Available), "次重置机会", "reset")
	tip := fmt.Sprintf(say("还有 %s", "%s left"), left)
	if !inv.Fresh(pnNow(v)) {
		tip = fmt.Sprintf(say("%s 读到 %s", "Read %s: %s left"), pnStamp(inv.AsOf, pnNow(v)), left)
	}
	if len(inv.Expiries) > 0 {
		tip += "\n" + fmt.Sprintf(say("最近一次 %s 到期", "The next one expires %s"), inv.Expiries[0].Local().Format(minuteLayout()))
	}
	return tip
}
