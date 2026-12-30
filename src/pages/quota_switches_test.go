package pages

import (
	"cmp"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jinhuang712/tokenbit/src/index"
	"github.com/jinhuang712/tokenbit/src/quota"
)

const (
	codexAccount = "a1b2c3d4e5f6a7b8c9d0e1f2"
	codexOther   = "b1b2c3d4e5f6a7b8c9d0e1f2"
)

func TestQuotaOffer(t *testing.T) {
	early, late := overviewNow.Add(-time.Hour), overviewNow
	routes := []index.Route{
		{Client: "claude", Profile: "p", Subscription: "claude", Account: "old", Last: early},
		{Client: "claude", Profile: "p", Subscription: "claude", Account: "work", Last: late},
		{Client: "claude", Profile: "elsewhere", Subscription: "claude", Account: "home", Last: late},
		{Client: "codex", Profile: "p", Creator: codexAccount, Last: early},
	}
	for _, tc := range []struct {
		name, sub string
		profile   index.Source
		windows   []Allowance
		keys      []string
		want      []string
		blocked   string
	}{
		{name: "claude is who used it last", sub: "claude", profile: index.Source{Client: "claude"}, want: []string{"work"}},
		{name: "claude without an account", sub: "claude", profile: index.Source{Client: "claude", Profile: "q"}, want: []string{"claude-q"}},
		{name: "go login", sub: "opencode-go", profile: index.Source{Client: "opencode"}, want: []string{"go-local"}},
		{name: "go connection", sub: "opencode-go", profile: index.Source{Client: "opencode", OpenCodeLoginStore: "database"}, want: []string{"go-active"}},
		{name: "go keys of the environment", sub: "opencode-go", profile: index.Source{Client: "opencode"}, keys: []string{"TOKENBIT_GO_KEY", "TOKENBIT_GO_KEY_WORK"}, want: []string{"go-local", "go-default", "go-key-work"}},
		{name: "an extra folder has no login", sub: "opencode-go", profile: index.Source{Client: "opencode", ExtraProfile: true}, blocked: "暂无登录记录"},
		{name: "disabled", sub: "claude", profile: index.Source{Client: "claude", Status: "disabled"}, blocked: "数据来源已停用"},
		{name: "missing", sub: "claude", profile: index.Source{Client: "claude", Status: "not_found"}, blocked: "未检测到 Claude"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tc.profile.Profile = cmp.Or(tc.profile.Profile, "p")
			offer, blocked := quotaOffer(&Screen{Profiles: []index.Source{tc.profile}, Routes: routes, Windows: tc.windows, GoKeys: tc.keys}, tc.sub)
			var got []string
			for _, source := range offer {
				got = append(got, source.Account)
			}
			if !slices.Equal(got, tc.want) || len(got) == 0 && blocked != tc.blocked {
				t.Fatal(got, blocked)
			}
		})
	}
}

func TestQuotaOfferForLocalClients(t *testing.T) {
	v := &Screen{
		Profiles: []index.Source{{Client: "codex", Profile: "p"}, {Client: "antigravity-cli", Profile: "q"}},
		Windows:  []Allowance{{Client: "codex", Profile: "p", Account: codexOther, AsOf: overviewNow}},
		Routes:   []index.Route{{Client: "codex", Profile: "p", Creator: codexAccount, Last: overviewNow.Add(-time.Hour)}},
	}
	for sub, account := range map[string]string{"chatgpt": codexOther, "google-ai-ultra": quota.CurrentAgy} {
		offer, blocked := quotaOffer(v, sub)
		if runtime.GOOS != "darwin" {
			if len(offer) != 0 || blocked != macOnly.String() {
				t.Error(sub, offer, blocked)
			}
			continue
		}
		if len(offer) != 1 || offer[0].Account != account {
			t.Error(sub, offer, blocked)
		}
	}
}

func found(subs ...string) []index.Found {
	var out []index.Found
	for _, sub := range subs {
		out = append(out, index.Found{Subscription: sub, Signs: []string{"usage"}})
	}
	return out
}

func switchOf(v *Screen, sub string) QuotaSwitch {
	for _, one := range QuotaSwitches(v) {
		if one.Sub == sub {
			return one
		}
	}
	return QuotaSwitch{}
}

func TestUnmetLeavesOutWhatNeedsNoAnswer(t *testing.T) {
	r := index.Report{
		Found: []index.Found{{Subscription: "claude"}, {Subscription: "opencode-go"}, {Subscription: "zai-coding"}},
		Quota: []quota.State{{Subscription: "claude"}, {Subscription: "opencode-go", Enabled: true}},
	}
	if got := Unmet(r); !slices.Equal(got, []string{"claude"}) {
		t.Fatal(got)
	}
	r.Found[0].Seen = true
	if got := Unmet(r); len(got) != 0 {
		t.Fatal(got)
	}
}

func TestQuotaSwitchActions(t *testing.T) {
	login := quota.Source{Client: "opencode", Profile: "p", Subscription: "opencode-go", Account: quota.OpenCodeLogin}
	key := quota.Source{Client: "opencode", Profile: "p", Subscription: "opencode-go", Account: "go-key-work", KeyEnv: "TOKENBIT_GO_KEY_WORK"}
	v := &Screen{Found: found("opencode-go"), Profiles: []index.Source{{Client: "opencode", Profile: "p", OpenCodeLoginStore: "database"}}}
	active := login
	active.Account = quota.OpenCodeActive
	if got := switchOf(v, "opencode-go").Actions(); !slices.Equal(got, []index.QuotaAction{{Source: active, Enable: true}}) {
		t.Fatal(got)
	}
	// Turning it off revokes every grant, also one whose folder is gone.
	v.Profiles = nil
	v.Quota = []quota.State{{Source: login, Enabled: true}, {Source: active}, {Source: key, Enabled: true}}
	if got := switchOf(v, "opencode-go").Actions(); !slices.Equal(got, []index.QuotaAction{{Source: login}, {Source: key}}) {
		t.Fatal(got)
	}
}

// Claude prefers fresh local files and falls back to the sandboxed CLI on macOS.
func TestTheTipOfClaudeNamesItsSources(t *testing.T) {
	was := inEnglish.Load()
	t.Cleanup(func() { inEnglish.Store(was) })
	for english, wants := range map[bool][]string{
		false: {"/usage", "状态栏", "macOS 沙箱", "4 分钟"},
		true:  {"/usage", "status line", "macOS sandbox", "four minutes"},
	} {
		inEnglish.Store(english)
		tip := quotaWayTip(quota.Source{Client: "claude", Subscription: "claude"})
		for _, want := range wants {
			if !strings.Contains(tip, want) {
				t.Errorf("%q does not say %q", tip, want)
			}
		}
	}
}

func TestGoKeysNamesOnlyItsOwnVariables(t *testing.T) {
	t.Setenv("TOKENBIT_GO_KEY_WORK", "x")
	t.Setenv("TOKENBIT_GO_KEY_EMPTY", "")
	t.Setenv("OPENAI_API_KEY", "x")
	if got := GoKeys(); !slices.Contains(got, "TOKENBIT_GO_KEY_WORK") || slices.Contains(got, "TOKENBIT_GO_KEY_EMPTY") || slices.Contains(got, "OPENAI_API_KEY") {
		t.Fatal(got)
	}
}
