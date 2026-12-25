package pages

import (
	"cmp"
	"fmt"
	"os"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/jinhuang712/tokenbit/src/index"
	"github.com/jinhuang712/tokenbit/src/meter"
	"github.com/jinhuang712/tokenbit/src/quota"
)

// QuotaSwitch turns the automatic queries of one subscription on and off.
// Turning it on is the owner's grant: it covers the logins that the tools use
// now, and nothing else is ever queried.
type QuotaSwitch struct {
	Sub     string
	signs   []string       // why it is listed
	On      []quota.State  // what is queried now
	offer   []quota.Source // what turning it on would query
	blocked string         // why there is nothing to turn on
}

// Actions are what a press on the switch asks for: all of it off, or all that
// can be on.
func (q QuotaSwitch) Actions() []index.QuotaAction {
	var out []index.QuotaAction
	if len(q.On) > 0 {
		for _, state := range q.On {
			out = append(out, index.QuotaAction{Source: state.Source})
		}
		return out
	}
	for _, source := range q.offer {
		out = append(out, index.QuotaAction{Source: source, Enable: true})
	}
	return out
}

// QuotaSwitches has one for each subscription that was found. Finding one
// switches nothing on.
func QuotaSwitches(v *Screen) []QuotaSwitch {
	var out []QuotaSwitch
	for _, found := range v.Found {
		one := QuotaSwitch{Sub: found.Subscription, signs: found.Signs}
		for _, state := range v.Quota {
			if state.Enabled && state.Subscription == one.Sub {
				one.On = append(one.On, state)
			}
		}
		one.offer, one.blocked = quotaOffer(v, one.Sub)
		out = append(out, one)
	}
	return out
}

// quotaClients are the clients whose login can be asked for the quota.
var quotaClients = map[string]string{"chatgpt": "codex", "claude": "claude", "google-ai-ultra": "antigravity-cli", "opencode-go": "opencode"}

// quotaClient is the client that can be asked here, or why there is none.
func quotaClient(sub string) (client, blocked string) {
	client = quotaClients[sub]
	if client == "" {
		return "", Say("暂不支持查询", "Cannot be checked yet")
	}
	if runtime.GOOS != "darwin" && (client == "codex" || client == "antigravity-cli") {
		return "", macOnly.String()
	}
	return client, ""
}

// Unmet are the subscriptions that the owner could have checked and has not
// met on the configuration page.
func Unmet(r index.Report) []string {
	var out []string
	for _, found := range r.Found {
		_, blocked := quotaClient(found.Subscription)
		on := slices.ContainsFunc(r.Quota, func(q quota.State) bool { return q.Enabled && q.Subscription == found.Subscription })
		if !found.Seen && blocked == "" && !on {
			out = append(out, found.Subscription)
		}
	}
	return out
}

// quotaOffer collects what a subscription can be queried with, each account
// once, or says why there is nothing.
func quotaOffer(v *Screen, sub string) (offer []quota.Source, blocked string) {
	client, blocked := quotaClient(sub)
	if blocked != "" {
		return nil, blocked
	}
	profiles, blocked := usableProfiles(v.Profiles, client)
	for _, p := range profiles {
		for _, source := range profileSources(v, p, sub) {
			if source.Valid() && !slices.ContainsFunc(offer, source.Conflicts) {
				offer = append(offer, source)
			}
		}
	}
	return offer, blocked
}

// usableProfiles are the folders of a client that are read, and what to say
// when they give no login.
func usableProfiles(all []index.Source, client string) (usable []index.Source, blocked string) {
	blocked = fmt.Sprintf(Say("未检测到 %s", "%s not found"), pnClientName(client))
	for _, p := range all {
		switch {
		case p.Client != client || p.Status == "not_found":
		case p.Status == "disabled":
			blocked = Say("数据来源已停用", "The source is off")
		default:
			usable = append(usable, p)
		}
	}
	if len(usable) > 0 {
		blocked = Say("暂无登录记录", "No login on record yet")
	}
	return usable, blocked
}

func profileSources(v *Screen, p index.Source, sub string) []quota.Source {
	source := quota.Source{Client: p.Client, Profile: p.Profile, Subscription: sub}
	switch {
	case p.Client == "codex":
		source.Account = latestCodexAccount(v, p.Profile)
	case p.Client == "claude":
		source.Account = cmp.Or(latestClaudeAccount(v, p.Profile), "claude-"+p.Profile)
	case p.ExtraProfile:
		return nil // the login of an extra folder is not the one the tool uses
	case p.Client == "antigravity-cli":
		source.Account = quota.CurrentAgy
	default:
		return openCodeSources(source, p.OpenCodeLoginStore, v.GoKeys)
	}
	return []quota.Source{source}
}

