package pages

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/tokenbit/src/index"
	"github.com/jinhuang712/tokenbit/src/meter"
	"github.com/jinhuang712/tokenbit/src/quota"
)

func acmeOffer(client, account string) index.QuotaOfferView {
	return index.QuotaOfferView{Adapter: "acme", Client: client, Profile: "p", Account: account, Subscription: "ext.acme.pro", Available: true}
}

// offeredReport is what the index says once an adapter with a check was found.
func offeredReport(offers ...index.QuotaOfferView) index.Report {
	r := acmeReport()
	r.Found, r.QuotaOffers = found("opencode-go", "ext.acme.pro"), offers
	r.Sources = []index.Source{{Client: "opencode", Profile: "p"}}
	return r
}

func settingsOf(r index.Report) (*Screen, *[]index.QuotaAction) {
	v := NewScreen(Selection{Page: "config"}, r, overviewNow)
	v.Settings, v.Fresh, v.SaveNotices = configScreen().Settings, Unmet(r), func(func(*meter.Notices)) {}
	var actions []index.QuotaAction
	v.QuotaAction = func(all ...index.QuotaAction) { actions = append(actions, all...) }
	return v, &actions
}

// Finding a plan and asking online for its quota are two things. The switch is
// there, off, and only pressing it asks for the check.
func TestAnAdaptersCheckWaitsForItsSwitch(t *testing.T) {
	naming(t, meter.Catalog{})
	offer := acmeOffer("ext.acme.app", "me")
	r := offeredReport(offer)
	if got := Unmet(r); !slices.Equal(got, []string{"opencode-go", "ext.acme.pro"}) {
		t.Fatal("the new checks are", got)
	}
	v, actions := settingsOf(r)
	one := switchOf(v, "ext.acme.pro")
	if len(one.On) != 0 || !slices.Equal(one.Actions(), []index.QuotaAction{{Source: offer.Source(), Enable: true}}) {
		t.Fatalf("%+v", one)
	}
	tt := configTester(t, v)
	if _, ok := tt.AccessNamed("新发现的订阅，尚未开启额度查询"); !ok || !tt.HasText("Acme login") || len(*actions) != 0 {
		t.Fatal(tt.Texts(), *actions)
	}
	flip(t, tt, "艾克米专业版")
	if !slices.Equal(*actions, one.Actions()) || (*actions)[0].Source.Adapter != "acme" {
		t.Fatal(*actions)
	}

	offer.Enabled = true
	r = offeredReport(offer)
	r.Quota = []quota.State{{Source: offer.Source(), Enabled: true, Code: "ok", LastSuccess: overviewNow}}
	if got := Unmet(r); !slices.Equal(got, []string{"opencode-go"}) {
		t.Fatal(got)
	}
	v, actions = settingsOf(r)
	flip(t, configTester(t, v), "艾克米专业版")
	if !slices.Equal(*actions, []index.QuotaAction{{Source: offer.Source()}}) {
		t.Fatal(*actions)
	}
	r.Quota[0].Code = "unauthorized"
	v, _ = settingsOf(r)
	if how := quotaHow(switchOf(v, "ext.acme.pro"), overviewNow); how.text != "登录已失效，请重新登录 艾克米终端" || !how.warns {
		t.Errorf("%+v", how)
	}
}

// One press is one message, however many logins it is for.
func TestAPressAsksForAllAccountsAtOnce(t *testing.T) {
	naming(t, meter.Catalog{})
	var offers []index.QuotaOfferView
	for i := range 10 {
		offers = append(offers, acmeOffer("ext.acme.app", fmt.Sprint("login-", i)))
	}
	v, _ := settingsOf(offeredReport(offers...))
	var presses []int
	v.QuotaAction = func(all ...index.QuotaAction) { presses = append(presses, len(all)) }
	flip(t, configTester(t, v), "艾克米专业版")
	if !slices.Equal(presses, []int{10}) {
		t.Fatal(presses)
	}
}

