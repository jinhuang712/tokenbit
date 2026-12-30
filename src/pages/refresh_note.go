package pages

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/jinhuang712/tokenbit/src/quota"
)

// What a refresh came to. That it is over says nothing about its result, so this
// goes by the readings that came back, and by the checks without one.

// refreshFacts are taken from the checks that are on.
type refreshFacts struct {
	read                   time.Time // the newest reading of a quota
	failed, partial, waits []string  // the plans of such checks
}

func refreshFactsOf(v *Screen) refreshFacts {
	var out refreshFacts
	for _, state := range v.Quota {
		if !state.Enabled {
			continue
		}
		if read, _ := quotaMoments(state, pnNow(v)); read.After(out.read) {
			out.read = read
		}
		out.sort(state)
	}
	return out
}

func (f *refreshFacts) sort(state quota.State) {
	name := SubscriptionName(state.Subscription)
	switch {
	case state.Code == "partial_response":
		f.partial = append(f.partial, name)
	case quotaWaits(state.Code):
		f.waits = append(f.waits, name)
	case quotaFails(state):
		f.failed = append(f.failed, name)
	}
}

// lines say when a quota was last read, and which plans have no whole reading.
func (f refreshFacts) lines(now time.Time) string {
	var read string
	if !f.read.IsZero() {
		read = Say("最近读取额度 ", "Quota last read ") + pnStamp(f.read, now)
	}
	return joinLines(read,
		plansText(words{"查询未成功：%s", "Check failed: %s"}, f.failed),
		plansText(words{"仅返回部分额度：%s", "Only some windows: %s"}, f.partial),
		plansText(words{"等待工具更新：%s", "Waiting for the tool: %s"}, f.waits))
}

// plansText names each plan once, and how many of its checks it is about.
func plansText(says words, plans []string) string {
	if len(plans) == 0 {
		return ""
	}
	var names []string
	for _, plan := range plans {
		n := len(slices.DeleteFunc(slices.Clone(plans), func(one string) bool { return one != plan }))
		if n > 1 {
			plan = fmt.Sprintf("%s ×%d", plan, n)
		}
		if !slices.Contains(names, plan) {
			names = append(names, plan)
		}
	}
	return fmt.Sprintf(says.String(), strings.Join(names, Say("、", ", ")))
}
