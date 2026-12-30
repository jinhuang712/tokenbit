package index

import (
	"context"
	"database/sql"
	"time"

	"github.com/jinhuang712/tokenbit/src/meter"
)

// A rolling window can go quiet between cycles. Keep its last observed
// interval available to the picker without putting old dates on a live gauge.
func (r *Report) idleCycles(ctx context.Context, tx *sql.Tx, now time.Time, resets []meter.Reset) error {
	for _, w := range r.Windows {
		if w.Origin == "claude_history" || w.Remaining == nil || liveCycle(w, now) {
			continue
		}
		var history Report
		q := Request{CycleGroup: w.CycleGroup, CycleBack: 1, Now: now}
		if err := history.quotaCycle(ctx, tx, q, resets); err != nil {
			return err
		}
		if !history.Cycle.Available {
			continue
		}
		if r.IdleCycles == nil {
			r.IdleCycles = make(map[string]*QuotaCycle)
		}
		r.IdleCycles[w.CycleGroup] = history.Cycle
	}
	return nil
}

func liveCycle(w meter.Window, now time.Time) bool {
	return w.Reset.After(now) && w.Reason != "awaiting_reset_observation" && (w.Fixed || *w.Used > 0)
}
