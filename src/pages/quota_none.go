package pages

import (
	"cmp"
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// pnNoQuota offers one clearly scoped check, links to Settings when more
// choices are needed, or explains why there is no reading.
func pnNoQuota(v *Screen, nav func(Selection)) {
	why := noQuota(v)
	ui.Row().Style(s.Width(s.Fill), s.Height(24), s.Align(s.Center), s.Gap(12)).Children(func() {
		pnText(Say("暂无额度数据", "No quota readings"), 13, pnMute).Style(s.NoWrap(true), s.Shrink(0))
		if why.check != nil {
			q := why.check
			pnText(quotaWay(q.offer[0]), 12, pnSub).Style(pnFit)
			pnLink(Say("授权并开启自动查询", "Allow automatic quota checks"), func() { v.QuotaAction(q.TurnOnActions()...) })
			return
		}
		if why.leads {
			pnLink(Say("前往「配置」开启自动查询", "Turn on the checks in Settings"), func() { nav(Selection{Page: "config"}) })
			return
		}
		ink := pnMute
		if why.warns {
			ink = pnWarn
		}
		pnText(why.text, 12, ink).Style(pnFit)
		if why.warns {
			pnLink(Say("查看配置", "Open Settings"), func() { nav(Selection{Page: "config"}) })
		}
	})
	if why.check != nil {
		// Show the provider's scope before consent. The second line of
		// the settings tip is the polling schedule.
		src := why.check.offer[0]
		detail := quotaWayTip(src)
		scope, _, _ := strings.Cut(detail, "\n")
		if scope != "" {
			pnText(scope, 12, pnMute).Style(s.Width(s.Fill)).Tooltip(detail)
		}
	}
}

// quotaGap is why there is no reading.
type quotaGap struct {
	check *QuotaSwitch
	text  string
	warns bool
	leads bool // a switch of the settings can do something about it
}

func noQuota(v *Screen) quotaGap {
	picked := v.Select.Subscription
	if blocked := quotaBlocked(v, picked); blocked != "" {
		return quotaGap{text: blocked}
	}
	switches := QuotaSwitches(v)
	if picked.Any() {
		switches = slices.DeleteFunc(switches, func(q QuotaSwitch) bool { return !picked.Has(q.Sub) })
	}
	if i := slices.IndexFunc(switches, func(q QuotaSwitch) bool { return len(q.On) > 0 }); i >= 0 {
		state := switches[i].telling()
		if quotaFails(state) {
			return quotaGap{text: stateMessage(state), warns: true}
		}
		return quotaGap{text: Say("已开启自动查询，等待第一次读数", "Checks are on, waiting for the first reading")}
	}
	offers := slices.DeleteFunc(slices.Clone(switches), func(q QuotaSwitch) bool { return len(q.offer) == 0 })
	if len(offers) == 1 && offers[0].canStartHere(v) {
		return quotaGap{check: &offers[0]}
	}
	if len(offers) > 0 {
		return quotaGap{leads: true}
	}
	why := ""
	for _, one := range switches {
		why = cmp.Or(why, one.blocked)
	}
	return quotaGap{text: cmp.Or(why, Say("尚未发现可以查询额度的订阅", "No plan to check has been found yet"))}
}

// Multiple bindings, adapter grants and changed credentials need the
// additional detail on the Settings page before the owner can decide.
func (q QuotaSwitch) canStartHere(v *Screen) bool {
	if v.QuotaAction == nil || len(q.offer) != 1 || q.stopped != "" || q.broken {
		return false
	}
	src := q.offer[0]
	return src.Adapter == "" && src.Client != "opencode" && quotaWay(src) != ""
}
