package pages

import (
	"fmt"
	"slices"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/tokenbit/src/index"
	"github.com/jinhuang712/tokenbit/src/quota"
)

const (
	pnNoteHeight = 24
	pnNoteLift   = 7 // draws the line toward the row that it belongs to
	pnNoteText   = 12
)

// quotaNote is the line below a plan: what keeps its check from new readings, and
// where there is one, the press that has it go on. The other checks keep their current authorization.
type quotaNote struct {
	says  string
	name  string // of the press
	press []index.QuotaAction
}

// note says how the check of a plan gets on again, or nothing while it goes well.
func (q QuotaSwitch) note(v *Screen) quotaNote {
	if len(q.On) == 0 {
		return quotaNote{says: q.offNote(v)}
	}
	state, now := q.telling(), pnNow(v)
	switch {
	case quotaWaits(state.Code):
		return quotaNote{says: lastRead(state, now)}
	case !quotaFails(state):
		return quotaNote{}
	}
	note := q.recovery(v, state)
	if note.says == "" {
		note.says = joinWith(" · ", lastRead(state, now), nextTry(state, now))
	}
	return note
}

// recovery is what the owner can do about a check that fails, or nothing where
// only time helps.
func (q QuotaSwitch) recovery(v *Screen, state quota.State) quotaNote {
	switch {
	case state.Code == "account_mismatch" || state.Code == "account_changed":
		return q.newAccount(v, state)
	case state.Code == "credential_changed":
		note := quotaNote{says: Say("旧密钥的额度数据将被清除", "This clears the readings of the old key"), name: Say("使用新密钥", "Use new key")}
		return q.pressing(note, state, state.Source)
	case state.Code == "missing_key" && state.Adapter == "":
		return quotaNote{says: Say("设置该环境变量后，重新启动 Tokenbit", "Set the variable, then open Tokenbit again")}
	case state.Code == "duplicate_credential" || !state.OwnerMends():
		return quotaNote{}
	}
	if moved, ok := q.inPlaceOf(state.Source); ok && state.Asks("opencode") { // it keeps its logins elsewhere since an update
		says := fmt.Sprintf(Say("将改用「%s」，原有额度数据会保留", "This uses “%s” instead and keeps the old readings"), quotaWay(moved))
		return q.pressing(quotaNote{says: says, name: Say("授权并检查", "Approve and check")}, state, moved)
	}
	return q.pressing(quotaNote{says: againText(state.Source), name: Say("重新检查", "Check again")}, state, state.Source)
}

// newAccount has the account that is signed in now checked instead of the one
// before. That account is known once its tool has been used with it.
func (q QuotaSwitch) newAccount(v *Screen, state quota.State) quotaNote {
	source, known := q.inPlaceOf(state.Source)
	if !known {
		says := fmt.Sprintf(Say("请先用新账号使用一次 %s，再在此授权", "Use %s once with the new account, then approve it here"), pnClientName(state.Client))
		return q.pressing(quotaNote{says: says, name: Say("重新检查", "Check again")}, state, state.Source)
	}
	name := v.accountNames(q.Sub).known(source.Account)
	if name == "" {
		name = fmt.Sprintf(Say("最近使用 %s 的账号", "the account last used in %s"), pnClientName(source.Client))
	}
	says := fmt.Sprintf(Say("将改为查询%s，原账号的已有数据会保留", "This checks %s instead and keeps the old readings"), Say(spaced(name), name))
	return q.pressing(quotaNote{says: says, name: Say("授权此账号", "Approve account")}, state, source)
}

// remedy is quotaRemedy where that helps: while only the account before is known,
// the switch would allow the same one again.
func (q QuotaSwitch) remedy(state quota.State) string {
	if state.Code != "credential_changed" && slices.Contains(q.offer, state.Source) {
		return ""
	}
	return quotaRemedy(state.Code)
}

// spaced sets a name that begins with a letter off from the Chinese before it.
func spaced(name string) string {
	if name != "" && name[0] < 0x80 {
		return " " + name
	}
	return name
}

// known is the name of an account that the other pages name too, or nothing.
func (n accountLabels) known(account string) string {
	if n.aliases[account] == "" && !slices.Contains(n.ids, account) {
		return ""
	}
	return n.of(account)
}

// inPlaceOf is the login that is offered now where another one was allowed.
func (q QuotaSwitch) inPlaceOf(old quota.Source) (quota.Source, bool) {
	i := slices.IndexFunc(q.offer, func(one quota.Source) bool {
		login := one
		login.Account = old.Account
		return login == old && one != old
	})
	if i < 0 {
		return quota.Source{}, false
	}
	return q.offer[i], true
}

