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
	pnPageLimit("config", pnConfigMax, func() {}, func() {
		switches := QuotaSwitches(v)
		head := configLine{
			height: pnBarHeight,
			name:   func() { configHead("card", Say("订阅", "Plan")) },
			how: func() {
				configHead("", Say("自动查询额度", "Automatic quota checks")).Style(s.Margin(0, -pnConfigSwitch, 0, 0))
			},
		}
		if len(switches) > 0 {
			head.middle = func() { configHead("", Say("扣费日", "Billing day")) }
		}
		head.draw()
		pnSpace(13)
		for _, one := range switches {
			quotaSwitchRow(v, one).draw()
			one.note(v).draw(SubscriptionName(one.Sub), v.QuotaAction)
		}
		if len(switches) == 0 {
			configEmpty(v)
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

// configHead names a section with its icon, or a column of one without.
func configHead(icon, name string) ui.Element {
	return ui.Row().Style(s.Align(s.Center), s.Gap(7), s.Shrink(0)).Children(func() {
		if icon != "" {
			glyph(icon, 15, pnIcon)
		}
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
	mark            func() // the logo, or nothing under a head that has an icon
	name            string
	why             string // the row is here
	fresh           bool   // the owner has not met it before
	middle, how     configText
	card            tipCard // how the tip of how looks, or nothing for a plain one
	on              bool
	turnOn, turnOff func() // nil when there is nothing to switch
}

type configText struct {
	lead      string // how the check stands, a little quieter before the text
	text, tip string
	warns     bool
}

func (c configText) draw() ui.Element {
	ink := pnSub
	if c.warns {
		ink = pnWarn
	}
	draw := func() ui.Element { return pnText(c.text, 13.5, ink).Style(s.NoWrap(true), s.FontFeatures(pnDigits)) }
	if c.lead == "" {
		return draw()
	}
	return ui.Row().Style(s.Align(s.Center), s.Gap(9), s.Shrink(0)).Children(func() {
		pnText(c.lead, 12, pnMute).Style(s.NoWrap(true))
		draw()
	})
}

// explain shows the tip by an element, on a card where there is one.
func (c configText) explain(el ui.Element, card tipCard) {
	if c.tip != "" {
		card.about = c.tip
		card.over(el, pnTipEnd)
	}
}

func (r configRow) draw() {
	line := configLine{
		height: pnConfigRow,
		name: func() {
			if r.mark == nil {
				pnSpaceAside(pnConfigLogo) // in line with the names of the plans
			} else {
				r.mark()
			}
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
		middle: func() { r.middle.explain(r.middle.draw(), tipCard{}) },
		how:    func() { r.how.draw() },
	}
	if r.turnOn == nil && r.turnOff == nil {
		line.how = func() { r.how.explain(r.how.draw(), r.card) }
		line.on = func() { switchLook{track: pnTrack, knob: pnUnpicked}.draw(pnMoves.jump("switch "+r.name, 0)) }
	} else {
		r.press(&line)
	}
	line.draw()
}

// press makes a switch of the words beside it too, since they say what it is.
// Their tip is that of the whole switch, also for the keyboard.
func (r configRow) press(line *configLine) {
	on := ui.NewSignal(r.on)
	var control ui.Element
	line.press = func(body func()) {
		control = ui.SwitchBase(on).Label(r.name).FocusRing(false)
		control.Style(
			s.Height(pnConfigPress), s.Shrink(1), s.Align(s.Center), s.Radius(pnRadius),
			s.Padding(0, pnConfigInset), s.Margin(0, -pnConfigInset, 0, 0),
			pnTouch(pnCard), s.Pressed(s.Background(pnRaise)), // on which a switch that is off still shows
		).Children(body)
		r.how.explain(pnFocus.keep(control), r.card)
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
	sent := r.on
	ui.Watch(on.Get, func(now, _ bool) {
		if now == sent {
			return
		}
		sent = now
		if now && r.turnOn != nil {
			r.turnOn()
		} else if !now && r.turnOff != nil {
			r.turnOff()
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
		middle: billingText(v, one.Sub), how: quotaHow(one, pnNow(v)), card: quotaCard(one, pnNow(v)), on: len(one.On) > 0,
		fresh: len(one.On) == 0 && slices.Contains(v.Fresh, one.Sub),
	}
	if !row.on && !row.how.warns && len(one.offer) > 0 {
		row.how.lead = Say("未开启", "Off")
	}
	if row.on || len(one.offer) > 0 {
		row.turnOn = func() { v.QuotaAction(one.TurnOnActions()...) }
		row.turnOff = func() { v.QuotaAction(one.TurnOffActions()...) }
	}
	return row
}

// signsText says what a subscription was found by.
func signsText(signs []string) string {
	names := map[string]string{
		"recorded": Say("已手动登记", "your own record"), "quota_check": Say("已开启额度查询", "its quota check"),
		"quota_reading": Say("本机有额度数据", "quota readings"), "usage": Say("近期有用量", "recent usage"),
		"adapter_discovery": Say("适配器已发现", "an adapter"),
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

// billingText names the day that a subscription is charged on, and in its tip
// the accounts that have a day on record.
func billingText(v *Screen, sub string) configText {
	bill := v.billing(sub, nil)
	out := configText{text: fmt.Sprintf(Say("每月 %d 日", "Day %d"), bill.day)}
	switch {
	case bill.basis == byRecord && !bill.month.IsZero():
		out.tip = Say("每月在这一天扣费", "You are charged on this day of the month") + "\n" +
			fmt.Sprintf(Say("OpenCode Go 官方的每月额度重置时间：%s", "The official monthly quota of OpenCode Go resets %s"), bill.month.Format(minuteLayout()))
	case bill.basis == byRecord:
		out.tip = Say("每个账期从这一天开始", "A billing cycle starts on this day of the month")
	case bill.basis == byOfficial:
		out.tip = officialText(bill.month)
	case bill.byAccount():
		out = configText{text: Say("按账号设置", "By account"), tip: Say("仅登记了各账号的扣费日", "Only accounts have a billing day on record")}
	case bill.basis == byDefault:
		out = configText{
			text: fmt.Sprintf(Say("默认 %d 日", "Day %d by default"), bill.day),
			tip:  Say("采用默认的扣费日，每个账期从这一天开始", "Uses the default billing day; a billing cycle starts on this day of the month"),
		}
	default:
		out = configText{
			text: fmt.Sprintf(Say("默认 %d 日", "Day %d by default"), 1),
			tip:  Say("尚未登记扣费日", "No billing day is on record") + "\n" + tellAgent(),
		}
	}
	names := v.accountNames(sub)
	for _, a := range v.accountBills(sub) {
		out.tip += "\n" + fmt.Sprintf(Say("%s：每月 %d 日", "%s: day %d"), names.of(a.account), a.day)
	}
	return out
}

// quotaHow names what a query reads with, or what keeps it from reading.
func quotaHow(one QuotaSwitch, now time.Time) configText {
	if len(one.On) == 0 {
		if len(one.offer) == 0 {
			return one.blockedText()
		}
		return one.offText()
	}
	state := one.telling()
	out := configText{text: quotaWay(state.Source), tip: quotaTimes(state, now), warns: quotaFails(state)}
	switch {
	case out.warns, state.Code == "pending", quotaWaits(state.Code):
		out.text = stateMessage(state)
	}
	if quotaExplains(state.Code) {
		out.tip = joinLines(quotaWayTip(state.Source), out.tip)
	}
	out.tip = joinLines(one.remedy(state), out.tip)
	return out
}

// telling is the query that the row speaks of: one that fails, if any does.
func (q QuotaSwitch) telling() quota.State {
	if i := slices.IndexFunc(q.On, quotaFails); i >= 0 {
		return q.On[i]
	}
	return q.On[0]
}

// quotaExplains reports a query whose tip says how it goes, since the owner can
// do something about that.
func quotaExplains(code string) bool { return code == "relay_missing" || code == "claude_cache_stale" }

// quotaRemedy is what turning a query off and on again does about its failure.
func quotaRemedy(code string) string {
	switch code {
	case "account_mismatch", "account_changed":
		return Say("关闭后重新开启，即可查询当前登录的账号", "Turn it off and on again to check the account that is signed in now")
	case "credential_changed":
		return Say("关闭后重新开启，即可使用新密钥，旧密钥的额度数据将被清除", "Turn it off and on again to use the new key, which clears the readings of the old one")
	}
	return ""
}

// quotaFails reports a query that brings no reading. Local logs that are new
// enough stand in for one.
func quotaFails(state quota.State) bool {
	switch state.Code {
	case "ok", "local", "pending":
		return false
	}
	return !quotaWaits(state.Code) && state.LocalAsOf.IsZero()
}

// quotaWaits reports a query that finds nothing new until Claude Code is used
// again, which is no failure.
func quotaWaits(code string) bool { return code == "relay_stale" || code == "claude_cache_stale" }

func quotaTimes(state quota.State, now time.Time) string {
	var lines []string
	read, next := quotaMoments(state, now)
	if !read.IsZero() {
		lines = append(lines, Say("上次读取 ", "Last read ")+pnStamp(read, now))
	}
	if !next.IsZero() {
		lines = append(lines, fmt.Sprintf(Say("下次查询 %s", "Next check %s"), pnStamp(next, now)))
	}
	return strings.Join(lines, "\n")
}

// quotaMoments are the last reading of a query and the next time it is made,
// each zero while there is none.
func quotaMoments(state quota.State, now time.Time) (read, next time.Time) {
	read, next = state.LastSuccess, state.Next
	if state.LocalAsOf.After(read) {
		read = state.LocalAsOf
	}
	if state.RetryAt.After(next) {
		next = state.RetryAt
	}
	if !next.After(now) {
		next = time.Time{}
	}
	return read, next
}

func joinLines(lines ...string) string {
	return strings.Join(slices.DeleteFunc(lines, func(line string) bool { return line == "" }), "\n")
}

// ---- the notices ----

func noticeRows(v *Screen) []configRow {
	row := func(name string, middle, how configText, on bool, enable, disable func(*meter.Notices)) configRow {
		return configRow{
			name: name, middle: middle, how: how, on: on,
			turnOn: func() { v.SaveNotices(enable) }, turnOff: func() { v.SaveNotices(disable) },
		}
	}
	now := v.Settings.Notices()
	rows := []configRow{
		row(Say("额度可能提前用完", "Quota at risk"), configText{text: Say("全部订阅", "All plans")}, configText{text: Say("预计在重置前用完时", "When it may run out before its reset")}, now.RunOut, func(n *meter.Notices) { n.RunOut = true }, func(n *meter.Notices) { n.RunOut = false }),
	}
	if slices.ContainsFunc(v.Found, func(f index.Found) bool { return f.Subscription == "chatgpt" }) { // no other has them
		rows = append(rows, row(Say("重置机会即将到期", "Quota reset expiring"), configText{text: "ChatGPT"}, configText{text: Say("到期前 24 小时", "24 hours before it expires"), tip: creditsTip(v)}, now.Credits, func(n *meter.Notices) { n.Credits = true }, func(n *meter.Notices) { n.Credits = false }))
	}
	return rows
}

// loginRows is the switch that has the app start with the computer.
func loginRows(v *Screen) []configRow {
	if v.SetAtLogin == nil {
		return nil
	}
	return []configRow{{
		name: Say("登录时自动启动", "Open at login"),
		how:  configText{text: Say("仅显示在菜单栏", "Shows in the menu bar only")}, on: v.AtLogin,
		turnOn: func() { v.SetAtLogin(true) }, turnOff: func() { v.SetAtLogin(false) },
	}}
}

// creditsTip tells how many chances to reset the quota are left.
func creditsTip(v *Screen) string {
	i := slices.IndexFunc(v.Quota, func(state quota.State) bool { return state.Asks("codex") && state.Enabled })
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
