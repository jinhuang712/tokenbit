package pages

import (
	"fmt"
	"slices"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/tokenbit/src/index"
	"github.com/jinhuang712/tokenbit/src/meter"
	"github.com/jinhuang712/tokenbit/src/quota"
)

const (
	pnConfigRow    = 46
	pnConfigLogo   = 18
	pnConfigMiddle = 150 // the billing day, and whom a notice is about
	pnConfigHow    = 310
	pnConfigSwitch = 68
	pnConfigPress  = 38 // the part of a row that is pressed
	pnConfigInset  = 10 // around it, outside the columns
	pnSwitchWidth  = 38
	pnSwitchHeight = 20
	pnKnob         = 14
	pnKnobSlide    = 120 * time.Millisecond
)

var pnSwitchOff, pnSwitchOn, pnSwitchKnob = s.Hex("#3a4557"), s.Hex("#7389a9"), s.Hex("#8f9bae")

// pnConfig is the one page that changes something, and only what changes no
// figure. Everything else is recorded through the command line.
func pnConfig(v *Screen) {
	pnPage("config", func() {}, func() {
		configLine{
			height: pnBarHeight,
			name:   func() { configHead("card", Say("订阅", "Plan")) },
			middle: func() { configHead("calendar", Say("扣费日", "Billing day")) },
			how: func() {
				configHead("sync", Say("自动查询额度", "Automatic quota checks")).Style(s.Margin(0, -pnConfigSwitch, 0, 0))
			},
		}.draw()
		pnSpace(13)
		switches := QuotaSwitches(v)
		for _, one := range switches {
			quotaSwitchRow(v, one).draw()
		}
		if len(switches) == 0 {
			pnText(Say("本机暂未发现任何订阅", "No plan found on this computer yet"), 13.5, pnMute)
		}
		configSection("bell", Say("通知", "Notifications"), noticeRows(v))
		configSection("power", Say("启动", "Startup"), loginRows(v))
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
	height            float32
	name, middle, how func()
	on                func()
	press             func(body func()) // makes one thing to press of how and on
}

func (l configLine) draw() {
	ui.Row().Style(s.Width(s.Fill), s.Height(l.height), s.Shrink(0), s.Align(s.Center)).Children(func() {
		ui.Row().Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Align(s.Center)).Children(orNothing(l.name))
		ui.Row().Style(s.Width(pnConfigMiddle), s.Shrink(0), s.Justify(s.End)).Children(orNothing(l.middle))
		ui.Row().Style(s.Width(pnConfigHow+pnConfigSwitch), s.Shrink(1), s.Justify(s.End), s.Align(s.Center)).Children(func() {
			how := func() {
				ui.Row().Style(s.Shrink(1), s.MinWidth(0)).Children(orNothing(l.how))
				ui.Row().Style(s.Width(pnConfigSwitch), s.Shrink(0), s.Justify(s.End)).Children(orNothing(l.on))
			}
			if l.press == nil {
				how()
				return
			}
			l.press(how)
		})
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
	why         string // the row is here
	fresh       bool   // the owner has not met it before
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
	line := configLine{
		height: pnConfigRow,
		name: func() {
			r.mark()
			pnSpaceAside(11)
			name := pnBold(r.name, 14, pnInk, false)
			if r.why != "" {
				name.Tooltip(r.why)
			}
			if r.fresh {
				pnSpaceAside(9)
				pnSpot(pnSwitchOn, Say("新发现的订阅，尚未开启额度查询", "New, its quota check is off"))
			}
		},
		middle: r.middle.draw,
		how:    r.how.draw,
	}
	if r.flip == nil {
		line.on = func() { switchLook{track: pnTrack, knob: pnUnpicked}.draw(pnMoves.jump("switch "+r.name, 0)) }
	} else {
		r.press(&line)
	}
	line.draw()
}

// press makes a switch of the words beside it too, since they say what it is.
func (r configRow) press(line *configLine) {
	on := ui.NewSignal(r.on)
	var control ui.Element
	line.press = func(body func()) {
		control = ui.SwitchBase(on).Label(r.name).FocusRing(false)
		control.Style(
			s.Height(pnConfigPress), s.Shrink(1), s.Align(s.Center), s.Radius(pnRadius),
			s.Padding(0, pnConfigInset), s.Margin(0, -pnConfigInset, 0, 0), pnHover(pnCard),
		).Children(body)
		pnFocus.keep(control)
	}
	line.on = func() {
		ui.Dynamic(func() {
			at := float32(0)
			if on.Get() {
				at = 1
			}
			switchLook{track: pnSwitchOff, knob: pnSwitchKnob, ring: control.FocusVisible()}.draw(pnMoves.to("switch "+r.name, at, at).over(pnSoftTime))
		})
	}
	ui.Watch(on.Get, func(now, _ bool) {
		if now != r.on {
			r.flip()
		}
	})
}

type switchLook struct {
	track, knob s.Color // while it is off
	ring        bool    // the keyboard is on it
}

// draw sets the knob between the two ends of the switch.
func (l switchLook) draw(at *move) {
	ui.Box().Style(s.Width(pnSwitchWidth), s.Height(pnSwitchHeight), s.Shrink(0)).Draw(func(p *ui.Painter, r ui.Rect) {
		const in = (pnSwitchHeight - pnKnob) / 2
		on := at.now(p)
		x := r.X + in + on*(pnSwitchWidth-pnSwitchHeight)
		p.Fill(r, l.track.Mix(pnSwitchOn, on), pnRadius)
		p.Fill(ui.Rect{X: x, Y: r.Y + in, W: pnKnob, H: pnKnob}, l.knob.Mix(pnBright, on), 2.2)
		if l.ring {
			p.FocusRing(r, pnRadius)
		}
	})
}

// ---- the subscriptions ----

func quotaSwitchRow(v *Screen, one QuotaSwitch) configRow {
	row := configRow{
		mark: func() { brandTint(one.Sub, pnConfigLogo, pnInk) }, name: SubscriptionName(one.Sub), why: signsText(one.signs),
		middle: billingText(v, one.Sub), how: quotaHow(one, pnNow(v)), on: len(one.On) > 0,
		fresh: len(one.On) == 0 && slices.Contains(v.Fresh, one.Sub),
	}
	if row.on || len(one.offer) > 0 {
		row.flip = func() {
			for _, action := range one.Actions() {
				v.QuotaAction(action)
			}
		}
	}
	return row
}

// signsText says what a subscription was found by.
func signsText(signs []string) string {
	names := map[string]string{
		"recorded": Say("已手动登记", "your own record"), "quota_check": Say("已开启额度查询", "its quota check"),
		"quota_reading": Say("本机有额度数据", "quota readings"), "usage": Say("近期有用量", "recent usage"),
	}
	var why []string
	for _, sign := range signs {
		why = append(why, names[sign])
	}
	if len(why) == 0 {
		return ""
	}
	return Say("发现依据：", "Found by ") + strings.Join(why, Say("、", ", "))
}

func billingText(v *Screen, sub string) configText {
	day := v.Settings.BillingDays[sub]
	out := configText{text: fmt.Sprintf(Say("每月 %d 日", "Day %d"), day), tip: Say("每个账期从这一天开始", "A billing cycle starts on this day of the month")}
	if day == 0 {
		day = max(1, v.Settings.BillingDays["default"])
		out = configText{text: fmt.Sprintf(Say("默认 %d 日", "Day %d by default"), day), tip: Say("尚未登记扣费日\n可以将每月的扣费日告诉 Agent，由它登记", "No billing day is on record\nTell your agent which day you are charged, and it records the day")}
	}
	var own []string
	for key, day := range v.Settings.BillingDays {
		if account, ok := strings.CutPrefix(key, sub+":"); ok {
			own = append(own, fmt.Sprintf(Say("%s：每月 %d 日", "%s: day %d"), AccountName(account, v.Aliases), day))
		}
	}
	slices.Sort(own)
	out.tip = strings.Join(append([]string{out.tip}, own...), "\n")
	return out
}

// quotaHow names what a query reads with, or what keeps it from reading.
func quotaHow(one QuotaSwitch, now time.Time) configText {
	if len(one.On) == 0 {
		if len(one.offer) == 0 {
			return configText{text: one.blocked}
		}
		return configText{text: quotaWay(one.offer[0]), tip: quotaWayTip(one.offer[0])}
	}
	state := one.On[0]
	if i := slices.IndexFunc(one.On, quotaFails); i >= 0 {
		state = one.On[i]
	}
	out := configText{text: quotaWay(state.Source), tip: quotaTimes(state, now), warns: quotaFails(state)}
	switch {
	case out.warns, state.Code == "pending", state.Code == "relay_stale":
		out.text = quotaMessage(state.Client, state.Code)
	}
	switch state.Code {
	case "relay_missing":
		out.tip = joinLines(quotaWayTip(state.Source), out.tip)
	case "account_mismatch", "account_changed":
		out.tip = joinLines(Say("关闭后重新开启，即可查询当前登录的账号", "Turn it off and on again to check the account that is signed in now"), out.tip)
	case "credential_changed":
		out.tip = joinLines(Say("关闭后重新开启，即可使用新密钥，旧密钥的额度数据将被清除", "Turn it off and on again to use the new key, which clears the readings of the old one"), out.tip)
	}
	return out
}

// quotaFails reports a query that brings no reading. Local logs that are new
// enough stand in for one.
func quotaFails(state quota.State) bool {
	switch state.Code {
	case "ok", "local", "pending", "relay_stale":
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
		lines = append(lines, Say("上次读取 ", "Last read ")+pnStamp(read, now))
	}
	next := state.Next
	if state.RetryAt.After(next) {
		next = state.RetryAt
	}
	if next.After(now) {
		lines = append(lines, fmt.Sprintf(Say("下次查询 %s", "Next check %s"), pnStamp(next, now)))
	}
	return strings.Join(lines, "\n")
}

func joinLines(lines ...string) string {
	return strings.Join(slices.DeleteFunc(lines, func(line string) bool { return line == "" }), "\n")
}

// ---- the notices ----

func noticeRows(v *Screen) []configRow {
	row := func(icon, name string, middle, how configText, on bool, change func(*meter.Notices)) configRow {
		return configRow{
			mark: func() { glyph(icon, pnConfigLogo, pnIconLit) }, name: name, middle: middle, how: how, on: on,
			flip: func() { v.SaveNotices(change) },
		}
	}
	now := v.Settings.Notices()
	rows := []configRow{
		row("hourglass", Say("额度可能提前用完", "Quota at risk"), configText{text: Say("全部订阅", "All plans")}, configText{text: Say("预计在重置前用完时", "When it may run out before its reset")}, now.RunOut, func(n *meter.Notices) { n.RunOut = !now.RunOut }),
	}
	if slices.ContainsFunc(v.Found, func(f index.Found) bool { return f.Subscription == "chatgpt" }) { // no other has them
		rows = append(rows, row("cycle", Say("重置机会即将到期", "Quota reset expiring"), configText{text: "ChatGPT"}, configText{text: Say("到期前 24 小时", "24 hours before it expires"), tip: creditsTip(v)}, now.Credits, func(n *meter.Notices) { n.Credits = !now.Credits }))
	}
	return rows
}

// loginRows is the switch that has the app start with the computer.
func loginRows(v *Screen) []configRow {
	if v.SetAtLogin == nil {
		return nil
	}
	return []configRow{{
		mark: func() { glyph("menu-bar", pnConfigLogo, pnIconLit) }, name: Say("登录时自动启动", "Open at login"),
		how: configText{text: Say("仅显示在菜单栏", "Shows in the menu bar only")}, on: v.AtLogin,
		flip: func() { v.SetAtLogin(!v.AtLogin) },
	}}
}

// creditsTip tells how many chances to reset the quota are left.
func creditsTip(v *Screen) string {
	i := slices.IndexFunc(v.Quota, func(state quota.State) bool { return state.Client == "codex" && state.Enabled })
	if i < 0 {
		return Say("开启 ChatGPT 的自动查询后，才能获取剩余次数", "Turn on the checks of ChatGPT to learn how many resets are left")
	}
	inv := v.Quota[i].Inventory
	if inv == nil {
		return Say("Codex 尚未提供重置机会的信息", "Codex has not reported any resets yet")
	}
	left := Amount(int64(inv.Available), "次重置机会", "reset")
	tip := fmt.Sprintf(Say("剩余 %s", "%s left"), left)
	if !inv.Fresh(pnNow(v)) {
		tip = fmt.Sprintf(Say("截至 %s，剩余 %s", "Read %s: %s left"), pnStamp(inv.AsOf, pnNow(v)), left)
	}
	if len(inv.Expiries) > 0 {
		tip += "\n" + fmt.Sprintf(Say("最早一次将于 %s 到期", "The next one expires %s"), inv.Expiries[0].Local().Format(minuteLayout()))
	}
	return tip
}
