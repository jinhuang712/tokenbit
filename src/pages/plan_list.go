package pages

import (
	"fmt"
	"slices"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (v *Screen) planName(k AccountKey) string {
	title := SubscriptionName(k.Subscription)
	if v.Aliases[k.Account] != "" {
		return title + " · " + v.Aliases[k.Account]
	}
	names := v.accountNames(k.Subscription)
	if n := slices.Index(names.ids, k.Account); n >= 0 && names.common > 1 {
		return fmt.Sprintf("%s %d", title, n+1)
	}
	return title
}

type planRow struct {
	key AccountKey
	quotaWarning
}

// Keep each account next to its siblings, in the order used by their numbers.
// A plan without any known account still leads to the quota setup actions.
func planRows(v *Screen, subs []pnSubItem) []planRow {
	warned := map[AccountKey]quotaWarning{}
	for _, a := range pnAllAccounts(v) {
		var q quotaWarning
		q.add(a.limits()...)
		warned[a.key()] = q
	}
	var rows []planRow
	for _, sub := range subs {
		ids := v.planIDs(sub.sub)
		if len(ids) == 0 {
			rows = append(rows, planRow{AccountKey{Subscription: sub.sub}, sub.quotaWarning})
		}
		for _, id := range ids {
			key := AccountKey{sub.sub, id}
			rows = append(rows, planRow{key, warned[key]})
		}
	}
	if !slices.ContainsFunc(rows, func(row planRow) bool { return row.key.Account != "" }) {
		return nil
	}
	return rows
}

func (v *Screen) planIDs(sub string) []string {
	names := v.accountNames(sub)
	ids := names.ids[:names.common]
	sel := v.at()
	if sel.Account != "" && sel.Subscription.One() == sub && !slices.Contains(ids, sel.Account) {
		ids = append(ids, sel.Account)
	}
	return ids
}

func pnPlanList(v *Screen, subs []pnSubItem, sel Selection, nav func(Selection)) {
	k := pnTime.kept
	if k.list == nil {
		k.list = ui.NewScrollState()
	}
	var rows []planRow
	if pnIsOverview(sel.Page) || sel.Page == "config" {
		rows = planRows(v, subs)
	}
	if len(rows) > 0 {
		pnText(Say("订阅", "Subscriptions"), pnSubHeadText, pnMute).Style(s.Height(pnSubHeadTall), s.Shrink(0), s.Margin(pnSideSection, 0, pnSubHeadGap, pnNavPad))
	} else {
		pnSubHead(sel, nav)
	}
	list := ui.ScrollView().TrackScroll(k.list).Style(s.Width(s.Fill), s.MinHeight(0), pnNoHandle)
	list.Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.Shrink(0), s.Gap(pnSubGap)).Children(func() {
			if len(rows) > 0 {
				pnAccountLinks(v, rows, sel, nav)
				return
			}
			for _, it := range subs {
				name := v.filterName(it.sub, sel)
				pnSubRow(it, name, &sel.Subscription, func() { pnToggleSub(it.sub, sel, nav) })
			}
		})
	})
}

func (v *Screen) filterName(sub string, sel Selection) navName {
	name := navName{SubscriptionName(sub), sel.Subscription.Has(sub)}
	if name.on && sel.Account != "" {
		name.text = v.planName(AccountKey{sub, sel.Account})
	}
	return name
}

func pnAccountLinks(v *Screen, rows []planRow, sel Selection, nav func(Selection)) {
	for _, row := range rows {
		key := row.key
		name := navName{v.planName(key), sel.Subscription == Subs(key.Subscription) && sel.Account == key.Account}
		pnSubRow(pnSubItem{key.Subscription, row.quotaWarning}, name, nil, func() {
			nav(v.choosePlan(sel, key))
		})
	}
}

func (v *Screen) choosePlan(sel Selection, key AccountKey) Selection {
	k := pnTime.kept
	if sel.Page == "config" {
		sel = Selection{timeRange: k.rangeOf("")}
	}
	if sel.Period == periodQuota || !k.picked {
		sel.timeRange = v.planRange(key, sel)
	}
	sel.Subscription, sel.Account = Subs(key.Subscription), key.Account
	return sel
}

// A service filter can reach the overview from analysis or from a plan
// that just received its first quota reading. Never guess between accounts.
func (v *Screen) resolvePlan(to Selection) Selection {
	if to.Account != "" || !to.Subscription.Any() {
		return to
	}
	if to.Subscription.Count() > 1 {
		to.Subscription = ""
		return to
	}
	names := v.accountNames(to.Subscription.One())
	if names.common == 1 {
		to.Account = names.ids[0]
	} else if names.common > 1 {
		to.Subscription = ""
	}
	return to
}
