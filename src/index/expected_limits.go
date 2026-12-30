package index

import (
	"context"
	"database/sql"
	"slices"
	"strings"
	"time"

	"github.com/jinhuang712/tokenbit/src/meter"
)

// modelMixDays is how far back the models of a plan are looked up. It is
// longer than a period, since the plan may be used mostly on other machines.
const modelMixDays = 90

// planLimits are the published limits of a plan for the models in use.
type planLimits struct {
	month  float64
	models []string
	gauge  *meter.Window // the running month, nil without a reading
}

// limits looks up what the plan of a subscription publishes. Each model has
// a limit of its own and all of them draw on one allowance, so the worth of
// the whole follows the mix of models that this machine used. Limits change,
// so a period that is over has none. They are for a full month, so a custom
// range has none either.
func (r *Report) limits(ctx context.Context, tx *sql.Tx, q Request, p meter.Preferences, span period) (*planLimits, error) {
	f := r.Filter
	plan := p.Plans[f.Subscription]
	custom := r.Economics != nil && r.Economics.Basis == rangeCustom
	gauge, known := r.planGauge(f, q.Now)
	if custom || !known || !span.running(q.Now) || !meter.ValidPlan(f.Subscription, plan) {
		return nil, nil
	}
	recent := period{q.Now.AddDate(0, 0, -modelMixDays), q.Now}
	mix, err := modelMix(ctx, tx, recent.bound(f, q.Now))
	if err != nil {
		return nil, err
	}
	l := &planLimits{gauge: gauge}
	var spent, share float64
	for _, m := range mix {
		limit, ok := meter.GoMonthlyLimit(plan, m.model)
		if !ok {
			continue
		}
		spent += m.nano
		share += m.nano / limit
		l.models = append(l.models, m.model)
	}
	if share == 0 {
		return nil, nil
	}
	l.month = spent / share
	return l, nil
}

// planGauge is the monthly reading that goes with the limits, and whether the
// limits hold for the filter. The plan is recorded for the subscription, so it
// is that of a picked account only with a reading of its own month, and when no
// other account of the subscription was ever read.
func (r *Report) planGauge(f Filter, now time.Time) (gauge *meter.Window, known bool) {
	gauge = r.monthlyGauge(f, now)
	picked := f.accountList(f.Subscription)
	if len(picked) == 0 {
		return gauge, true
	}
	others := slices.ContainsFunc(r.Windows, func(w meter.Window) bool {
		return w.Subscription == f.Subscription && w.Account != picked[0]
	})
	return gauge, gauge != nil && len(picked) == 1 && !others
}

type modelSpend struct {
	model string
	nano  float64
}

// modelMix lists the priced usage by model, the largest first.
func modelMix(ctx context.Context, tx *sql.Tx, f Filter) ([]modelSpend, error) {
	// planGauge has verified the sole account. Include requests without
	// an owner even before its first reading, but never another owner's.
	picked := f.accountList(f.Subscription)
	f.accounts = ""
	clause, args := f.clause()
	var q strings.Builder
	q.WriteString("SELECT model,sum(nano) FROM ledger")
	q.WriteString(clause)
	if len(picked) == 1 {
		q.WriteString(" AND " + requestOwner + " IN ('',?)")
		args = append(args, picked[0])
	}
	q.WriteString(" AND measured AND nano>0 GROUP BY model ORDER BY sum(nano) DESC")
	rows, err := tx.QueryContext(ctx, q.String(), args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []modelSpend
	for rows.Next() {
		var m modelSpend
		if err := rows.Scan(&m.model, &m.nano); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// monthlyGauge is the newest reading of the month that is running. One from
// before a confirmed reset tells of another month.
func (r *Report) monthlyGauge(f Filter, now time.Time) *meter.Window {
	var best *meter.Window
	for i, w := range r.Windows {
		if w.Subscription != f.Subscription || w.Period != "monthly" || w.Used == nil || w.Reason == "awaiting_reset_observation" || !w.Reset.After(now) || f.Account != "" && w.Account != f.Account {
			continue
		}
		if best == nil || w.AsOf.After(best.AsOf) {
			best = &r.Windows[i]
		}
	}
	return best
}

// period is the month that the reading covers.
func (l *planLimits) period(otherwise period) period {
	if l == nil || l.gauge == nil {
		return otherwise
	}
	start, end := l.gauge.CycleBegan.Local(), l.gauge.Reset.Local()
	if start.IsZero() {
		start = meter.MonthBefore(end)
	}
	return period{start, end}
}

// publish values the period by the limits. The reading counts what every
// machine used, so it goes before the usage that is known here.
func (v *ExpectedValue) publish(l *planLimits) {
	week := l.month * meter.GoWeeklyPart
	v.Basis, v.Models = basisLimits, l.models
	v.WeekUSD, v.PeriodUSD = &week, &l.month
	if l.gauge != nil {
		share := *l.gauge.Used / percentScale
		v.UsedShare, v.QuotaMonth = &share, true
		return
	}
	v.shareUsed()
}