func TestTheSettingsSayWhoIsAsked(t *testing.T) {
	naming(t, meter.Catalog{})
	silent := acmeOffer("ext.acme.app", "me")
	silent.Subscription = "ext.acme.other"
	local := silent
	local.LocalOnly = true
	how := func(offer index.QuotaOfferView) configText {
		r := offeredReport(offer)
		r.Found = found(offer.Subscription)
		v, _ := settingsOf(r)
		return quotaHow(switchOf(v, offer.Subscription), overviewNow)
	}
	if got := how(silent); got.text != "通过适配器查询" || !strings.HasPrefix(got.tip, "由适配器 acme 联网查询") {
		t.Errorf("%+v", got)
	}
	if got := how(local); got.tip != "由适配器 acme 读取本地文件，无需联网" {
		t.Errorf("%+v", got)
	}
	english(t)
	if got := how(silent); got.text != "Through its adapter" || !strings.HasPrefix(got.tip, "Asked online by the adapter acme") {
		t.Errorf("%+v", got)
	}
	if got := how(acmeOffer("ext.acme.app", "me")); got.text != "Acme login" || !strings.Contains(got.tip, "the adapter acme") {
		t.Errorf("the words of the adapter hide who is asked: %+v", got)
	}
}

func TestTheSettingsSayWhyAnAdapterIsNotAsked(t *testing.T) {
	naming(t, meter.Catalog{})
	for code, want := range map[string]string{
		"adapter_disabled": "适配器已停用", "digest_mismatch": "适配器文件已变更，已停止查询", "unsupported_operation": "适配器不再支持查询",
		"adapter_timeout": "适配器响应超时", "profile_inactive": "数据来源已停用或目录已变更", "something_new": "暂时无法获取额度",
	} {
		offer := acmeOffer("ext.acme.app", "me")
		offer.Available, offer.BlockedReason = false, code
		r := offeredReport(offer)
		if got := Unmet(r); !slices.Equal(got, []string{"opencode-go"}) {
			t.Errorf("%s: a check that cannot be on is new: %v", code, got)
		}
		v, _ := settingsOf(r)
		if one := switchOf(v, "ext.acme.pro"); len(one.Actions()) != 0 || one.blocked != want || quotaHow(one, overviewNow).warns != (code == "digest_mismatch") {
			t.Errorf("%s: %+v", code, one)
		}
		tt := configTester(t, v)
		if _, ok := tt.AccessByRole(ui.RoleSwitch, "艾克米专业版"); ok || !tt.HasText(want) {
			t.Error(code, tt.Texts())
		}
		if _, ok := tt.AccessByRole(ui.RoleSwitch, "OpenCode Go"); !ok {
			t.Error(code, "took the switch of a built-in check along")
		}
	}
	// One that is gone offers nothing, and what ended its check is on record.
	r := offeredReport()
	r.Quota = []quota.State{{Source: acmeOffer("ext.acme.app", "me").Source(), Code: quota.AdapterRemoved}}
	v, _ := settingsOf(r)
	if one := switchOf(v, "ext.acme.pro"); one.blocked != "适配器已移除" || len(one.Actions()) != 0 {
		t.Errorf("%+v", one)
	}
	if got := neverRead(v, "ext.acme.pro"); got != "适配器已移除" {
		t.Error(got)
	}
	if got := quotaBlocked(v, Subs("").With("ext.acme.pro", "github-copilot")); got == "" {
		t.Error("two picks that nobody can ask lead to the settings")
	}
	if got := quotaBlocked(v, Subs("").With("ext.acme.pro", "opencode-go")); got != "" {
		t.Error("one of the picks can be asked", got)
	}
}