// latestCodexAccount is who last used Codex in a profile, which is the login
// that a query finds there.
func latestCodexAccount(v *Screen, profile string) string {
	var account string
	var last time.Time
	see := func(id string, at time.Time) {
		if id != "" && at.After(last) {
			account, last = id, at
		}
	}
	for _, w := range v.Windows {
		if w.Client == "codex" && w.Profile == profile {
			see(w.Account, w.AsOf)
		}
	}
	for _, r := range v.Routes {
		if r.Client == "codex" && r.Profile == profile {
			see(r.Creator, r.Last)
		}
	}
	return account
}

func latestClaudeAccount(v *Screen, profile string) string {
	var account string
	var last time.Time
	for _, r := range v.Routes {
		if r.Profile == profile && r.Subscription == "claude" && meter.ValidAccount(r.Account) && r.Last.After(last) {
			account, last = r.Account, r.Last
		}
	}
	return account
}

// openCodeSources is the key that OpenCode uses, and every key that the
// environment names for Tokenbit.
func openCodeSources(source quota.Source, store string, keys []string) []quota.Source {
	source.Account = quota.OpenCodeLogin
	if store == "database" {
		source.Account = quota.OpenCodeActive
	}
	out := []quota.Source{source}
	for _, env := range keys {
		source.KeyEnv, source.Account = env, "go-default"
		if suffix, ok := strings.CutPrefix(env, goKeyEnv+"_"); ok {
			source.Account = "go-key-" + strings.ToLower(suffix)
		}
		out = append(out, source)
	}
	return out
}

const goKeyEnv = "TOKENBIT_GO_KEY"

// GoKeys names the variables that hold a Go key. It never reads their values.
func GoKeys() []string {
	var out []string
	for _, pair := range os.Environ() {
		if name, value, _ := strings.Cut(pair, "="); value != "" && quota.ValidKeyEnv(name) {
			out = append(out, name)
		}
	}
	slices.Sort(out)
	return out
}

// quotaWay names what a query reads with.
func quotaWay(source quota.Source) string {
	switch {
	case source.Client == "codex":
		return Say("Codex 当前账号", "Codex login")
	case source.Client == "claude":
		return Say("Claude Code 状态栏", "Claude Code status line")
	case source.Client == "antigravity-cli":
		return Say("Antigravity CLI 当前账号", "Antigravity CLI login")
	case source.KeyEnv != "":
		return Say("环境变量中的 Go 密钥", "Go key in the environment")
	case source.Account == quota.OpenCodeActive:
		return Say("当前 Go 密钥", "Current Go key")
	}
	return Say("OpenCode 保存的 Go 密钥", "Go key saved by OpenCode")
}

// quotaWayTip says what turning a query on means.
func quotaWayTip(source quota.Source) string {
	switch source.Client {
	case "codex":
		return Say("通过 Codex 以只读方式查询额度，查询前会核对账号\n运行期间约每 4 分钟查询一次，即将用完时每分钟一次", "Asks Codex for the quota, read-only, once the account matches\nAbout every four minutes, every minute when little is left, while the app is open")
	case "claude":
		return Say("Claude Code 仅向状态栏提供额度，读取时无需联网\n可以告诉 Agent：“把我的状态栏接入 Tokenbit”", "Claude Code tells its quota only to its status line; reading it needs no network\nTell your agent: \"Connect my status line to Tokenbit\"")
	case "antigravity-cli":
		return Say("通过 Antigravity CLI 查询额度，无法核对账号，查询时可能会刷新登录状态\n运行期间约每 4 分钟查询一次，即将用完时每分钟一次", "Asks the Antigravity CLI, which may renew its login; the account cannot be checked\nAbout every four minutes, every minute when little is left, while the app is open")
	}
	return Say("此密钥仅用于查询用量，Tokenbit 不会保存密钥\n运行期间约每 4 分钟查询一次，即将用完时每分钟一次", "Uses the key only to ask for the usage, and never stores it\nAbout every four minutes, every minute when little is left, while the app is open")
}
