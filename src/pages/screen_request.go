package pages

import (
	"time"

	"github.com/jinhuang712/tokenbit/src/index"
)

// Request is what a page asks the index.
func Request(v Selection, now time.Time) index.Request {
	if v.Page == "economics" {
		// It shows every subscription, whichever one is picked.
		return index.Request{Command: "economics", Inferred: true, BillingCycle: v.BillingCycle, Desktop: true, Now: now}
	}
	if v.Period == periodQuota && v.ranged() {
		if v.CycleGroup == "" {
			return index.Request{Command: "windows", Desktop: true, Now: now}
		}
		return index.Request{CycleGroup: v.CycleGroup, CycleBack: v.Back, Group: "model",
			Command: selectionCommand(v.Page), Speeds: v.View == viewSpeed, Desktop: true, Now: now}
	}
	from, until := selectionTimeRange(v, now)
	cmd := selectionCommand(v.Page)
	f := v.planFilter()
	if cmd == "models" {
		until = until.Truncate(time.Millisecond)
		f.Group = "model"
	}
	if pnIsOverview(v.Page) && f.Subscription != "" {
		f.Group = "model" // Only a single subscription includes its model table.
	}
	f.From, f.Until = &from, &until

	return index.Request{
		Speeds:        v.View == viewSpeed,
		BillingPeriod: v.Period == periodMonth && (cmd == "" || cmd == "models"),
		BillingCycle:  v.Back,
		TodayChart:    v.todayChart(),
		Command:       cmd, Filter: f, Desktop: true, Now: now,
	}
}

func selectionTimeRange(v Selection, now time.Time) (time.Time, time.Time) {
	if v.Page == "report" {
		return index.WeekRange(now, v.Week)
	}
	at := v.at(now)
	return at.from, at.until
}

func selectionCommand(page string) string {
	if page == "config" {
		return "discover"
	}
	return page
}

func (v Selection) planFilter() index.Filter {
	brands := v.Subscription.With()
	f := index.Filter{
		Subscription: brands.One(),
		Inferred:     v.Subscription.Any(), // also what only the client points to
	}
	if brands.Count() > 1 {
		f.Subscriptions = string(brands)
	}
	if v.ranged() && v.Account != "" {
		f.PickAccount(f.Subscription, v.Account)
	}
	return f
}
