package index

import (
	"cmp"
	"context"
	"database/sql"
	"slices"
	"time"

	"github.com/jinhuang712/tokenbit/src/meter"
)

// keptReadings has the readings of the scopes that one answer asked for. The
// parts of an answer ask for the same ones over different times, and there are
// tens of thousands for a busy login. Nobody may change them.
type keptReadings struct {
	from, until int64 // in milliseconds, for every scope
	scopes      map[string]map[seriesKey][]meter.Sample
}

// keepReadings covers the time of the report, and that of the estimates in it.
func (r *Report) keepReadings(now time.Time) *keptReadings {
	f := r.Filter
	from := *f.From
	if before := now.AddDate(0, 0, -evidenceDays); f.Until.Equal(now) && before.Before(from) && (f.Subscription != "" || r.Economics.Basis != rangeCustom) {
		from = before
	}
	return &keptReadings{from.UnixMilli(), f.Until.UnixMilli(), map[string]map[seriesKey][]meter.Sample{}}
}

// read has the readings of a scope in a range. It goes to the database for one
// that is not kept.
func (k *keptReadings) read(ctx context.Context, stmt *sql.Stmt, sc scopeCount, from, until int64) (map[seriesKey][]meter.Sample, error) {
	if k == nil || from < k.from || until > k.until {
		return scanPoolReadingGroups(ctx, stmt, sc, from, until)
	}
	all, ok := k.scopes[sc.scope]
	if !ok {
		var err error
		if all, err = scanPoolReadingGroups(ctx, stmt, sc, k.from, k.until); err != nil {
			return nil, err
		}
		k.scopes[sc.scope] = all
	}
	groups := make(map[seriesKey][]meter.Sample, len(all))
	for key, list := range all {
		first := func(ms int64) int {
			i, _ := slices.BinarySearchFunc(list, ms, func(s meter.Sample, ms int64) int { return cmp.Compare(s.AsOf.UnixMilli(), ms) })
			return i
		}
		if lo, hi := first(from), first(until); lo < hi {
			groups[key] = list[lo:hi:hi]
		}
	}
	return groups, nil
}
