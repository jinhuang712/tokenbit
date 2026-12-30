package pages

import (
	"fmt"
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/tokenbit/src/index"
	"github.com/jinhuang712/tokenbit/src/meter"
)

// configEmpty stands in the place of the plans while none was found: what can be
// found, how, and the switches of the tools that are here already.
func configEmpty(v *Screen) {
	catalog := v.Catalog.OrBuiltin()
	ui.Column().Style(s.Width(s.Fill), s.Shrink(0), s.Gap(7)).Children(func() {
		pnText(Say("本机暂未发现任何订阅", "No plan found on this computer yet"), 13.5, pnSub)
		pnText(Say("支持 ", "Supported plans include ")+strings.Join(knownPlans(catalog), Say("、", ", ")), pnNoteText, pnMute)
		pnText(Say("登录并使用其中任一工具后重新扫描。发现订阅不会自动开启查询", "Sign in to one of these tools and use it, then scan again. Finding a plan turns nothing on"), pnNoteText, pnMute)
	})
	pnSpace(10)
	scanAgain(v)
	likely := likelySwitches(v)
	if len(likely) == 0 {
		return
	}
	pnSpace(22)
	pnText(Say("已检测到以下工具，如有对应订阅可直接开启", "These tools are here. If you have the plan, turn its check on"), pnNoteText, pnMute)
	pnSpace(6)
	for _, one := range likely {
		row := quotaSwitchRow(v, one)
		row.middle = configText{} // no plan, no billing day
		row.draw()
	}
}

// checkable are the plans that Tokenbit can check by itself on this computer.
func checkable(catalog meter.Catalog) []meter.SubscriptionDescriptor {
	return slices.DeleteFunc(slices.Clone(catalog.Subscriptions), func(d meter.SubscriptionDescriptor) bool {
		client, _ := quotaClient(catalog, d.ID)
		return client == ""
	})
}

// knownPlans names those plans, each with its tool where that has another name.
func knownPlans(catalog meter.Catalog) []string {
	var out []string
	for _, d := range checkable(catalog) {
		name, tool := SubscriptionName(d.ID), pnClientName(d.QuotaClient)
		if !strings.Contains(name, tool) {
			name = fmt.Sprintf(Say("%s（%s）", "%s (%s)"), name, tool)
		}
		out = append(out, name)
	}
	return out
}

// likelySwitches has a switch for each plan whose tool is here, although nothing
// shows that there is such a plan.
func likelySwitches(v *Screen) []QuotaSwitch {
	w := *v
	w.Found = nil
	for _, d := range checkable(v.Catalog.OrBuiltin()) {
		w.Found = append(w.Found, index.Found{Subscription: d.ID})
	}
	return slices.DeleteFunc(QuotaSwitches(&w), func(one QuotaSwitch) bool { return len(one.On) == 0 && len(one.offer) == 0 })
}

// scanAgain is the refresh of the sidebar with a name of its own, and the time of
// the last scan that was kept.
func scanAgain(v *Screen) {
	if v.Refresh == nil && v.Checked.IsZero() {
		pnFocus.skip()
		return
	}
	ui.Row().Style(s.Shrink(0), s.Height(pnNoteHeight), s.Align(s.Center), s.Gap(12)).Children(func() {
		if v.Refresh == nil {
			pnFocus.skip()
		} else {
			scanButton()
		}
		if !v.Checked.IsZero() {
			pnText(Say("上次扫描 ", "Last scan ")+pnStamp(v.Checked, pnNow(v)), pnNoteText, pnMute).Style(s.FontFeatures(pnDigits))
		}
	})
}

func scanButton() {
	noteButton(ui.Row().Label(Say("重新扫描", "Scan again")), pnSide.refresh, func() {
		ui.Dynamic(func() {
			name := Say("重新扫描", "Scan again")
			if pnRefreshing.Get() {
				name = Say("正在扫描…", "Scanning…")
			}
			pnText(name, pnNoteText, pnInk).Style(s.NoWrap(true))
		})
	})
}
