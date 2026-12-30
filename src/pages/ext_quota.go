package pages

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	"github.com/jinhuang712/tokenbit/src/index"
	"github.com/jinhuang712/tokenbit/src/meter"
	"github.com/jinhuang712/tokenbit/src/quota"
)

// The quotas that adapters can be asked for, and the words for what becomes of
// that. An adapter names its own login, and Tokenbit says who is asked.

// adapterOffer collects what the adapters offer for a subscription of theirs, or
// the code of what keeps all of it from being asked.
func adapterOffer(v *Screen, sub string) (offer []quota.Source, code string) {
	for _, one := range v.QuotaOffers {
		switch {
		case one.Subscription != sub:
		case one.Available:
			offer = append(offer, one.Source())
		default:
			code = cmp.Or(code, one.BlockedReason)
		}
	}
	if len(offer) > 0 {
		return offer, ""
	}
	for _, state := range v.Quota { // of an adapter that is gone only its checks are on record
		if state.Subscription == sub && state.Adapter != "" && quota.Revokes(state.Code) {
			code = cmp.Or(code, state.Code)
		}
	}
	return nil, code
}

// offersCheck reports a subscription of an adapter with a check that could be on.
func offersCheck(offers []index.QuotaOfferView, sub string) bool {
	return slices.ContainsFunc(offers, func(o index.QuotaOfferView) bool { return o.Subscription == sub && o.Available })
}

// adapterBlocked says why nothing of a subscription can be turned on.
func adapterBlocked(sub, code string) string {
	if code == "" {
		return Say("暂不支持查询", "Cannot be checked yet")
	}
	d, _ := pnCatalog().Subscription(sub)
	return adapterMessage(d.QuotaClient, code)
}

// adapterTip says who is asked once the check is on, below what the adapter says
// of it. That much is for Tokenbit to tell.
func (q QuotaSwitch) adapterTip() string {
	source := q.offer[0]
	if source.Adapter == "" {
		return ""
	}
	if q.readsLocally(source) {
		return fmt.Sprintf(Say("由适配器 %s 读取本地文件，无需联网", "Read from local files by the adapter %s, without network"), source.Adapter)
	}
	return fmt.Sprintf(Say("由适配器 %s 联网查询，约每 4 分钟一次，即将用完时每分钟一次", "Asked online by the adapter %s, about every four minutes, or every minute when little is left"), source.Adapter)
}

// stoppedText says why the check of an adapter went off, if all that it takes is
// to turn it on again.
func stoppedText(checks []quota.State, sub string) string {
	i := slices.IndexFunc(checks, func(state quota.State) bool { return state.Subscription == sub && state.Stopped() })
	if i < 0 {
		return ""
	}
	return stateMessage(checks[i])
}

// offText says what turning the switch on would ask, or why it went off.
func (q QuotaSwitch) offText() configText {
	out := configText{text: quotaWay(q.offer[0]), tip: joinLines(quotaWayTip(q.offer[0]), q.adapterTip())}
	if q.stopped != "" {
		out.text, out.warns = q.stopped, true
	}
	return out
}

// blockedText says why there is nothing to turn on, and what to do about an
// adapter whose files are other ones now.
func (q QuotaSwitch) blockedText() configText {
	if !q.broken {
		return configText{text: q.blocked}
	}
	return configText{text: q.blocked, warns: true, tip: Say("适配器的文件与添加时不同，已停止运行\n确认来源可信后，可以让 Agent 重新添加", "Its files are not those that were added, so it no longer runs\nIf you trust the change, have your agent add it again")}
}

// adapterOrigin names what an adapter read with: its own client, whose name says
// enough, or the login of a built-in one.
func adapterOrigin(client, sub string) string {
	if id, _, ok := meter.ParseExtID(sub); ok && meter.BuiltInClient(client) {
		return Say("适配器 ", "adapter ") + id
	}
	return pnClientName(client)
}

// stateMessage says what a check came to.
func stateMessage(state quota.State) string {
	if state.Adapter != "" {
		return adapterMessage(state.Client, state.Code)
	}
	return quotaMessage(state.Client, state.Code)
}

// adapterMessage is quotaMessage for what an adapter was asked. It may use another
// kind of login than the built-in checks do, so some words are of its own.
func adapterMessage(client, code string) string {
	for _, message := range adapterMessages {
		if message.key == code {
			return strings.ReplaceAll(message.name.String(), "{tool}", pnClientName(client))
		}
	}
	return quotaMessage("", code)
}

var adapterMessages = []named{
	{quota.AdapterDisabled, words{"适配器已停用", "The adapter is off"}},
	{quota.AdapterRemoved, words{"适配器已移除", "The adapter was removed"}},
	{quota.AdapterChanged, words{"适配器文件已变更，已停止查询", "The adapter was changed, so checks stopped"}},
	{quota.AdapterCannot, words{"适配器不再支持查询", "The adapter no longer checks it"}},
	{quota.AdapterReplaced, words{"适配器已更换，请重新开启", "The adapter was replaced: turn it on again"}},
	{"account_changed", words{"账号已切换，请重新开启", "Another account: turn it on again"}},
	{"invalid_adapter_registry", words{"无法读取适配器列表", "The list of adapters cannot be read"}},
	{"adapter_binary_unavailable", words{"找不到适配器的程序", "The program of the adapter is missing"}},
	{"adapter_start_failed", words{"适配器无法启动", "The adapter cannot start"}},
	{"adapter_timeout", words{"适配器响应超时", "The adapter timed out"}},
	{"adapter_failed", words{"适配器运行出错", "The adapter failed"}},
	{"adapter_output_limit", words{"适配器返回的数据过多", "The adapter returned too much"}},
	{"invalid_protocol", words{"适配器返回的数据无法识别", "The answer of the adapter cannot be understood"}},
	{"invalid_result", words{"适配器返回的数据无法识别", "The answer of the adapter cannot be understood"}},
	{"missing_key", words{"适配器缺少密钥", "The adapter has no key"}},
	{"invalid_key", words{"密钥已失效", "The key no longer works"}},
	{"auth_unavailable", words{"请先登录 {tool}", "Sign in to {tool} first"}},
	{"unauthorized", words{"登录已失效，请重新登录 {tool}", "Login expired: sign in to {tool} again"}},
	{"provider_unavailable", words{"{tool} 无响应", "{tool} does not respond"}},
	{"client_missing", words{"未找到 {tool}", "{tool} not found"}},
	{"usage_unavailable", words{"请更新 {tool}", "Update {tool} first"}},
	{"unsupported_protocol", words{"请更新 {tool}", "Update {tool} first"}},
	{"provider_error", words{"{tool} 未返回结果，稍后重试", "{tool} had no answer, checking again later"}},
}
