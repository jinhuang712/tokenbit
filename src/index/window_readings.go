package index

import (
	"context"
	"database/sql"
	"encoding/json"
	"slices"
	"strings"
	"time"

	"github.com/jinhuang712/tokenbit/src/meter"
)

type windowReading struct {
	meter.Sample
	file, unavailable string
	authenticated     bool
}

type windowSelection struct {
	samples   []meter.Sample
	firstFile string
	reason    string
	boundary  time.Time
	agreement meter.WindowAgreement
	closed    bool // an older reading belongs to another window or contradicts
}

// selectScopeSamples gathers the readings that the forecast of one window
// rests on: those of the last hour and the one that the recent pace starts at.
func (r *Report) selectScopeSamples(ctx context.Context, stmt *sql.Stmt, s windowSeriesScope, scopeArgs []any, opts windowQueryOptions) (windowSelection, error) {
	readings, err := r.readScopeWindowReadings(ctx, stmt, s, scopeArgs, opts.now)
	if err != nil {
		return windowSelection{}, err
	}
	sel := selectWindowSamples(readings, opts.now, opts.resets)
	if len(sel.samples) > 0 {
		err = r.reachBack(ctx, stmt, &sel, s.scope, scopeArgs)
	}
	return sel, err
}

func (r *Report) readScopeWindowReadings(ctx context.Context, stmt *sql.Stmt, s windowSeriesScope, scopeArgs []any, now time.Time) ([]windowReading, error) {
	params := append([]any{s.scope, s.latest - time.Hour.Milliseconds(), s.latest}, scopeArgs...)
	records, err := stmt.QueryContext(ctx, params...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = records.Close() }()
	var readings []windowReading
	for records.Next() {
		item, ok, err := r.scanWindowReading(records, now)
		if err != nil {
			return nil, err
		}
		if ok {
			readings = append(readings, item)
		}
	}
	if err = records.Err(); err != nil {
		return nil, err
	}
	sortWindowReadings(readings)
	return readings, nil
}

// reachBack adds the reading that the recent pace is measured from. For a week
// it lies a day back, far outside the hour that the others cover, and one is
// enough.
func (r *Report) reachBack(ctx context.Context, stmt *sql.Stmt, sel *windowSelection, scope string, scopeArgs []any) error {
	s := sel.samples[0]
	edge := s.AsOf.Add(-s.RecentSpan())
	if sel.closed || !s.Fixed || s.Reset.IsZero() || !sel.oldest().After(edge) {
		return nil
	}
	params := append([]any{scope, s.Opened(sel.boundary).UnixMilli(), edge.UnixMilli()}, scopeArgs...)
	records, err := stmt.QueryContext(ctx, params...)
	if err != nil {
		return err
	}
	defer func() { _ = records.Close() }()
	for sel.oldest().After(edge) && records.Next() {
		item, ok, err := r.scanWindowReading(records, s.AsOf)
		if err != nil {
			return err
		}
		if ok && !sel.appendOlder(item) {
			break
		}
	}
	return records.Err()
}

func (r *Report) scanWindowReading(records *sql.Rows, now time.Time) (windowReading, bool, error) {
	var data []byte
	var file string
	if err := records.Scan(&data, &file); err != nil {
		return windowReading{}, false, err
	}
	var a meter.Sample
	if err := json.Unmarshal(data, &a); err != nil {
		return windowReading{}, false, err
	}
	if a.AsOf.After(now) || !a.Valid() {
		return windowReading{}, false, nil
	}
	a.Origin = originOf(a, file == "local")
	unavailable := r.unavailable(a, file, now)
	authenticated := a.Origin == "codex_rpc" && strings.HasPrefix(file, "quota:") && unavailable == "" && a.Fresh(now)
	return windowReading{Sample: a, file: file, unavailable: unavailable, authenticated: authenticated}, true, nil
}

// originOf fills in what an earlier version left out of the readings from the
// logs of Codex. A reading of an adapter without an origin is none of these.
func originOf(a meter.Sample, local bool) string {
	_, _, ext := meter.ParseExtID(a.Subscription)
	switch {
	case local:
		return "local_import"
	case a.Origin == "" && !ext:
		return "codex_log"
	}
	return a.Origin
}

func sortWindowReadings(readings []windowReading) {
	// The index stores millisecond timestamps. Use the original time to
	// distinguish nearby samples and prefer an authenticated RPC on a tie.
	slices.SortStableFunc(readings, func(a, b windowReading) int {
		if order := b.AsOf.Compare(a.AsOf); order != 0 {
			return order
		}
		if a.authenticated != b.authenticated {
			if a.authenticated {
				return -1
			}
			return 1
		}
		return 0
	})
}

func selectWindowSamples(readings []windowReading, now time.Time, resets []meter.Reset) windowSelection {
	var sel windowSelection
	for _, item := range readings {
		if !sel.add(item, now, resets) {
			sel.closed = true
			break
		}
	}
	return sel
}

func (sel *windowSelection) oldest() time.Time { return sel.samples[len(sel.samples)-1].AsOf }

func (sel *windowSelection) add(item windowReading, now time.Time, resets []meter.Reset) bool {
	if len(sel.samples) == 0 {
		sel.start(item, item.unavailable, now, resets)
		return true
	}
	if sel.reason != "" && !sel.agreement.Conflicted() && item.Origin != "local_import" && item.Fresh(now) && item.unavailable == "" {
		sel.samples = sel.samples[:0]
		sel.start(item, "", now, resets)
		return true
	}
	return sel.appendOlder(item)
}

func (sel *windowSelection) start(item windowReading, reason string, now time.Time, resets []meter.Reset) {
	sel.firstFile = item.file
	sel.reason = reason
	sel.boundary = item.LatestReset(resets, now).At
	if item.AsOf.Before(sel.boundary) {
		sel.reason = "awaiting_reset_observation"
	}
	sel.agreement = meter.WindowAgreement{}
	sel.agreement.Add(item.Sample)
	sel.samples = append(sel.samples, item.Sample)
}

func (sel *windowSelection) appendOlder(item windowReading) bool {
	a := item.Sample
	if a.AsOf.Before(sel.boundary) {
		return false
	}
	if a.Origin != sel.samples[0].Origin || a.Profile != sel.samples[0].Profile || strings.HasPrefix(item.file, "quota:") && item.file != sel.firstFile {
		return true
	}
	prior := sel.samples[len(sel.samples)-1]
	if prior.AsOf.Equal(a.AsOf) {
		sel.agreement.Add(a)
		if len(sel.samples) > 1 && (sel.agreement.Conflicted() || !meter.SameWindowReset(a.Reset, sel.samples[0].Reset)) {
			// Do not fit a trend using a contradictory older observation.
			sel.samples = sel.samples[:len(sel.samples)-1]
			return false
		}
		return true
	}
	if sel.agreement.Conflicted() || !meter.SameWindowReset(a.Reset, sel.samples[0].Reset) {
		return false
	}
	a.Reset = sel.samples[0].Reset
	sel.agreement = meter.WindowAgreement{}
	sel.agreement.Add(item.Sample)
	sel.samples = append(sel.samples, a)
	return true
}
