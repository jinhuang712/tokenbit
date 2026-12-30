package pages

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/tokenbit/src/index"
	"github.com/jinhuang712/tokenbit/src/quota"
)

func codexCheck(profile, account string) quota.Source {
	return quota.Source{Client: "codex", Profile: profile, Subscription: "chatgpt", Account: account}
}

func goCheck(account string) quota.Source {
	return quota.Source{Client: "opencode", Profile: "q", Subscription: "opencode-go", Account: account}
}

// failing is a check that is on and brings no reading.
func failing(source quota.Source, code string) quota.State {
	return quota.State{Source: source, Enabled: true, Code: code, LastSuccess: overviewNow.Add(-time.Hour), Next: overviewNow.Add(4 * time.Minute)}
}

func retryOf(old quota.Source, act index.QuotaAction) index.QuotaAction {
	act.ReplaceID = old.ID()
	return act
}

func turnsOff(source quota.Source) index.QuotaAction { return index.QuotaAction{Source: source} }
func turnsOn(source quota.Source) index.QuotaAction {
	return index.QuotaAction{Source: source, Enable: true}
}

func TestTheNoteOfACheckSaysHowItGoesOn(t *testing.T) {
	first, second, third := codexCheck("p", codexAccount), codexCheck("p", codexOther), codexCheck("work", "c1b2c3d4e5f6a7b8c9d0e1f2")
	claude := quota.Source{Client: "claude", Profile: "p", Subscription: "claude", Account: "claude-p"}
	login, active := goCheck(quota.OpenCodeLogin), goCheck(quota.OpenCodeActive)
	key := quota.Source{Client: "opencode", Profile: "q", Subscription: "opencode-go", Account: "go-default", KeyEnv: goKeyEnv}
	ok := func(source quota.Source) quota.State { return quota.State{Source: source, Enabled: true, Code: "ok"} }
	for name, c := range map[string]struct {
		on    []quota.State
		offer []quota.Source
		says  string
		press []index.QuotaAction
	}{
		"one that goes well":              {on: []quota.State{ok(first)}},
		"one that reads for the first":    {on: []quota.State{{Source: first, Enabled: true, Code: "pending"}}},
		"local logs stand in":             {on: []quota.State{{Source: first, Enabled: true, Code: "timeout", LocalAsOf: overviewNow}}},
		"one that waits":                  {on: []quota.State{failing(claude, "relay_stale")}, says: "上次读取 15:15"},
		"only time helps":                 {on: []quota.State{failing(first, "rate_limited")}, says: "上次读取 15:15 · 16:19 自动重试"},
		"a part of a reading":             {on: []quota.State{failing(first, "partial_response")}, says: "上次读取 15:15 · 16:19 自动重试"},
		"another account":                 {on: []quota.State{failing(first, "account_mismatch")}, offer: []quota.Source{second}, says: "将改为查询最近使用 Codex 的账号，原账号的已有数据会保留", press: []index.QuotaAction{retryOf(first, turnsOn(second))}},
		"another account beside a third":  {on: []quota.State{ok(third), failing(first, "account_changed")}, offer: []quota.Source{second, third}, says: "将改为查询最近使用 Codex 的账号，原账号的已有数据会保留", press: []index.QuotaAction{retryOf(first, turnsOn(second))}},
		"an account that nobody saw yet":  {on: []quota.State{failing(first, "account_mismatch")}, offer: []quota.Source{first}, says: "请先用新账号使用一次 Codex，再在此授权", press: []index.QuotaAction{retryOf(first, turnsOn(first))}},
		"an account that is on elsewhere": {on: []quota.State{failing(first, "account_mismatch"), ok(codexCheck("work", codexOther))}, offer: []quota.Source{second}, says: "关闭后重新开启，即可查询当前登录的账号"},
		"a login of Codex that expired":   {on: []quota.State{failing(first, "unauthorized")}, offer: []quota.Source{second}, says: "处理后可重新检查，仍只查询原账号", press: []index.QuotaAction{retryOf(first, turnsOn(first))}},
		"a login of Claude that expired":  {on: []quota.State{failing(claude, "auth_unavailable")}, says: "处理后可重新检查，将查询当前登录的账号", press: []index.QuotaAction{retryOf(claude, turnsOn(claude))}},
		"a new key":                       {on: []quota.State{failing(login, "credential_changed")}, says: "旧密钥的额度数据将被清除", press: []index.QuotaAction{retryOf(login, turnsOn(login))}},
		"a key that fails":                {on: []quota.State{failing(login, "unauthorized")}, says: "处理后可重新检查，若已更换密钥，原有额度数据会被清除", press: []index.QuotaAction{retryOf(login, turnsOn(login))}},
		"a key that lies elsewhere now":   {on: []quota.State{failing(login, "go_login_missing")}, offer: []quota.Source{active}, says: "将改用「当前 Go 密钥」，原有额度数据会保留", press: []index.QuotaAction{retryOf(login, turnsOn(active))}},
		"a new key beside another":        {on: []quota.State{failing(login, "credential_changed"), ok(key)}, says: "旧密钥的额度数据将被清除", press: []index.QuotaAction{retryOf(login, turnsOn(login))}},
		"no variable":                     {on: []quota.State{failing(key, "missing_key")}, says: "设置该环境变量后，重新启动 Tokenbit"},
	} {
		sub := c.on[0].Subscription
		got := QuotaSwitch{Sub: sub, On: c.on, offer: c.offer}.note(&Screen{Now: overviewNow})
		if got.says != c.says || !slices.Equal(got.press, c.press) || (got.name == "") != (len(got.press) == 0) {
			t.Errorf("%s: %+v", name, got)
		}
	}
}

