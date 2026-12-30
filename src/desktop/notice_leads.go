package desktop

import (
	"maps"
	"time"

	"github.com/jinhuang712/tokenbit/src/index"
	"github.com/jinhuang712/tokenbit/src/meter"
	"github.com/jinhuang712/tokenbit/src/pages"
)

// A click on a notice tells no more than its ID, which is a hash. Where each one
// leads is known on the loop, which hands it to the main thread.

// noticeLeads is where the notices about a report lead, by their IDs. These can
// be from an earlier run too.
func noticeLeads(r index.Report) map[string]pages.Destination {
	leads := map[string]pages.Destination{}
	for _, w := range r.Windows {
		if w.Alert || w.Muted { // a notice that was sent mutes its window
			leads[w.Key] = pages.Destination{Subscription: w.Subscription, Account: w.Account, Pool: w.Pool, Minutes: w.Minutes, CycleGroup: w.CycleGroup}
		}
	}
	for _, state := range r.Quota {
		if state.Inventory == nil {
			continue
		}
		for _, expiry := range state.Inventory.Expiries {
			leads[creditKey(state.Account, expiry)] = pages.Destination{Subscription: state.Subscription, Account: state.Account}
		}
	}
	return leads
}

// creditKey is the ID of the notice about resets that expire. An expiry is
// shared across profiles of one account. Its claim is separate from window risk
// alerts.
func creditKey(account string, expiry time.Time) string {
	return meter.Hash("codex-credit-expiry|" + account + "|" + expiry.UTC().Format(time.RFC3339Nano))
}

// tellLeads runs before any notice of the report is sent. A notice can be
// clicked long after its window has started again, so earlier ones stay.
func (d *loop) tellLeads() {
	first, known := d.leads == nil, len(d.leads)
	if first {
		d.leads = map[string]pages.Destination{}
	}
	maps.Copy(d.leads, noticeLeads(d.report))
	if d.learn != nil && (first || len(d.leads) > known) {
		d.learn(maps.Clone(d.leads)) // the main thread has a map of its own
	}
}
