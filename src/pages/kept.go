package pages

import "github.com/egoist/mygo/ui"

// keeper holds what the reader picked while a page shows that has no use for
// it: the range, the filter that the settings put aside, and the period of the
// ledger and of the report. The Selection of such a page is without them, since
// its figures are the same, and the next page that has them takes them up again.
type keeper struct {
	window  *ui.Context
	plan    AccountKey // one detail to return to from another page
	list    *ui.ScrollState
	picked  bool      // the reader chose the range, which then holds on every page
	at      timeRange // of the last page that has one
	filters Subs      // service filters survive a visit to the unfiltered overview
	week    int
	cycle   int
}

// in begins anew in a window that brought none.
func (k *keeper) in(window *ui.Context) *keeper {
	if k.window != window {
		return &keeper{window: window}
	}
	return k
}

// note takes in the page that shows, however the reader came to it.
func (k *keeper) note(sel Selection) {
	k.notePlan(sel)
	switch {
	case sel.ranged():
		if !k.holds(sel.timeRange) {
			k.at, k.picked = sel.timeRange, sel.timeRange != sel.defaultRange()
		}
	case sel.Page == "report":
		k.week = sel.Week
	case sel.Page == "economics":
		k.cycle = sel.BillingCycle
	}
}

// Only an explicitly selected plan changes what the analysis pages show.
// The overview itself has no filter, even when analysis keeps several.
func (k *keeper) notePlan(sel Selection) {
	switch {
	case pnIsOverview(sel.Page) || sel.Page == "models" && sel.Account != "":
		k.plan = AccountKey{sel.Subscription.One(), sel.Account}
		if sel.Subscription.Any() {
			k.filters = sel.Subscription
		}
	case sel.Page != "config":
		k.filters = sel.Subscription
		if sub := k.filters.One(); sub != k.plan.Subscription {
			if k.at.Period == periodQuota {
				k.drop()
			}
			k.plan = AccountKey{Subscription: sub}
		}
	}
}

// Explicitly clearing the sidebar also clears the filter kept for analysis.
func (k *keeper) clearFilters(sel Selection) Selection {
	k.filters = ""
	if k.at.Period == periodQuota {
		k.drop()
	}
	if sel.Period == periodQuota {
		sel.timeRange = usualRange(sel.Page)
	}
	sel.Subscription, sel.Account = "", ""
	return sel
}

// An account without a live window falls back to the last seven days.
// That fallback is not a choice to override the next account's own cycle.
func (sel Selection) defaultRange() timeRange {
	if sel.Account != "" {
		return lastDays(pnDaysInWeek)
	}
	return usualRange(sel.Page)
}

func (k *keeper) pick(r timeRange) { k.at, k.picked = r, true }

// drop has each page open with its usual range again.
func (k *keeper) drop() { k.picked = false }

// holds reports a range that the reader chose, and not one that a page opened
// with by itself.
func (k *keeper) holds(r timeRange) bool { return k.picked && k.at == r }

// rangeOf is the range that a page opens with: the one that the reader chose, or
// else its own usual one.
func (k *keeper) rangeOf(page string) timeRange {
	if k.picked {
		return k.at
	}
	return usualRange(page)
}

// page is what the link to a page leads to. The page that shows stays as it is.
func (k *keeper) page(sel Selection, page string) Selection {
	if pnIsOverview(page) && pnIsOverview(sel.Page) {
		if sel.Period == periodQuota {
			return Selection{}
		}
		return Selection{timeRange: sel.timeRange}
	}
	if sel.Page == page {
		return sel
	}
	to := Selection{Page: page, Subscription: k.filters}
	if pnIsOverview(page) {
		to.Subscription, to.Account = Subs(k.plan.Subscription), k.plan.Account
	}
	switch {
	case to.ranged():
		to.timeRange = to.defaultRange()
		if k.picked {
			to.timeRange = k.at
		}
		if to.Period == periodQuota {
			to.Account, to.Subscription = k.plan.Account, Subs(k.plan.Subscription)
		}
	case page == "report":
		to.Week = k.week
	case page == "economics":
		to.BillingCycle = k.cycle
	case page == "config":
		to.Subscription = "" // it has nothing to filter
	}
	return to
}