// The owner reads which account a press allows, where the other pages name it.
func TestTheNoteNamesTheAccountThatItAllows(t *testing.T) {
	first, second := codexCheck("p", codexAccount), codexCheck("p", codexOther)
	one := QuotaSwitch{Sub: "chatgpt", On: []quota.State{failing(first, "account_mismatch")}, offer: []quota.Source{second}}
	for alias, want := range map[string]string{"工作": "将改为查询工作，原", "Work": "将改为查询 Work，原"} {
		if got := one.note(&Screen{Now: overviewNow, Aliases: map[string]string{codexOther: alias}}); !strings.HasPrefix(got.says, want) {
			t.Error(got.says)
		}
	}
}

// The tip of the switch promises no more than the switch does, and the panel of the
// menu bar names the same way out.
func TestTheOtherPlacesAgreeWithTheNote(t *testing.T) {
	first, second := codexCheck("p", codexAccount), codexCheck("p", codexOther)
	state := failing(first, "account_mismatch")
	for offered, helps := range map[quota.Source]bool{first: false, second: true} {
		one := QuotaSwitch{Sub: "chatgpt", On: []quota.State{state}, offer: []quota.Source{offered}}
		how, card := quotaHow(one, overviewNow), cardTexts(quotaCard(one, overviewNow))
		if strings.Contains(how.tip, "关闭后重新开启") != helps || strings.Contains(card, "关闭后重新开启") != helps {
			t.Errorf("%v: %q, %q", offered.Account, how.tip, card)
		}
	}
	old := stale(left("codex", "chatgpt", codexAccount, 300, 40), time.Hour)
	v := &Screen{Now: overviewNow, Quota: []quota.State{state}}
	if why := whyOld(v, pnAccount{sub: "chatgpt", windows: []Allowance{old}}); why.text != "账号已切换，请重新授权" || !why.warns {
		t.Errorf("%+v", why)
	}
}

// An adapter is asked again only as its owner sees it now, with its grant.
func TestAnAdapterGoesOnOnlyWhileItOffersTheCheck(t *testing.T) {
	naming(t, acme())
	offer := acmeOffer("ext.acme.app", "me")
	offer.Grant, offer.LocalOnly, offer.Enabled = "grant", true, true
	r := offeredReport(offer)
	r.Quota = []quota.State{failing(offer.Source(), "unauthorized")}
	v, _ := settingsOf(r)
	got := switchOf(v, "ext.acme.pro").note(v)
	if !slices.Equal(got.press, []index.QuotaAction{retryOf(offer.Source(), offer.TurnOn())}) || !strings.Contains(got.says, "会被替换") {
		t.Errorf("%+v", got)
	}
	r.QuotaOffers[0].Available = false
	v, _ = settingsOf(r)
	if got = switchOf(v, "ext.acme.pro").note(v); len(got.press) > 0 || got.says != "上次读取 15:15 · 16:19 自动重试" {
		t.Errorf("%+v", got)
	}
}

// A check that went off by itself is off. Its switch is the one press that it takes,
// and says before that what becomes of the old readings.
func TestACheckThatStoppedStaysOffUntilItsSwitch(t *testing.T) {
	naming(t, acme())
	offer := acmeOffer("ext.acme.app", "me")
	for code, want := range map[string]string{
		"account_changed":     "重新开启后将查询当前账号，原账号的额度数据会被替换",
		quota.AdapterReplaced: "确认新的适配器可信后，再重新开启",
	} {
		r := offeredReport(offer)
		r.Quota = []quota.State{{Source: offer.Source(), Code: code}}
		v, actions := settingsOf(r)
		tt := configTester(t, v)
		if !tt.HasExactText(want) || len(*actions) != 0 {
			t.Error(code, tt.Texts(), *actions)
		}
		if at, _ := tt.AccessByRole(ui.RoleSwitch, "艾克米专业版"); at.Checked {
			t.Error(code, "it looks as if it were on")
		}
		flip(t, tt, "艾克米专业版")
		if !slices.Equal(*actions, []index.QuotaAction{offer.TurnOn()}) {
			t.Error(code, *actions)
		}
	}
}

