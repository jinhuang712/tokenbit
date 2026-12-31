package pages

import (
	"runtime"
	"slices"
	"testing"

	"github.com/jinhuang712/tokenbit/src/index"
	"github.com/jinhuang712/tokenbit/src/quota"
)

// Without a reading the page leads to the settings only where a switch there
// would bring one. Otherwise it says what is missing.
func TestNoQuotaLeadsOnlyWhereASwitchIs(t *testing.T) {
	ready := []index.Source{{Client: "claude", Profile: "p", Status: "ready"}}
	check := func(code string) []quota.State {
		src := quota.Source{Client: "claude", Profile: "p", Account: "claude-p", Subscription: "claude"}
		return []quota.State{{Source: src, Enabled: true, Code: code}}
	}
	codex := words{"未检测到 Codex", "Codex not found"}
	if runtime.GOOS != "darwin" {
		codex = macOnly
	}
	for name, c := range map[string]struct {
		v      Screen
		zh, en string
		leads  bool
	}{
		"a check to turn on":   {Screen{Found: found("claude"), Profiles: ready}, "前往「配置」开启自动查询", "Turn on the checks in Settings", true},
		"one of two plans":     {Screen{Found: found("chatgpt", "claude"), Profiles: ready}, "前往「配置」开启自动查询", "Turn on the checks in Settings", true},
		"no plan":              {Screen{Total: stats{Requests: 1}}, "尚未发现可以查询额度的订阅", "No plan to check has been found yet", false},
		"no tool":              {Screen{Found: found("chatgpt")}, codex.zh, codex.en, false},
		"a check under way":    {Screen{Found: found("claude"), Profiles: ready, Quota: check("pending")}, "已开启自动查询，等待第一次读数", "Checks are on, waiting for the first reading", false},
		"a check that fails":   {Screen{Found: found("claude"), Profiles: ready, Quota: check("network_error")}, "网络连接失败", "No network connection", false},
		"the other plan alone": {Screen{Select: Selection{Subscription: "chatgpt"}, Found: found("chatgpt", "claude"), Profiles: ready}, codex.zh, codex.en, false},
	} {
		v := c.v
		v.Now, v.From, v.Until = overviewNow, index.Midnight(overviewNow), overviewNow
		eachLanguage(t, func(bool) {
			p := openOverview(t, &v)
			if texts := p.Texts(); !slices.Contains(texts, Say(c.zh, c.en)) || !slices.Contains(texts, Say("暂无额度数据", "No quota readings")) {
				t.Errorf("%s: no %q in %q", name, Say(c.zh, c.en), texts)
			}
			err := p.Click(Say("前往「配置」开启自动查询", "Turn on the checks in Settings"))
			if (err == nil) != c.leads || c.leads && (len(p.went) != 1 || p.went[0] != Selection{Page: "config"}) {
				t.Errorf("%s leads to %+v: %v", name, p.went, err)
			}
			checkSmallest(t, name, &v)
		})
	}
}

func TestOverviewOffersOnlyOneClearAuthorization(t *testing.T) {
	var sent []index.QuotaAction
	v := figuredScreen(nil)
	v.Profiles = []index.Source{{Client: "claude", Profile: "p", Status: "ready"}}
	v.Found = found("claude")
	v.QuotaAction = func(all ...index.QuotaAction) { sent = append(sent, all...) }
	q := QuotaSwitches(v)[0]
	label := Say("授权并开启自动查询", "Allow automatic quota checks")
	p := openOverview(t, v)
	if len(sent) != 0 || !p.HasExactText(quotaWay(q.offer[0])) {
		t.Fatal("discovery lacked a clear scope or changed a grant", p.Texts(), sent)
	}
	if err := p.Click(label); err != nil || !slices.Equal(sent, q.TurnOnActions()) {
		t.Fatal(err, sent)
	}
	v.Profiles = append(v.Profiles, index.Source{Client: "claude", Profile: "other", Status: "ready"})
	if why := noQuota(v); why.check != nil || !why.leads {
		t.Fatal("a second login requires Settings", why)
	}
}

func TestOverviewShowsConsentScopeBeforeAnAntigravityCheck(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("Antigravity CLI quota checks need macOS")
	}
	v := figuredScreen(nil)
	v.Profiles = []index.Source{{Client: "antigravity-cli", Profile: "p", Status: "ready"}}
	v.Found = found("google-ai-ultra")
	v.QuotaAction = func(...index.QuotaAction) { t.Fatal("reading the scope started a check") }
	eachLanguage(t, func(bool) {
		p := openAt(t, v, leastWidth, 665, 1)
		for _, part := range []string{Say("无法核对账号", "account cannot be checked"), Say("可能会刷新登录状态", "may renew its login"), Say("授权并开启自动查询", "Allow automatic quota checks")} {
			if !p.HasText(part) {
				t.Errorf("no %q on the page: %q", part, p.Texts())
			}
		}
		checkSmallest(t, "consent before allowing Antigravity checks", v)
	})
}