// An adapter can read a quota with the login of a built-in tool. That gives the
// quota a switch of its own, and changes nothing about the tool.
func TestAnAdapterAddsToABuiltInTool(t *testing.T) {
	naming(t, meter.Catalog{})
	offer := acmeOffer("opencode", "key-1")
	v, _ := settingsOf(offeredReport(offer))
	plain, _ := settingsOf(offeredReport())
	own, extra := switchOf(v, "opencode-go").Actions(), switchOf(v, "ext.acme.pro").Actions()
	if len(own) != 1 || !slices.Equal(own, switchOf(plain, "opencode-go").Actions()) || own[0].Source.Adapter != "" {
		t.Fatal("the switch of OpenCode Go has changed", own)
	}
	if !slices.Equal(extra, []index.QuotaAction{{Source: offer.Source(), Enable: true}}) {
		t.Fatal(extra)
	}
	v.Quota = []quota.State{{Source: offer.Source(), Enabled: true, Code: "ok"}}
	if one := switchOf(v, "opencode-go"); len(one.On) != 0 {
		t.Fatal("one check stands for the other", one.On)
	}
	w := meter.Window{Client: "opencode", Subscription: "ext.acme.pro", Origin: "adapter:acme"}
	if got := windowOriginLabel(w); got != "适配器 acme" {
		t.Error(got)
	}
	if got := windowOriginLabel(meter.Window{Client: "opencode", Subscription: "opencode-go", Origin: "?"}); got != "" {
		t.Error(got)
	}
	w.Reason = "adapter_removed"
	if got := staleWindowStatusSuffix(w); got != " · 适配器已移除" {
		t.Error(got)
	}
}

// Who an adapter says is signed in to Codex is not who Codex says.
func TestAnAdapterNamesNoCodexLogin(t *testing.T) {
	v := &Screen{Windows: []Allowance{
		{Client: "codex", Profile: "p", Subscription: "chatgpt", Account: codexAccount, AsOf: overviewNow.Add(-time.Hour)},
		{Client: "codex", Profile: "p", Subscription: "ext.acme.pro", Account: codexOther, AsOf: overviewNow},
	}}
	if got := latestCodexAccount(v, "p"); got != codexAccount {
		t.Error(got)
	}
}

// All four kinds of a quota show on the overview, on the page of their plan and
// in the panel of the menu bar.
func TestEveryKindOfAnAdaptersQuotaShows(t *testing.T) {
	naming(t, meter.Catalog{})
	used := 30.
	sample := meter.Sample{Client: "ext.acme.app", Subscription: "ext.acme.pro", Account: "me", Pool: "main", Origin: "adapter:acme", AsOf: overviewNow.Add(-time.Minute), Reset: overviewNow.Add(5 * time.Hour), Minutes: 300, Used: &used}
	r := offeredReport(acmeOffer("ext.acme.app", "me"))
	r.Windows = []meter.Window{meter.Forecast([]meter.Sample{sample}, time.Time{}, overviewNow)}
	r.Observations = []index.ObservationView{balanceOf(86.5, "CNY"), budgetOf(32, 100), inventoryOf(3, overviewNow.Add(90*time.Hour))}
	r.Quota = []quota.State{{Source: acmeOffer("ext.acme.app", "me").Source(), Enabled: true, Code: "ok"}}
	want := []string{"70", "¥86.50", "3 分钟前", "$32.00", " / $100", "18:15", "3", " 次可用"}
	for name, texts := range map[string]func() []string{
		"overview": func() []string { return openOverview(t, NewScreen(Selection{}, r, overviewNow)).Texts() },
		"plan": func() []string {
			return openOverview(t, NewScreen(Selection{Subscription: "ext.acme.pro"}, r, overviewNow)).Texts()
		},
		"panel": func() []string {
			tt := ui.NewTesterWith(func() { Glance(NewScreen(Selection{}, r, overviewNow), "", func() {}) }, GlanceWidth, 400, ui.TesterOptions{Now: overviewNow})
			defer tt.Close()
			return tt.Texts()
		},
	} {
		got := texts()
		for _, text := range want {
			if !slices.Contains(got, text) {
				t.Errorf("%s: no %q in %q", name, text, got)
			}
		}
	}
	if v := NewScreen(Selection{}, r, overviewNow); len(v.Windows) != 1 {
		t.Error("a check that has brought readings still waits for them", v.Windows)
	}
}

