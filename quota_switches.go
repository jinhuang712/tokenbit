package main

import (
	"fmt"
	"os"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/jinhuang712/tokenbit/internal/index"
	"github.com/jinhuang712/tokenbit/internal/meter"
	"github.com/jinhuang712/tokenbit/internal/quota"
)

// quotaSwitch turns the automatic queries of one subscription on and off.
// Turning it on is the owner's grant: it covers the logins that the tools use
// now, and nothing else is ever queried.
type quotaSwitch struct {
	sub     string
	signs   []string       // why it is listed
	on      []quota.State  // what is queried now
	offer   []quota.Source // what turning it on would query
	blocked string         // why there is nothing to turn on
}

func (q quotaSwitch) actions() []index.QuotaAction {
	var out []index.QuotaAction
	if len(q.on) > 0 {
		for _, state := range q.on {
			out = append(out, index.QuotaAction{Source: state.Source})
		}
		return out
	}
	for _, source := range q.offer {
		out = append(out, index.QuotaAction{Source: source, Enable: true})
	}
	return out
}

// quotaSwitches has one for each subscription that was found. Finding one
// switches nothing on.
func quotaSwitches(v *screen) []quotaSwitch {
	var out []quotaSwitch
	for _, found := range v.Found {
		one := quotaSwitch{sub: found.Subscription, signs: found.Signs}
		for _, state := range v.Quota {
			if state.Enabled && state.Subscription == one.sub {
				one.on = append(one.on, state)
			}
		}
		one.offer, one.blocked = quotaOffer(v, one.sub)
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
		return "", say("还不支持查询", "Cannot be checked yet")
	}
	if runtime.GOOS != "darwin" && (client == "codex" || client == "antigravity-cli") {
		return "", macOnly.String()
	}
	return client, ""
}

// unmet are the subscriptions that the owner could have checked and has not
// met on the configuration page.
func unmet(r index.Report) []string {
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
func quotaOffer(v *screen, sub string) (offer []quota.Source, blocked string) {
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
	blocked = fmt.Sprintf(say("没有发现 %s", "%s not found"), pnClientName(client))
	for _, p := range all {
		switch {
		case p.Client != client || p.Status == "not_found":
		case p.Status == "disabled":
			blocked = say("来源已停用", "The source is off")
		default:
			usable = append(usable, p)
		}
	}
	if len(usable) > 0 {
		blocked = say("还没有登录的记录", "No login on record yet")
	}
	return usable, blocked
}

func profileSources(v *screen, p index.Source, sub string) []quota.Source {
	source := quota.Source{Client: p.Client, Profile: p.Profile, Subscription: sub}
	switch {
	case p.Client == "codex":
		source.Account = latestCodexAccount(v, p.Profile)
	case p.Client == "claude":
		source.Account = pnOr(latestClaudeAccount(v, p.Profile), "claude-"+p.Profile)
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
func latestCodexAccount(v *screen, profile string) string {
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

func latestClaudeAccount(v *screen, profile string) string {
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

// goKeys names the variables that hold a Go key. It never reads their values.
func goKeys() []string {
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
		return say("Codex 当前登录", "Codex login")
	case source.Client == "claude":
		return say("Claude Code 状态栏", "Claude Code status line")
	case source.Client == "antigravity-cli":
		return say("Antigravity CLI 当前登录", "Antigravity CLI login")
	case source.KeyEnv != "":
		return say("环境变量里的 Go 密钥", "Go key in the environment")
	case source.Account == quota.OpenCodeActive:
		return say("当前 Go 密钥", "Current Go key")
	}
	return say("OpenCode 保存的 Go 密钥", "Go key saved by OpenCode")
}

// quotaWayTip says what turning a query on means.
func quotaWayTip(source quota.Source) string {
	switch source.Client {
	case "codex":
		return say("请 Codex 只读地查询额度，先核对账号\n几分钟一次，只在桌面应用打开时", "Asks Codex for the quota, read-only, once the account matches\nEvery few minutes, only while the app is open")
	case "claude":
		return say("Claude Code 只把额度告诉它的状态栏，读取时不联网\n告诉 Agent：“把我的状态栏接到 Tokenbit”", "Claude Code tells its quota only to its status line; reading it needs no network\nTell your agent: \"Connect my status line to Tokenbit\"")
	case "antigravity-cli":
		return say("请 Antigravity CLI 查询额度，无法核对账号，它可能会续期登录\n几分钟一次，只在桌面应用打开时", "Asks the Antigravity CLI, which may renew its login; the account cannot be checked\nEvery few minutes, only while the app is open")
	}
	return say("用这个密钥只查询用量，密钥不会被保存\n几分钟一次，只在桌面应用打开时", "Uses the key only to ask for the usage, and never stores it\nEvery few minutes, only while the app is open")
}
