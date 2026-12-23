package index

import (
	"context"
	"database/sql"
	"strings"
	"time"
)

// DaysShown is how many days a chart of days covers, at the least.
const DaysShown = 30

// chartDays are the first and the last day of the chart beside the figures of
// a range. It ends today while the range is recent, so that the range stands
// among the days around it, and moves back to an older one.
func chartDays(f Filter, now time.Time) (first, last time.Time) {
	last = localDay(now)
	first = last.AddDate(0, 0, 1-DaysShown)
	if f.From == nil || !f.From.Before(first) {
		return first, last
	}
	if f.Until != nil && f.Until.Before(now) {
		last = localDay(f.Until.Add(-time.Nanosecond))
	}
	if first = last.AddDate(0, 0, 1-DaysShown); f.From.Before(first) {
		first = localDay(*f.From)
	}
	return first, last
}

// chartFilter asks for the days of the chart instead of the range.
func (r *Report) chartFilter() Filter {
	f := r.Filter
	until := r.ChartTo.AddDate(0, 0, 1)
	f.From, f.Until = &r.ChartFrom, &until
	return f
}

// modelDays sums the tokens of each model by quarter hour, which the reader
// joins into the days of its own clock.
func (r *Report) modelDays(ctx context.Context, tx *sql.Tx) error {
	clause, args := r.chartFilter().clause()
	var b strings.Builder
	b.WriteString("SELECT stamp/900000*900000 AS bucket,model,sum(total) FROM ledger")
	b.WriteString(clause)
	b.WriteString(" AND measured GROUP BY bucket,model HAVING sum(total)>0 ORDER BY bucket,model")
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

// allDays reads every day on record, for the charts and for the calendar that
// a range is picked from.
func (r *Report) allDays(ctx context.Context, tx *sql.Tx) (err error) {
	f := r.Filter
	f.Group, f.From, f.Until = "hour", nil, nil
	r.Days, err = trend(ctx, tx, f)
	return err
}