func TestThePanelSaysWhatStoppedAnAdapter(t *testing.T) {
	naming(t, acme())
	old := balanceOf(5, "USD")
	old.Stale, old.AsOf = true, overviewNow.Add(-2*time.Hour)
	offer := acmeOffer("ext.acme.app", "me")
	v := &Screen{Now: overviewNow, Observations: []index.ObservationView{old}, QuotaOffers: []index.QuotaOfferView{offer}}
	if why := whyOld(v, pnAccounts(v)[0]); why.text != "未开启额度查询" {
		t.Error(why)
	}
	v.QuotaOffers[0].Available, v.QuotaOffers[0].BlockedReason = false, "adapter_disabled"
	if why := whyOld(v, pnAccounts(v)[0]); why.text != "适配器已停用" {
		t.Error(why)
	}
}

func TestEveryAdapterCodeHasItsWordsOnce(t *testing.T) {
	known := map[string]bool{}
	for _, message := range adapterMessages {
		if known[message.key] || message.name.zh == "" || message.name.en == "" {
			t.Error("twice or without words:", message.key)
		}
		known[message.key] = true
	}
	for _, message := range quotaMessages { // without a client there is no name to put in
		if strings.Contains(message.name.zh, "{tool}") && !known[message.key] {
			t.Error("it would name an unknown tool:", message.key)
		}
	}
}

// A check that went off without its owner says why beside its switch, which takes
// one press to go on.
func TestTheSettingsSayWhatStoppedACheck(t *testing.T) {
	naming(t, acme())
	offer := acmeOffer("ext.acme.app", "me")
	offer.Grant = "now"
	old := balanceOf(5, "USD")
	old.Stale, old.AsOf = true, overviewNow.Add(-2*time.Hour)
	for code, want := range map[string][2]string{
		"account_changed":     {"账号已切换，请重新开启", "Another account: turn it on again"},
		quota.AdapterReplaced: {"适配器已更换，请重新开启", "The adapter was replaced: turn it on again"},
		"disabled":            {"Acme login", "Acme login"},
	} {
		r := offeredReport(offer)
		r.Quota = []quota.State{{Source: offer.Source(), Code: code, LastSuccess: overviewNow}}
		v, _ := settingsOf(r)
		one := switchOf(v, offer.Subscription)
		if how := quotaHow(one, overviewNow); how.text != want[0] || how.warns != (code != "disabled") || !strings.Contains(how.tip, "由适配器 acme 联网查询") {
			t.Errorf("%s: %+v", code, how)
		}
		if !slices.Equal(one.Actions(), []index.QuotaAction{{Source: offer.Source(), Enable: true, Grant: "now"}}) {
			t.Errorf("%s: %+v", code, one.Actions())
		}
		v.Observations = []index.ObservationView{old}
		if why := whyOld(v, pnAccounts(v)[0]); why.warns != (code != "disabled") || why.warns && why.text != want[0] {
			t.Errorf("%s: %+v", code, why)
		}
		t.Run("in English", func(t *testing.T) {
			english(t)
			if how := quotaHow(switchOf(NewScreen(v.Select, r, overviewNow), offer.Subscription), overviewNow); how.text != want[1] {
				t.Errorf("%s: %+v", code, how)
			}
		})
	}
}

// The press says which adapter the page showed, and whether that one goes online.
func TestAPressSaysWhatTheOwnerSaw(t *testing.T) {
	naming(t, meter.Catalog{})
	first, second := acmeOffer("ext.acme.app", "one"), acmeOffer("ext.acme.app", "two")
	first.Grant, second.Grant = "a", "a"
	first.LocalOnly, second.LocalOnly = true, true
	v, actions := settingsOf(offeredReport(first, second))
	flip(t, configTester(t, v), "艾克米专业版")
	if want := []index.QuotaAction{first.TurnOn(), second.TurnOn()}; !slices.Equal(*actions, want) || !want[0].LocalOnly || want[0].Grant != "a" {
		t.Fatalf("%+v", *actions)
	}
	if own := switchOf(v, "opencode-go").Actions()[0]; own.Grant != "" || own.LocalOnly {
		t.Fatalf("%+v", own)
	}
}
