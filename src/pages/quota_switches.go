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
	Sub      string
	signs    []string               // why it is listed
	On       []quota.State          // what is queried now
	offer    []quota.Source         // what turning it on would query
	blocked  string                 // why there is nothing to turn on
	broken   bool                   // since its adapter is not the one that was added
	stopped  string                 // why it went off without its owner
	adapters []index.QuotaOfferView // what adapters bring, for any subscription
}

// Actions are what a press on the switch asks for: all of it off, or all that
// can be on.
func (q QuotaSwitch) Actions() []index.QuotaAction {
	if len(q.On) > 0 {
		return q.TurnOffActions()
	}
	return q.TurnOnActions()
}

// TurnOnActions are the actions that enable every offered check of this switch.
func (q QuotaSwitch) TurnOnActions() []index.QuotaAction {
	var out []index.QuotaAction
	for _, source := range q.offer {
		out = append(out, q.turnOn(source))
	}
	return out
}

// TurnOffActions are the actions that disable every check of this subscription,
// including offers that were just turned on before the page redrew.
func (q QuotaSwitch) TurnOffActions() []index.QuotaAction {
	var out []index.QuotaAction
	if len(q.On) > 0 {
		for _, state := range q.On {
			out = append(out, index.QuotaAction{Source: state.Source})
		}
		return out
	}
	for _, source := range q.offer {
		out = append(out, index.QuotaAction{Source: source})
	}
	return out
}

func (q QuotaSwitch) turnOn(source quota.Source) index.QuotaAction {
	if i := slices.IndexFunc(q.adapters, func(o index.QuotaOfferView) bool { return o.Source() == source }); i >= 0 {
		return q.adapters[i].TurnOn()
	}
	return index.QuotaAction{Source: source, Enable: true}
}

// QuotaSwitches has one for each subscription that was found. Finding one
// switches nothing on.
func QuotaSwitches(v *Screen) []QuotaSwitch {
	var out []QuotaSwitch
	for _, found := range v.Found {
		one := QuotaSwitch{Sub: found.Subscription, signs: found.Signs, adapters: v.QuotaOffers}
		for _, state := range v.Quota {
			if state.Enabled && state.Subscription == one.Sub {
				one.On = append(one.On, state)
			}
		}
		one.offer, one.blocked = quotaOffer(v, one.Sub)
		_, code := adapterOffer(v, one.Sub)
		one.broken = code == quota.AdapterChanged
		one.stopped = stoppedText(v.Quota, one.Sub)
		out = append(out, one)
	}
	return out
}

// quotaClient is the client whose login can be asked here for the quota of a
// subscription, or why there is none. What an adapter brings is for the adapter
// to ask, and never for a built-in check.
func quotaClient(c meter.Catalog, sub string) (client, blocked string) {
	d, ok := c.Subscription(sub)
	switch {
	case !ok || !d.SupportsQuota || !meter.BuiltInClient(d.QuotaClient):
		return "", Say("暂不支持查询", "Cannot be checked yet")
	case d.MacOnly && runtime.GOOS != "darwin":
		return "", macOnly.String()
	}
	return d.QuotaClient, ""
}

// quotaBlocked is why none of the picked subscriptions can be asked for its
// quota, or empty where one can, or none is picked.
func quotaBlocked(v *Screen, picked Subs) string {
	why := ""
	for _, sub := range picked.List() {
		blocked := neverRead(v, sub)
		if blocked == "" {
			return ""
		}
		why = cmp.Or(why, blocked)
	}
	return why
}

// neverRead says why no quota of a subscription can come, if none can.
func neverRead(v *Screen, sub string) (blocked string) {
	if external(sub) {
		_, blocked = quotaOffer(v, sub)
		return blocked
	}
	_, blocked = quotaClient(v.Catalog.OrBuiltin(), sub)
	return blocked
}

// Unmet are the subscriptions that the owner could have checked and has not
// met on the configuration page.
func Unmet(r index.Report) []string {
	var out []string
	catalog := r.Catalog.OrBuiltin()
	for _, found := range r.Found {
		_, blocked := quotaClient(catalog, found.Subscription)
		able := blocked == "" || offersCheck(r.QuotaOffers, found.Subscription)
		on := slices.ContainsFunc(r.Quota, func(q quota.State) bool { return q.Enabled && q.Subscription == found.Subscription })
		if !found.Seen && able && !on {
			out = append(out, found.Subscription)
		}
	}
	return out
}

// quotaOffer collects what a subscription can be queried with, each account
// once, or says why there is nothing.
func quotaOffer(v *Screen, sub string) (offer []quota.Source, blocked string) {
	if external(sub) {
		offer, code := adapterOffer(v, sub)
		if len(offer) == 0 {
			blocked = adapterBlocked(sub, code)
		}
		return offer, blocked
	}
	client, blocked := quotaClient(v.Catalog.OrBuiltin(), sub)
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
	case p.Client == "opencode":
		return openCodeSources(source, p.OpenCodeLoginStore, v.GoKeys)
	default:
		return nil // nobody here knows how to ask it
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
		if w.Client == "codex" && w.Profile == profile && !external(w.Subscription) { // an adapter names logins its own way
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

// quotaWay names what a query reads with. Only OpenCode has more than one way.
func quotaWay(source quota.Source) string {
	switch {
	case source.Client == "opencode" && source.KeyEnv != "":
		return Say("环境变量中的 Go 密钥", "Go key in the environment")
	case source.Client == "opencode" && source.Account == quota.OpenCodeActive:
		return Say("当前 Go 密钥", "Current Go key")
	}
	d, _ := pnCatalog().Subscription(source.Subscription)
	if way := textOf(d.QuotaWay); way != "" {
		return way
	}
	if source.Adapter != "" {
		return Say("通过适配器查询", "Through its adapter")
	}
	return pnClientName(source.Client)
}

// quotaWayTip says what turning a query on means.
func quotaWayTip(source quota.Source) string {
	d, _ := pnCatalog().Subscription(source.Subscription)
	return textOf(d.QuotaTip)
}
