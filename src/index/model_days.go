package index

import (
	"context"
	"database/sql"
	"strings"
	"time"
)

// hourlyDays is how many days a range has at the most for its charts to show
// hours.
const hourlyDays = 2

// hourly reports a range whose charts show hours. Two days have 47 or 49 of
// them when the clock changes. A range that counts back from now begins on a
// whole second, so a part of one more is not too long.
func hourly(from, until time.Time) bool {
	longest := from.AddDate(0, 0, hourlyDays)
	if even := from.Add(hourlyDays * hoursPerDay * time.Hour); even.After(longest) {
		longest = even
	}
	return until.Sub(longest) < time.Second
}

// chartFilter is the range of the charts alone. It is the one of the figures,
// but for today, whose chart goes back into yesterday.
func (r *Report) chartFilter(q Request) Filter {
	f := r.Filter
	if !q.TodayChart || !r.Hourly || f.From == nil {
		return f
	}
	start := ChartStart(*f.From, q.Now.Local())
	f.From = &start
	return f
}

// modelDays sums the tokens of each model by quarter hour, which the reader
// joins into the hours or days of its own clock.
func (r *Report) modelDays(ctx context.Context, tx *sql.Tx, q Request) error {
	clause, args := r.chartFilter(q).clause()
	var b strings.Builder
	b.WriteString("SELECT stamp/900000*900000 AS bucket,model,sum(total) FROM ledger")
	b.WriteString(clause)
	b.WriteString(" GROUP BY bucket,model HAVING sum(total)>0 ORDER BY bucket,model")
	rows, err := tx.QueryContext(ctx, b.String(), args...)
	if err != nil {
		return err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var g Group
		var stamp int64
		if err := rows.Scan(&stamp, &g.Model, &g.Total); err != nil {
			return err
		}
		g.Last = time.UnixMilli(stamp).UTC()
		r.ModelDays = append(r.ModelDays, g)
	}
	return rows.Err()
}

// rangeUsage reads the range of the charts alone, to its very ends, so that a
// chart adds up to the figures beside it. Those of a subscription also have
// their requests, output and cache reads.
func (r *Report) rangeUsage(ctx context.Context, tx *sql.Tx, q Request) (err error) {
	f := r.chartFilter(q)
	if f.hasSubscriptionFilter() {
		r.Usage, err = usageTrend(ctx, tx, f)
	} else {
		r.Usage, err = trend(ctx, tx, f)
	}
	return err
}

// usageTrend counts as the totals do, by quarter hour and client.
func usageTrend(ctx context.Context, tx *sql.Tx, f Filter) ([]Group, error) {
	clause, args := f.clause()
	var b strings.Builder
	b.WriteString(`SELECT stamp/900000*900000 AS bucket,coalesce(client,'') AS tool,
 sum(measured),sum(total),sum(output),sum(cached*comparable),sum(input*comparable) FROM ledger`)
	b.WriteString(clause)
	b.WriteString(" GROUP BY bucket,tool HAVING sum(measured)>0 OR sum(total)!=0 ORDER BY bucket,tool")
	rows, err := tx.QueryContext(ctx, b.String(), args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []Group
	for rows.Next() {
		var g Group
		var stamp int64
		if err := rows.Scan(&stamp, &g.Client, &g.Count, &g.Total, &g.Output, &g.Cached, &g.Denominator); err != nil {
			return nil, err
		}
		g.Last = time.UnixMilli(stamp).UTC()
		out = append(out, g)
	}
	return out, rows.Err()
}

// allDays reads every day on record, for the activity and for the calendar
// that a range is picked from.
func (r *Report) allDays(ctx context.Context, tx *sql.Tx) (err error) {
	f := r.Filter
	f.Group, f.From, f.Until = "hour", nil, nil
	r.Days, err = trend(ctx, tx, f)
	return err
}