// againText says whom another try asks. A check that is turned on anew takes the
// key of OpenCode, or the login of an adapter, as it is then.
func againText(source quota.Source) string {
	switch {
	case source.Adapter != "":
		return Say("处理后可重新检查，若已更换账号，原有额度数据会被替换", "Fix this, then check again. Another account replaces the old readings")
	case source.Client == "opencode":
		return Say("处理后可重新检查，若已更换密钥，原有额度数据会被清除", "Fix this, then check again. A new key clears the old readings")
	case source.Client == "codex":
		return Say("处理后可重新检查，仍只查询原账号", "Fix this, then check again. It asks for the same account only")
	}
	return Say("处理后可重新检查，将查询当前登录的账号", "Fix this, then check again. It asks for whoever is signed in")
}

// pressing gives a note its press. Where one press would do more than the note
// says, the switch is left to do it.
func (q QuotaSwitch) pressing(note quotaNote, state quota.State, source quota.Source) quotaNote {
	if note.press = q.renew(state, source); note.press == nil {
		return quotaNote{says: quotaRemedy(state.Code)}
	}
	return note
}

// renew asks the runner to replace only the failed check that was shown.
func (q QuotaSwitch) renew(state quota.State, source quota.Source) []index.QuotaAction {
	if !q.allows(source) {
		return nil
	}
	for _, other := range q.On {
		if other.Source != state.Source && source.Conflicts(other.Source) {
			return nil
		}
	}
	retry := q.turnOn(source)
	retry.ReplaceID = state.ID()
	return []index.QuotaAction{retry}
}

// allows reports a source that can be turned on now. An adapter has to offer it.
func (q QuotaSwitch) allows(source quota.Source) bool {
	return source.Adapter == "" || slices.ContainsFunc(q.adapters, func(o index.QuotaOfferView) bool { return o.Available && o.Source() == source })
}

// offNote says what comes with turning on a check that went off by itself, or how
// one gets its first login.
func (q QuotaSwitch) offNote(v *Screen) string {
	i := slices.IndexFunc(v.Quota, func(state quota.State) bool { return state.Subscription == q.Sub && state.Stopped() })
	switch {
	case i >= 0 && v.Quota[i].Code == quota.AdapterReplaced:
		return Say("确认新的适配器可信后，再重新开启", "Turn it on again once you trust the new adapter")
	case i >= 0:
		return Say("重新开启后将查询当前账号，原账号的额度数据会被替换", "Turning it on checks the account in use now and replaces the old readings")
	case len(q.offer) > 0 || external(q.Sub):
		return ""
	}
	client, _ := quotaClient(v.Catalog.OrBuiltin(), q.Sub)
	if usable, _ := usableProfiles(v.Profiles, client); client != "codex" || len(usable) == 0 {
		return ""
	}
	return Say("登录并使用一次 Codex 后，即可开启查询", "Sign in to Codex and use it once to turn this on")
}

func lastRead(state quota.State, now time.Time) string {
	read, _ := quotaMoments(state, now)
	if read.IsZero() {
		return ""
	}
	return Say("上次读取 ", "Last read ") + pnStamp(read, now)
}

func nextTry(state quota.State, now time.Time) string {
	_, next := quotaMoments(state, now)
	if next.IsZero() {
		return ""
	}
	return fmt.Sprintf(Say("%s 自动重试", "Next try %s"), pnStamp(next, now))
}

func joinWith(between string, parts ...string) string {
	return strings.Join(slices.DeleteFunc(parts, func(part string) bool { return part == "" }), between)
}

// draw puts the note below its row, in line with the end of the switch.
func (n quotaNote) draw(plan string, act func(...index.QuotaAction)) {
	if n.says == "" {
		pnFocus.skip()
		return
	}
	ui.Row().Style(s.Width(s.Fill), s.Height(pnNoteHeight), s.Shrink(0), s.Margin(-pnNoteLift, 0, pnNoteLift, 0), s.Align(s.Center), s.Justify(s.End), s.Gap(12)).Children(func() {
		pnText(n.says, pnNoteText, pnMute).Style(pnFit, s.FontFeatures(pnDigits))
		if len(n.press) == 0 {
			pnFocus.skip()
			return
		}
		n.drawPress(plan, act)
	})
}

// drawPress takes one press until the next figures. The keyboard goes back to the
// switch above it then, since the button may be gone.
func (n quotaNote) drawPress(plan string, act func(...index.QuotaAction)) {
	button, sent := ui.Row().Label(plan+Say("：", ": ")+n.name), false
	noteButton(button, func() {
		if sent {
			return
		}
		sent = true
		if button.FocusVisible() {
			pnFocus.at, pnFocus.passed = pnFocus.at-1, true
		}
		act(n.press...)
	}, func() { pnText(n.name, pnNoteText, pnInk).Style(s.NoWrap(true)) })
}

// noteButton is a small button beside a line of text.
func noteButton(button ui.Element, tap, body func()) {
	pnTap(button, tap).Style(s.Height(pnNoteHeight), s.Shrink(0), s.Padding(0, 10), s.Align(s.Center), s.Radius(pnRadius), pnTouchOn(pnCard)).Children(body)
}
