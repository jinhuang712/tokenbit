package pages

import (
	"fmt"
	"slices"
	"time"

	"github.com/jinhuang712/tokenbit/src/index"
	"github.com/jinhuang712/tokenbit/src/quota"
)

// The card of an automatic check in the settings: the steps of a query, how often
// it is made, and when.

const (
	checkCardWide = 356 // a line for each step
	checkCardFull = 420 // with much that an adapter says of itself
	checkSaysMuch = 120 // letters of that
)

// checkStep is a step of a query, and how its words begin.
type checkStep struct {
	icon       string
	lead, text words
}

// checkWays are the steps of the queries that Tokenbit makes by itself, which the
// catalog has in one text.
var checkWays = map[string][]checkStep{
	"claude": {
		{"local", words{"优先本机：", "Local first. "}, words{"读取最新状态栏或 /usage 缓存", "Use a recent status line or /usage cache."}},
		{"shield", words{"缺失或过期时：", "Fallback. "}, words{"在 macOS 沙箱中只读查询 Claude Code", "Query Claude Code read-only in a macOS\u00a0sandbox."}},
	},
	"chatgpt":         {{"shield", words{"只读查询：", "Read-only. "}, words{"通过 Codex 查询额度，查询前会核对账号", "Ask Codex, once the account matches."}}},
	"google-ai-ultra": {{"database", words{"Antigravity CLI：", "Antigravity CLI. "}, words{"无法核对账号，可能会刷新登录状态", "It may renew its login, and the account cannot be checked."}}},
	"opencode-go":     {{"shield", words{"Go 密钥：", "Go key. "}, words{"仅用于查询用量，Tokenbit 不会保存", "Only used to ask for the usage, never stored."}}},
}

// quotaCard shows the tip of quotaHow: what turning the check on means, or for one
// that is on when it reads, and how it goes where the owner can do something about
// that. It is empty where there is none of that.
func quotaCard(one QuotaSwitch, now time.Time) tipCard {
	c := tipCard{width: checkCardWide}
	if len(one.On) == 0 {
		if len(one.offer) > 0 {
			c.addSteps(one, one.offer[0])
		}
		return c
	}
	state := one.telling()
	if remedy := one.remedy(state); remedy != "" {
		c.add(tipNote(remedy))
	}
	if quotaExplains(state.Code) {
		c.addSteps(one, state.Source)
	}
	read, next := quotaMoments(state, now)
	var times []tipLine
	if !read.IsZero() {
		times = append(times, tipLine{icon: "history", name: Say("上次读取", "Last read"), value: tipMoment(read, now)})
	}
	if !next.IsZero() {
		times = append(times, tipLine{icon: "latest", name: Say("下次查询", "Next check"), value: tipMoment(next, now)})
	}
	c.add(times...)
	return c
}

// addSteps adds how a query goes and how often it is made: what quotaWayTip and
// adapterTip say, with a line for each step.
func (c *tipCard) addSteps(q QuotaSwitch, source quota.Source) {
	every := tipLine{icon: "latest", text: Say("运行期间约每 4 分钟，余量低时每分钟", "While open · ~4 min, 1 min if low"), rank: tipKept}
	if source.Adapter == "" {
		var steps []tipLine
		for _, step := range checkWays[source.Subscription] {
			steps = append(steps, tipLine{icon: step.icon, lead: step.lead.String(), text: step.text.String(), rank: tipKept})
		}
		c.add(steps...)
		c.add(every)
		return
	}
	if says := quotaWayTip(source); says != "" {
		if len([]rune(says)) > checkSaysMuch {
			c.width = checkCardFull
		}
		c.add(tipNote(says))
	}
	if q.readsLocally(source) {
		c.add(tipLine{icon: "local", text: fmt.Sprintf(Say("由适配器 %s 读取本地文件，无需联网", "Read from local files by the adapter %s, without network"), source.Adapter), rank: tipKept})
		return
	}
	c.add(tipLine{icon: "database", text: fmt.Sprintf(Say("由适配器 %s 联网查询", "Asked online by the adapter %s"), source.Adapter), rank: tipKept}, every)
}

// readsLocally reports an adapter that asks nobody.
func (q QuotaSwitch) readsLocally(source quota.Source) bool {
	return slices.ContainsFunc(q.adapters, func(o index.QuotaOfferView) bool { return o.Source() == source && o.LocalOnly })
}