func countOff(tt *ui.Tester) (n int) {
	for _, one := range tt.Texts() {
		if one == "未开启" {
			n++
		}
	}
	return n
}

// Off, waiting and failing each look like what they are.
func TestAStaleCheckIsNotOneThatIsOff(t *testing.T) {
	v := configScreen()
	v.Found = found("claude", "opencode-go")
	tt := configTester(t, v)
	if n := countOff(tt); n != 2 {
		t.Error(n, "are off", tt.Texts())
	}
	v.Quota = []quota.State{failing(quota.Source{Client: "claude", Profile: "p", Subscription: "claude", Account: "claude-p"}, "relay_stale")}
	tt = configTester(t, v)
	if countOff(tt) != 1 || !tt.HasExactText("上次读取 15:15") || !tt.HasExactText("等待 Claude Code 的下一次回复") {
		t.Error(tt.Texts())
	}
}

const newKeyButton = "OpenCode Go：使用新密钥"

func newKeyScreen(presses *[][]index.QuotaAction) *Screen {
	v := configScreen()
	v.Quota = []quota.State{failing(goCheck(quota.OpenCodeLogin), "credential_changed")}
	v.QuotaAction = func(all ...index.QuotaAction) { *presses = append(*presses, slices.Clone(all)) }
	return v
}

func TestOnePressTakesTheNewKey(t *testing.T) {
	var presses [][]index.QuotaAction
	tt := configTester(t, newKeyScreen(&presses))
	button, ok := tt.AccessByRole(ui.RoleButton, newKeyButton)
	if !ok || !tt.HasExactText("Go 密钥已更换，请重新授权") || !tt.HasExactText("旧密钥的额度数据将被清除") {
		t.Fatal(tt.Texts())
	}
	if button.Bounds.H < pnNoteHeight || len(presses) != 0 {
		t.Fatal("it is hard to hit, or was pressed by nobody", button.Bounds, presses)
	}
	tt.ClickAt(button.Bounds.Center())
	tt.Advance(100 * time.Millisecond)
	tt.ClickAt(button.Bounds.Center()) // before the figures of the first are there
	source := goCheck(quota.OpenCodeLogin)
	want := []index.QuotaAction{retryOf(source, turnsOn(source))}
	if len(presses) != 1 || !slices.Equal(presses[0], want) {
		t.Fatal(presses)
	}
	flip(t, tt, "OpenCode Go") // which still turns it off
	if len(presses) != 2 || !slices.Equal(presses[1], []index.QuotaAction{turnsOff(source)}) {
		t.Fatal(presses)
	}
}

// The button goes with the failure that it mends. The keyboard is on the switch of
// the same plan then, and on no other.
func TestTheKeyboardStaysWithThePlanThatItMended(t *testing.T) {
	var presses [][]index.QuotaAction
	w, v := openWindow(t), newKeyScreen(&presses)
	w.gate.Open(v.Select)
	w.gate.Arrive(v)
	w.Advance(time.Second)
	for range 30 {
		if w.Key(0, ui.KeyTab); w.focused() == newKeyButton {
			break
		}
	}
	if w.Key(0, ui.KeyEnter); len(presses) != 1 {
		t.Fatal("the keyboard cannot press it", w.focused(), presses)
	}
	next := *v
	next.Quota = []quota.State{{Source: goCheck(quota.OpenCodeLogin), Enabled: true, Code: "pending"}}
	w.gate.Arrive(&next)
	w.Advance(time.Second)
	if on, ok := w.AccessByRole(ui.RoleSwitch, "OpenCode Go"); !ok || !on.Focused || !w.HasExactText("正在读取…") {
		t.Error("the keyboard is on", w.focused(), w.Texts())
	}
}

func TestTheNotesFitTheSmallestWindow(t *testing.T) {
	naming(t, acme())
	eachLanguage(t, func(bool) {
		for _, code := range []string{"account_mismatch", "unauthorized", "credential_changed", "go_login_missing", "timeout", "relay_stale", "missing_key"} {
			v := configScreen()
			for _, source := range []quota.Source{codexCheck("c", codexAccount), {Client: "claude", Profile: "p", Subscription: "claude", Account: "claude-p"}, goCheck(quota.OpenCodeLogin)} {
				v.Quota = append(v.Quota, failing(source, code))
			}
			checkSmallest(t, code, v)
		}
	})
}
