package pages

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/tokenbit/src/index"
	"github.com/jinhuang712/tokenbit/src/meter"
	"github.com/jinhuang712/tokenbit/src/quota"
)

func configScreen() *Screen {
	return &Screen{
		Select: Selection{Page: "config"}, Now: overviewNow, Checked: overviewNow,
		Settings:    meter.Preferences{Notifications: true, BillingDays: map[string]int{"claude": 15, "claude:org-a": 3}},
		Aliases:     map[string]string{"org-a": "工作"},
		Profiles:    []index.Source{{Client: "claude", Profile: "p"}, {Client: "opencode", Profile: "q"}},
		Found:       found("chatgpt", "claude", "google-ai-ultra", "opencode-go"),
		QuotaAction: func(...index.QuotaAction) {}, SaveNotices: func(func(*meter.Notices)) {},
	}
}

func configTester(t *testing.T, v *Screen) *ui.Tester {
	t.Helper()
	tt := ui.NewTesterWith(func() { panel(v, func(Selection) {}, func(string) {}) }, 980, 665, ui.TesterOptions{Now: v.Now})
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
	v.QuotaAction = func(all ...index.QuotaAction) { actions = append(actions, all...) }
	tt := configTester(t, v)
	text := tt.Texts()
	for _, want := range []string{"每月 15 日", "默认 1 日", "Claude Code 当前账号", "OpenCode 保存的 Go 密钥"} {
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
	if !tt.HasText("等待 Claude Code 的下一次回复") {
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

// Someone with neither the plugin nor a status line of their own learns how to
// renew the cache now, and how to never have to.
func TestAnOldCacheOfClaudeSaysWhatToDo(t *testing.T) {
	home, now := filepath.Join(t.TempDir(), ".claude"), time.Now().UTC()
	const id = "00000000-0000-4000-8000-00000000000a"
	record := fmt.Sprintf(`{"oauthAccount":{"accountUuid":%q,"organizationUuid":%q},"cachedUsageUtilization":{"fetchedAtMs":%d,"accountUuid":%q,"utilization":{"seven_day":{"utilization":32,"resets_at":%q}}}}`,
		id, id, now.Add(-time.Hour).UnixMilli(), id, now.Add(48*time.Hour).Format(time.RFC3339))
	if err := os.WriteFile(home+".json", []byte(record), 0o600); err != nil {
		t.Fatal(err)
	}
	source := quota.Source{Client: "claude", Profile: "p", Subscription: "claude", Account: "claude-p"}
	state := quota.State{Source: source, Enabled: true}
	state.Record(now, source.Read(t.Context(), t.TempDir(), filepath.Join(home, "projects"), ""))

	const want = "在 Claude Code 中打开 /usage 更新额度"
	how := quotaHow(QuotaSwitch{Sub: "claude", On: []quota.State{state}}, now)
	if how.text != want || how.warns || !strings.Contains(how.tip, quotaWayTip(source)) || !strings.Contains(how.tip, "下次查询") {
		t.Errorf("%+v", how)
	}
	v := configScreen()
	v.Quota = []quota.State{state}
	if tt := configTester(t, v); !tt.HasText(want) {
		t.Error(tt.Texts())
	}
	old := stale(left("claude", "claude", "one", 10080, 68), time.Hour)
	if why := whyOld(v, pnAccount{sub: "claude", windows: []Allowance{old}}); why.text != want || why.warns {
		t.Errorf("%+v", why)
	}
}

// The words beside a switch say what it is, so they switch it too.
func TestTheWordsOfASwitchSwitchIt(t *testing.T) {
	v := configScreen()
	var actions []index.QuotaAction
	v.QuotaAction = func(all ...index.QuotaAction) { actions = append(actions, all...) }
	tt := configTester(t, v)
	if err := tt.Click("Claude Code 当前账号"); err != nil || len(actions) != 1 || !actions[0].Enable {
		t.Fatal(err, actions)
	}
	at, _ := tt.AccessByRole(ui.RoleSwitch, "Claude")
	if at.Bounds.H < 36 {
		t.Error("the switch is hard to hit", at.Bounds)
	}
}

func TestConfigListsOnlyWhatWasFound(t *testing.T) {
	v := configScreen()
	v.Found = []index.Found{{Subscription: "claude", Signs: []string{"quota_reading", "usage"}}, {Subscription: "zai-coding", Signs: []string{"recorded"}}}
	tt := configTester(t, v)
	texts := tt.Texts()
	for _, absent := range []string{"Google AI Ultra", "OpenCode Go", "重置机会即将到期", "本机暂未发现任何订阅"} {
		if slices.Contains(texts, absent) {
			t.Error("lists", absent, texts)
		}
	}
	if !slices.Contains(texts, "zai-coding") || !slices.Contains(texts, "暂不支持查询") {
		t.Error("a plan that was recorded is missing", texts)
	}
	if signsText([]string{"adapter_discovery"}) == signsText([]string{"not a sign"}) {
		t.Error("nobody learns that an adapter found it")
	}
	if got := signsText(v.Found[0].Signs); got != "发现依据：本机有额度数据、近期有用量" {
		t.Error(got)
	}
	v.Found = nil
	if tt = configTester(t, v); !tt.HasText("本机暂未发现任何订阅") {
		t.Error(tt.Texts())
	}
}

func TestANewSubscriptionIsMarkedQuietly(t *testing.T) {
	const row, foot = "新发现的订阅，尚未开启额度查询", "发现 2 个新订阅，尚未开启额度查询"
	v := configScreen()
	v.Fresh = []string{"claude", "chatgpt"}
	v.Quota = []quota.State{{Client: "codex", Subscription: "chatgpt", Enabled: true, Code: "pending"}}
	marks := func(name string) int {
		tt, n := configTester(t, v), 0
		for _, a := range tt.AccessAll() {
			if strings.Contains(a.Name, name) {
				n++
			}
		}
		return n
	}
	if marks(row) != 1 || marks(foot) != 0 {
		t.Error("the page marks the one whose check is off, and nothing else", marks(row), marks(foot))
	}
	v.Select = Selection{Page: "economics"}
	if marks(foot) != 1 {
		t.Error("nothing leads to the page")
	}
	v.Fresh = nil
	if marks(foot) != 0 {
		t.Error("the mark stays")
	}
}

func TestConfigSwitchesOneNotice(t *testing.T) {
	v := configScreen()
	now := v.Settings.Notices()
	v.SaveNotices = func(change func(*meter.Notices)) { change(&now) }
	tt := configTester(t, v)
	flip(t, tt, "重置机会即将到期")
	if now != (meter.Notices{RunOut: true}) {
		t.Fatal(now)
	}
}

func TestQuotaHow(t *testing.T) {
	source := quota.Source{Client: "codex", Profile: "p", Subscription: "chatgpt", Account: codexAccount}
	how := func(state quota.State) configText {
		state.Source, state.Enabled = source, true
		return quotaHow(QuotaSwitch{Sub: "chatgpt", On: []quota.State{state}}, overviewNow)
	}
	at := overviewNow.Add(-time.Hour)
	for _, tc := range []struct {
		state quota.State
		want  configText
	}{
		{quota.State{Code: "ok", LastSuccess: at, Next: overviewNow.Add(time.Minute)}, configText{text: "Codex 当前账号", tip: "上次读取 " + at.Format("15:04") + "\n下次查询 " + overviewNow.Add(time.Minute).Format("15:04")}},
		{quota.State{Code: "pending"}, configText{text: "正在读取…"}},
		{quota.State{Code: "timeout", LocalAsOf: at}, configText{text: "Codex 当前账号", tip: "上次读取 " + at.Format("15:04")}},
		{quota.State{Code: "account_mismatch"}, configText{text: "账号已切换，请重新授权", tip: "关闭后重新开启，即可查询当前登录的账号", warns: true}},
		{quota.State{Code: "credential_changed"}, configText{text: "Go 密钥已更换，请重新授权", tip: "关闭后重新开启，即可使用新密钥，旧密钥的额度数据将被清除", warns: true}},
		{quota.State{Code: "unauthorized"}, configText{text: "登录已失效，请打开一次 Codex", warns: true}},
		{quota.State{Code: "client_missing"}, configText{text: "未找到 Codex", warns: true}},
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
	if tip := creditsTip(v); !strings.Contains(tip, "开启 ChatGPT") {
		t.Fatal(tip)
	}
	v.Quota = []quota.State{{Client: "codex", Enabled: true}}
	if tip := creditsTip(v); !strings.Contains(tip, "尚未提供") {
		t.Fatal(tip)
	}
	ends := overviewNow.Add(24 * time.Hour)
	v.Quota[0].Inventory = &quota.Inventory{Available: 2, AsOf: overviewNow, Expiries: []time.Time{ends}}
	if tip := creditsTip(v); tip != "剩余 2 次重置机会\n最早一次将于 "+ends.Format("01/02 15:04")+" 到期" {
		t.Fatal(tip)
	}
	v.Quota[0].Inventory.AsOf = overviewNow.Add(-2 * time.Hour)
	if tip := creditsTip(v); !strings.HasPrefix(tip, "截至 "+v.Quota[0].Inventory.AsOf.Format("15:04")+"，剩余 2 次") {
		t.Fatal(tip)
	}
}

func TestRapidSwitchToggleSendsBothEnableAndDisable(t *testing.T) {
	v := configScreen()
	var batches [][]index.QuotaAction
	v.QuotaAction = func(all ...index.QuotaAction) { batches = append(batches, slices.Clone(all)) }
	tt := configTester(t, v)
	flip(t, tt, "Claude")
	flip(t, tt, "Claude")
	source := quota.Source{Client: "claude", Profile: "p", Subscription: "claude", Account: "claude-p"}
	if len(batches) != 2 || !slices.Equal(batches[0], []index.QuotaAction{{Source: source, Enable: true}}) || !slices.Equal(batches[1], []index.QuotaAction{{Source: source}}) {
		t.Fatalf("rapid toggle lost a press: %+v", batches)
	}
}
