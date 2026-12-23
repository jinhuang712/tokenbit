package index

import (
	"context"
	"database/sql"
	"strings"
	"time"

	"github.com/jinhuang712/tokenbit/internal/meter"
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
// so a period that is over has none.
func (r *Report) limits(ctx context.Context, tx *sql.Tx, q Request, p meter.Preferences, span period) (*planLimits, error) {
	f := r.Filter
	plan := p.Plans[f.Subscription]
	if !span.running(q.Now) || !meter.ValidPlan(f.Subscription, plan) {
		return nil, nil
	}
	mix, err := modelMix(ctx, tx, period{q.Now.AddDate(0, 0, -modelMixDays), q.Now}.bound(f, q.Now))
	if err != nil {
		return nil, err
	}
	l := &planLimits{gauge: r.monthlyGauge(f, q.Now)}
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

type modelSpend struct {
	model string
	nano  float64
}

// modelMix lists the priced usage by model, the largest first.
func modelMix(ctx context.Context, tx *sql.Tx, f Filter) ([]modelSpend, error) {
	clause, args := f.clause()
	var q strings.Builder
	q.WriteString("SELECT model,sum(nano) FROM ledger")
	q.WriteString(clause)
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

// monthlyGauge is the newest reading of the month that is running.
func (r *Report) monthlyGauge(f Filter, now time.Time) *meter.Window {
	var best *meter.Window
	for i, w := range r.Windows {
		if w.Subscription != f.Subscription || w.Period != "monthly" || w.Used == nil || !w.Reset.After(now) || f.Account != "" && w.Account != f.Account {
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
	end := l.gauge.Reset.Local()
	return period{end.AddDate(0, -1, 0), end}
}

// publish values the period by the limits. The reading counts what every
// machine used, so it goes before the usage that is known here.
func (v *ExpectedValue) publish(l *planLimits) {
	week := l.month * meter.GoWeeklyPart
	v.Basis, v.Models = basisLimits, l.models
	v.WeekUSD, v.PeriodUSD = &week, &l.month
	if l.gauge != nil {
		share := *l.gauge.Used / percentScale
		v.UsedShare = &share
		return
	}
	v.shareUsed()
}
