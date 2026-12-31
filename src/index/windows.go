package index

import (
	"cmp"
	"context"
	"database/sql"
	"slices"
	"strings"
	"time"

	"github.com/jinhuang712/tokenbit/src/meter"
)

type windowQueryOptions struct {
	now     time.Time
	desktop bool
	resets  []meter.Reset
}

type windowSeriesScope struct {
	scope  string
	latest int64
}

type windowSQLFilter struct {
	scopeClause string
	scopeArgs   []any
	poolClause  string
	poolArgs    []any
}

func (r *Report) windows(ctx context.Context, tx *sql.Tx, opts windowQueryOptions) error {
	filter := buildWindowSQLFilter(r.Filter, opts)
	list, err := listWindowScopes(ctx, tx, opts.now, filter)
	if err != nil {
		return err
	}
	if len(list) > 0 {
		if err = r.loadWindowForecasts(ctx, tx, list, filter, opts); err != nil {
			return err
		}
	}
	r.annotateSourceWindowStatus()
	sortReportWindows(r.Windows)
	return nil
}

func buildWindowSQLFilter(f Filter, opts windowQueryOptions) windowSQLFilter {
	if opts.desktop {
		return windowSQLFilter{}
	}
	poolClause, poolArgs := poolFilter(seriesQuery{Filter: f})
	var b strings.Builder
	var args []any
	for _, pair := range [][2]string{{"client", f.Client}, {"profile", f.Profile}} {
		if pair[1] != "" {
			b.WriteString(" AND json_extract(CAST(sample AS TEXT),'$.")
			b.WriteString(pair[0])
			b.WriteString("')=?")
			args = append(args, pair[1])
		}
	}
	return windowSQLFilter{scopeClause: b.String(), scopeArgs: args, poolClause: poolClause, poolArgs: poolArgs}
}

