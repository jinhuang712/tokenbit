package main

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/tokenbit/internal/index"
	"github.com/jinhuang712/tokenbit/internal/meter"
	"github.com/jinhuang712/tokenbit/internal/quota"
)

func configScreen() *screen {
	return &screen{
		Select: selection{Page: "config"}, Now: overviewNow, Checked: overviewNow,
		Settings:    meter.Preferences{Notifications: true, BillingDays: map[string]int{"claude": 15, "claude:org-a": 3}},
		Aliases:     map[string]string{"org-a": "工作"},
		Profiles:    []index.Source{{Client: "claude", Profile: "p"}, {Client: "opencode", Profile: "q"}},
		quotaAction: func(index.QuotaAction) {}, saveNotices: func(func(*meter.Notices)) {},
	}
}

func configTester(t *testing.T, v *screen) *ui.Tester {
	t.Helper()
	tt := ui.NewTesterWith(func() { panel(v, func(selection) {}, func(string) {}) }, 980, 665, ui.TesterOptions{Now: v.Now})
	t.Cleanup(tt.Close)
	tt.Advance(100 * time.Millisecond)
	return tt
}

// flip presses the switch of a row, which carries the name of the row.
func flip(t *testing.T, tt *ui.Tester, name string) {
	t.Helper()
	at, ok := tt.AccessByRole(ui.RoleSwitch, name)
	if !ok {
		t.Fatal("no switch for " + name)
	}
	tt.ClickAt(ui.Point{X: at.Bounds.X + at.Bounds.W/2, Y: at.Bounds.Y + at.Bounds.H/2})
	tt.Advance(100 * time.Millisecond)
}

func TestConfigSwitchesQueries(t *testing.T) {
	v := configScreen()
	var actions []index.QuotaAction
	v.quotaAction = func(a index.QuotaAction) { actions = append(actions, a) }
	tt := configTester(t, v)
	text := tt.Texts()
	for _, want := range []string{"每月 15 日", "默认 1 日", "Claude Code 状态栏", "OpenCode 保存的 Go 密钥"} {
		if !slices.Contains(text, want) {
			t.Fatal(want, text)
		}
	}
	if len(actions) != 0 {
		t.Fatal("drawing the page granted a query", actions)
	}
	flip(t, tt, "Claude")
	source := quota.Source{Client: "claude", Profile: "p", Subscription: "claude", Account: "claude-p"}
	if !slices.Equal(actions, []index.QuotaAction{{Source: source, Enable: true}}) {
		t.Fatal(actions)
	}
	v.Quota = []quota.State{{Source: source, Enabled: true, Code: "relay_stale"}}
	actions = nil
	tt = configTester(t, v)
	if !tt.HasText("等待新的状态栏读数") {
		t.Fatal(tt.Texts())
	}
	flip(t, tt, "Claude")
	if !slices.Equal(actions, []index.QuotaAction{{Source: source}}) {
		t.Fatal(actions)
	}
	if _, ok := tt.AccessByRole(ui.RoleSwitch, "ChatGPT"); ok {
		t.Fatal("a subscription without a source has nothing to switch")
	}
}

func TestConfigSwitchesOneNotice(t *testing.T) {
	v := configScreen()
	now := v.Settings.Notices()
	v.saveNotices = func(change func(*meter.Notices)) { change(&now) }
	tt := configTester(t, v)
	flip(t, tt, "重置机会快到期")
	if now != (meter.Notices{RunOut: true}) {
		t.Fatal(now)
	}
}

func TestQuotaHow(t *testing.T) {
	source := quota.Source{Client: "codex", Profile: "p", Subscription: "chatgpt", Account: codexAccount}
	how := func(state quota.State) configText {
		state.Source, state.Enabled = source, true
		return quotaHow(quotaSwitch{sub: "chatgpt", on: []quota.State{state}}, overviewNow)
	}
	at := overviewNow.Add(-time.Hour)
	for _, tc := range []struct {
		state quota.State
		want  configText
	}{
		{quota.State{Code: "ok", LastSuccess: at, Next: overviewNow.Add(time.Minute)}, configText{text: "Codex 当前登录", tip: "上次读到 " + at.Format("15:04") + "\n" + overviewNow.Add(time.Minute).Format("15:04") + " 再查"}},
		{quota.State{Code: "pending"}, configText{text: "正在读取…"}},
		{quota.State{Code: "timeout", LocalAsOf: at}, configText{text: "Codex 当前登录", tip: "上次读到 " + at.Format("15:04")}},
		{quota.State{Code: "account_mismatch"}, configText{text: "登录的账号换过了", tip: "关掉再打开，就改查现在登录的账号", warns: true}},
		{quota.State{Code: "credential_changed"}, configText{text: "Go 密钥换过了", tip: "关掉再打开，就改用新的密钥，旧密钥的读数会清掉", warns: true}},
	} {
		if got := how(tc.state); got != tc.want {
			t.Errorf("%+v, want %+v", got, tc.want)
		}
	}
}

func TestBillingTextNamesAccountsWithTheirOwnDay(t *testing.T) {
	v := configScreen()
	if got := billingText(v, "claude"); got.text != "每月 15 日" || !strings.HasSuffix(got.tip, "\n工作：每月 3 日") {
		t.Fatal(got)
	}
	v.Settings.BillingDays["default"] = 5
	if got := billingText(v, "chatgpt"); got.text != "默认 5 日" {
		t.Fatal(got)
	}
}

func TestCreditsTip(t *testing.T) {
	v := configScreen()
	if tip := creditsTip(v); !strings.Contains(tip, "先打开") {
		t.Fatal(tip)
	}
	v.Quota = []quota.State{{Client: "codex", Enabled: true}}
	if tip := creditsTip(v); !strings.Contains(tip, "还没有报告") {
		t.Fatal(tip)
	}
	ends := overviewNow.Add(24 * time.Hour)
	v.Quota[0].Inventory = &quota.Inventory{Available: 2, AsOf: overviewNow, Expiries: []time.Time{ends}}
	if tip := creditsTip(v); tip != "还有 2 次重置机会\n最近一次 "+ends.Format("01/02 15:04")+" 到期" {
		t.Fatal(tip)
	}
	v.Quota[0].Inventory.AsOf = overviewNow.Add(-2 * time.Hour)
	if tip := creditsTip(v); !strings.HasPrefix(tip, v.Quota[0].Inventory.AsOf.Format("15:04")+" 读到 2 次") {
		t.Fatal(tip)
	}
}
