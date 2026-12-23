package pages

import (
	"time"

	"github.com/jinhuang712/tokenbit/src/index"
)

// Request is what a page asks the index.
func Request(v Selection, now time.Time) index.Request {
	if v.Page == "economics" {
		// It shows every subscription, whichever one is picked.
		return index.Request{Command: "economics", Inferred: true, Cycle: v.Cycle, Desktop: true, Now: now}
	}
	from, until := selectionTimeRange(v, now)
	cmd := selectionCommand(v.Page)
	f := index.Filter{
		From: &from, Until: &until, Subscription: v.Subscription,
		Inferred: v.Subscription != "", // also what only the client points to
	}
	if cmd == "models" {
		until = until.Truncate(time.Millisecond)
		f.Group = "model"
	}
	if pnIsOverview(v.Page) && v.Subscription != "" {
		f.Group = "model" // the models of one subscription come with its totals
	}
	return index.Request{
		Speeds:        v.View == viewSpeed,
		BillingPeriod: v.Period == periodMonth && (cmd == "" || cmd == "models"),
		Cycle:         v.Back,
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