func listWindowScopes(ctx context.Context, tx *sql.Tx, now time.Time, filter windowSQLFilter) ([]windowSeriesScope, error) {
	var b strings.Builder
	b.WriteString(eachScope)
	b.WriteString("SELECT scopes.scope,(SELECT max(stamp) FROM windows WHERE scope=scopes.scope AND stamp<=?")
	b.WriteString(filter.scopeClause)
	b.WriteString(") AS latest FROM scopes WHERE scopes.scope IS NOT NULL AND latest IS NOT NULL")
	b.WriteString(filter.poolClause)
	b.WriteString(" ORDER BY scopes.scope")
	params := append([]any{now.UnixMilli()}, filter.scopeArgs...)
	params = append(params, filter.poolArgs...)
	rows, err := tx.QueryContext(ctx, b.String(), params...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var list []windowSeriesScope
	for rows.Next() {
		var v windowSeriesScope
		if err = rows.Scan(&v.scope, &v.latest); err != nil {
			return nil, err
		}
		list = append(list, v)
	}
	return list, rows.Err()
}

func (r *Report) loadWindowForecasts(ctx context.Context, tx *sql.Tx, list []windowSeriesScope, filter windowSQLFilter, opts windowQueryOptions) error {
	var b strings.Builder
	b.WriteString("SELECT sample,file FROM windows WHERE scope=? AND stamp>=? AND stamp<=?")
	b.WriteString(filter.scopeClause)
	b.WriteString(" ORDER BY stamp DESC,file")
	stmt, err := tx.PrepareContext(ctx, b.String())
	if err != nil {
		return err
	}
	defer func() { _ = stmt.Close() }()
	for _, series := range list {
		sel, err := r.selectScopeSamples(ctx, stmt, series, filter.scopeArgs, opts)
		if err != nil {
			return err
		}
		if len(sel.samples) == 0 {
			continue
		}
		w, keep, err := r.buildForecastWindow(ctx, tx, sel, opts)
		if err != nil {
			return err
		}
		if keep {
			r.Windows = append(r.Windows, w)
		}
	}
	return nil
}

func (r *Report) buildForecastWindow(ctx context.Context, tx *sql.Tx, sel windowSelection, opts windowQueryOptions) (meter.Window, bool, error) {
	w := meter.Forecast(sel.samples, sel.boundary, opts.now)
	if w.Account == "" || !opts.desktop && r.Filter.Account != "" && r.Filter.Account != w.Account {
		return meter.Window{}, false, nil
	}
	w.Key, w.CycleGroup = claimKey(w.Sample, sel.boundary), w.Group()
	if err := isMuted(ctx, tx, &w, sel.boundary); err != nil {
		return meter.Window{}, false, err
	}
	reason := applyAmbiguousWindow(&w, sel)
	r.applyWindowAlerts(&w, reason)
	var err error
	w.CycleBegan, err = cycleBegan(ctx, tx, w.Sample, time.Time{})
	return w, true, err
}

func applyAmbiguousWindow(w *meter.Window, sel windowSelection) string {
	if len(sel.samples) == 1 && sel.agreement.Conflicted() && sel.agreement.First.AsOf.Equal(w.AsOf) {
		w.Used, w.Remaining, w.Fixed = nil, nil, false
		if sel.agreement.ResetConflict {
			w.Reset = time.Time{}
		}
		return "ambiguous_window"
	}
	return sel.reason
}

func (r *Report) applyWindowAlerts(w *meter.Window, reason string) {
	if w.Muted || w.Origin == "local_import" || r.Stale || r.SettingsError || r.ProfilesError || r.Coverage.Pending > 0 {
		w.Alert = false
	}
	if w.Origin == "codex_log" && r.hasIncompleteCodexSource(w.Sample) {
		w.Alert = false
	}
	if reason != "" {
		w.Alert = false
		w.Stale = true
		w.Reason = reason
		w.Risk = false
		w.Exhaust = nil
		w.GapSeconds = 0
		w.Rate = 0
	}
}

func (r *Report) hasIncompleteCodexSource(s meter.Sample) bool {
	for _, src := range r.Sources {
		if src.Client == s.Client && (s.Profile == "" || src.Profile == s.Profile) && (src.Status != "ready" || src.Missing > 0) {
			return true
		}
	}
	return false
}

func (r *Report) annotateSourceWindowStatus() {
	for i, src := range r.Sources {
		r.Sources[i].WindowStatus = sourceWindowStatus(src, r.Windows)
	}
}

func sourceWindowStatus(src Source, windows []meter.Window) string {
	reason := "no_account_snapshot"
	switch src.Status {
	case "disabled", "restricted", "not_found", "empty":
		reason = src.Status
	}
	for _, w := range windows {
		// A quota that an adapter read with the login of this tool is not its own.
		owner, _, _ := meter.ParseExtID(w.Subscription)
		if w.Client != src.Client || w.Profile != src.Profile || owner != src.Adapter {
			continue
		}
		if !w.Stale {
			return "observed"
		}
		reason = "expired"
	}
	return reason
}

const (
	windowRankFreshRisk = iota
	windowRankFresh
	windowRankStaleRisk
	windowRankStale
)

func windowSortRank(w meter.Window) int {
	switch {
	case !w.Stale && w.Risk:
		return windowRankFreshRisk
	case !w.Stale:
		return windowRankFresh
	case w.Risk:
		return windowRankStaleRisk
	default:
		return windowRankStale
	}
}

func sortReportWindows(windows []meter.Window) {
	slices.SortStableFunc(windows, func(a, b meter.Window) int {
		if order := cmp.Compare(windowSortRank(a), windowSortRank(b)); order != 0 {
			return order
		}
		if a.Risk {
			return compareTimePtr(a.Exhaust, b.Exhaust)
		}
		if a.Stale {
			return b.AsOf.Compare(a.AsOf)
		}
		return compareFloatPtr(a.Remaining, b.Remaining)
	})
}

func compareTimePtr(a, b *time.Time) int {
	switch {
	case a == nil && b == nil:
		return 0
	case a == nil:
		return 1
	case b == nil:
		return -1
	default:
		return a.Compare(*b)
	}
}

func compareFloatPtr(a, b *float64) int {
	switch {
	case a == nil && b == nil:
		return 0
	case a == nil:
		return 1
	case b == nil:
		return -1
	default:
		return cmp.Compare(*a, *b)
	}
}
