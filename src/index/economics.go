package index

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"slices"
	"strings"
	"time"

	"github.com/jinhuang712/tokenbit/src/meter"
)

// Economics uses the report's deduplicated ledger totals exactly once.
// Pool views overlap (for example a 5h and a weekly window). Never sum them
// to infer a bill, or treat API equivalence as a cash balance.
type Economics struct {
	DayOverride  int              `json:"billing_day_override,omitempty"`
	Basis        string           `json:"period_basis"`
	Day          int              `json:"billing_day,omitempty"`
	BillingCycle int              `json:"previous_billing_cycles,omitempty"` // how many back, 0 the current one
	End          time.Time        `json:"scheduled_end"`
	Resets       []meter.Reset    `json:"confirmed_resets,omitempty"`
	ResetUSD     *float64         `json:"reset_paid_usd"`
	MissingFees  int              `json:"unpriced_purchases"`
	PaidUSD      *float64         `json:"recorded_spend_usd"`
	Multiple     *float64         `json:"value_multiple"`
	ValueStatus  string           `json:"value_status"`
	Pools        []PoolBudget     `json:"pools"`
	Allowance    *meter.Allowance `json:"model_allowance,omitempty"`
}

// PoolBudget sums up one quota window of an account over the range.
type PoolBudget struct {
	Client          string          `json:"client"`
	Profile         string          `json:"profile,omitempty"`
	Subscription    string          `json:"subscription"`
	Account         string          `json:"account"`
	Pool            string          `json:"pool"`
	Minutes         int64           `json:"window_minutes"`
	Origin          string          `json:"origin"`
	Segments        []BudgetSegment `json:"segments"`
	Consumed        float64         `json:"observed_used_points"`
	Restored        float64         `json:"confirmed_restored_points"`
	Forfeited       float64         `json:"replaced_unused_points"`
	EffectiveUSD    *float64        `json:"estimated_effective_api_usd"`
	EffectiveTokens *float64        `json:"estimated_effective_tokens"`
	Effective       *float64        `json:"effective_points"`
	Utilization     *float64        `json:"observed_utilization"`
}

// BudgetSegment is one uninterrupted part of a quota window and its estimate.
type BudgetSegment struct {
	Start           time.Time `json:"from"`
	End             time.Time `json:"until"`
	First           time.Time `json:"first_observed_at"`
	Last            time.Time `json:"last_observed_at"`
	ResetAt         time.Time `json:"resets_at,omitzero"`
	Reason          string    `json:"opened_by"`
	Samples         int       `json:"observations"`
	Dips            int       `json:"ignored_dips"`
	Active          bool      `json:"active"`
	Stale           bool      `json:"stale"`
	Uncertain       bool      `json:"uncertain_boundary"`
	Opening         *float64  `json:"initial_used_percent"`
	Closing         *float64  `json:"final_used_percent"`
	Usage           Summary   `json:"usage"`
	Basis           string    `json:"usage_basis"`
	Calibration     Summary   `json:"calibration_usage"`
	Status          string    `json:"estimate_status"`
	CapacityTokens  *float64  `json:"estimated_full_tokens"`
	CapacityUSD     *float64  `json:"estimated_full_api_usd"`
	RemainingTokens *float64  `json:"estimated_remaining_tokens"`
	RemainingUSD    *float64  `json:"estimated_remaining_api_usd"`
	PotentialUSD    *float64  `json:"potential_api_usd_with_earned_resets"`
}

// MaxBillingCycleOffset is how many billing cycles back a report can go.
const MaxBillingCycleOffset = 120

// Values of Economics.Basis (period_basis).
const (
	rangeCustom        = "custom"
	rangeBillingCycle  = "billing_cycle"
	rangeCalendarMonth = "calendar_month"
)

func (r *Report) budgetRange(q Request, p meter.Preferences) error {
	f := &r.Filter
	if *f != (Filter{From: f.From, Until: f.Until, Subscription: f.Subscription, Account: f.Account, Inferred: f.Inferred, catalog: f.catalog}) {
		return ErrFilter
	}
	e := &Economics{Basis: rangeCustom, Pools: []PoolBudget{}}
	r.Economics = e
	if (q.GoPlan == "") != (q.GoModel == "") || q.BillingCycle < 0 || q.BillingCycle > MaxBillingCycleOffset {
		return ErrFilter
	}
	if f.From != nil || f.Until != nil {
		if err := applyCustomBudgetRange(q, f, e); err != nil {
			return err
		}
	} else {
		applyBillingCycleRange(q, p, f, e)
	}
	until := e.End
	if until.After(q.Now) {
		until = q.Now
	}
	f.Until = &until
	return nil
}

func applyCustomBudgetRange(q Request, f *Filter, e *Economics) error {
	if q.BillingCycle != 0 || f.From == nil || f.Until == nil || !f.From.Before(*f.Until) || !f.From.Before(q.Now) {
		return ErrFilter
	}
	// Ledger timestamps have millisecond resolution. Use identical boundaries for fees and gauges.
	if !f.From.Equal(f.From.Truncate(time.Millisecond)) || !f.Until.Equal(f.Until.Truncate(time.Millisecond)) {
		return ErrFilter
	}
	e.End = *f.Until
	return nil
}

func applyBillingCycleRange(q Request, p meter.Preferences, f *Filter, e *Economics) {
	day := p.BillingDay(f.Subscription, f.Account)
	e.Day, e.BillingCycle = day, q.BillingCycle
	e.DayOverride = p.BillingOverride(f.Subscription, f.Account)
	e.Basis = rangeBillingCycle
	if day == 1 && p.BillingDays["default"] == 0 && p.BillingDays[f.Subscription] == 0 && e.DayOverride == 0 {
		e.Basis = rangeCalendarMonth
	}
	period := billingPeriod(q.Now, day, q.BillingCycle)
	e.End, f.From = period.end, &period.from
}

func (r *Report) economics(ctx context.Context, tx *sql.Tx, q Request, p meter.Preferences) error {
	e := r.Economics
	r.Filter.kept = r.keepReadings(q.Now)
	defer func() { r.Filter.kept = nil }()
	f := r.Filter
	_, totals, err := groupedContext(ctx, tx, f)
	if err != nil {
		return err
	}
	r.Totals = totals
	r.measure(p)
	r.costs(p)
	if err = r.resolveGoAllowance(q); err != nil {
		return err
	}
	switch {
	case f.Subscription != "":
		err = r.expectedValue(ctx, tx, q, p, period{*f.From, e.End})
	case f.Account == "" && e.Basis != rangeCustom:
		err = r.ledger(ctx, tx, q, p)
	}
	if err != nil {
		return err
	}
	var current []meter.Window
	if f.Until.Equal(q.Now) {
		current = r.Windows
	}
	series, err := budgetSeries(ctx, tx, seriesQuery{Filter: f, current: current})
	if err != nil || len(series) == 0 {
		return err
	}
	groups, scopes, bounds := collectBudgetGroups(series, e.Resets, *f.From, *f.Until)
	usage, err := loadBudgetUsageContext(ctx, tx, f, scopes, bounds)
	if err != nil {
		return err
	}
	for _, segments := range groups {
		e.Pools = append(e.Pools, r.poolBudget(segments, usage, q.Now))
	}
	sortPoolBudgets(e.Pools)
	return nil
}

func (r *Report) resolveGoAllowance(q Request) error {
	if q.GoPlan == "" {
		return nil
	}
	f := r.Filter
	if f.Account == "" || f.Subscription != "opencode-go" || !f.Until.Equal(q.Now) {
		return ErrFilter
	}
	var gauges []meter.Window
	for _, w := range r.Windows {
		if w.Account == f.Account && w.Subscription == f.Subscription && w.Origin == "go_usage" {
			gauges = append(gauges, w)
		}
	}
	r.Economics.Allowance = meter.GoAllowanceAt(q.GoPlan, q.GoModel, gauges, q.Now)
	if r.Economics.Allowance == nil {
		return ErrFilter
	}
	return nil
}

func collectBudgetGroups(series [][]meter.Sample, resets []meter.Reset, from, until time.Time) ([][]meter.Segment, []budgetScope, []int64) {
	// The complete set of time boundaries is known before reading the ledger.
	// Keep cumulative totals only where a segment can actually ask for them.
	var bounds []int64
	var scopes []budgetScope
	seenScopes := map[budgetScope]bool{}
	groups := make([][]meter.Segment, 0, len(series))
	for _, rows := range series {
		segments := meter.SplitQuota(rows, resets, until)
		if len(segments) == 0 {
			continue
		}
		prepareSegments(segments, from)
		groups = append(groups, segments)
		if !supportedBudgetScope(rows[0]) {
			continue
		}
		scopes = appendBudgetScope(scopes, seenScopes, rows[0])
		bounds = appendSegmentBounds(bounds, segments)
	}
	return groups, scopes, bounds
}

func appendBudgetScope(scopes []budgetScope, seen map[budgetScope]bool, s meter.Sample) []budgetScope {
	if !meter.ValidAccount(s.Account) {
		return scopes
	}
	sc := budgetScope{account: s.Account, subscription: s.Subscription}
	if !seen[sc] {
		seen[sc] = true
		scopes = append(scopes, sc)
	}
	return scopes
}

func appendSegmentBounds(bounds []int64, segments []meter.Segment) []int64 {
	for i, part := range segments {
		calFrom, calUntil := calibrationRange(segments, i)
		bounds = append(bounds, part.Start.UnixMilli(), part.End.UnixMilli(), calFrom.UnixMilli(), calUntil.UnixMilli())
	}
	return bounds
}

func sortPoolBudgets(pools []PoolBudget) {
	slices.SortFunc(pools, func(a, b PoolBudget) int {
		aa, bb := a.Segments[len(a.Segments)-1], b.Segments[len(b.Segments)-1]
		if (aa.RemainingUSD != nil) != (bb.RemainingUSD != nil) {
			if aa.RemainingUSD != nil {
				return -1
			}
			return 1
		}
		return cmp.Or(
			bb.Last.Compare(aa.Last),
			cmp.Compare(a.Account, b.Account),
			cmp.Compare(a.Subscription, b.Subscription),
			cmp.Compare(a.Pool, b.Pool),
			cmp.Compare(b.Minutes, a.Minutes),
		)
	})
}

func (r *Report) costs(p meter.Preferences) {
	e, f := r.Economics, r.Filter
	var total int64
	for _, x := range r.Payments {
		total += x.Cents
	}
	paidResets := r.collectResetCosts(p.Resets, f, e)
	if paidResets > 0 {
		v := float64(paidResets) / 100
		e.ResetUSD = &v
	}
	total += paidResets
	if total > 0 {
		v := float64(total) / 100
		e.PaidUSD = &v
	}
	r.classifyEconomicsValue(f, e)
}

func resetMatchesFilter(x meter.Reset, f Filter) bool {
	if f.Account != "" && f.Account != x.Account {
		return false
	}
	if !f.matchesSubscription(x.Subscription) {
		return false
	}
	return !x.At.Before(*f.From) && x.At.Before(*f.Until)
}

func (r *Report) collectResetCosts(resets []meter.Reset, f Filter, e *Economics) int64 {
	fees := map[string]int64{}
	for _, x := range resets {
		if !resetMatchesFilter(x, f) {
			continue
		}
		e.Resets = append(e.Resets, x)
		if x.Kind == "paid" || x.Cents > 0 {
			k := x.Subscription + "|" + x.Account + "|" + x.At.UTC().Format(time.RFC3339Nano)
			fees[k] += x.Cents
		}
	}
	slices.SortStableFunc(e.Resets, func(a, b meter.Reset) int { return a.At.Compare(b.At) })
	var paidResets int64
	for _, cents := range fees {
		if cents == 0 {
			e.MissingFees++
		}
		paidResets += cents
	}
	return paidResets
}

func (r *Report) classifyEconomicsValue(f Filter, e *Economics) {
	switch {
	case f.Subscription == "":
		e.ValueStatus = "select_subscription"
	case f.Account == "" || !meter.ValidAccount(f.Account):
		e.ValueStatus = "select_account"
	case r.Paid == nil || e.MissingFees > 0:
		e.ValueStatus = "missing_payment"
	case r.Totals.Count == 0:
		e.ValueStatus = "no_attributed_usage"
	case r.Totals.Priced != r.Totals.Count:
		e.ValueStatus = "partial_prices"
	default:
		v := *r.Totals.Estimate / *e.PaidUSD
		e.Multiple = &v
		e.ValueStatus = "recorded_payments_only"
	}
}

type scopeCount struct {
	scope string
	count int
}

type seriesKey struct {
	profile, origin, client string
}

// seriesQuery selects quota readings. current are the readings in use now, and
// minutes limits the result to windows of one length.
type seriesQuery struct {
	Filter
	current []meter.Window
	minutes int64
}

// Keep a single evidence series for a shared pool. Never manufacture
// additional samples by switching between log, import and RPC measurements.
func budgetSeries(ctx context.Context, tx *sql.Tx, q seriesQuery) ([][]meter.Sample, error) {
	sizes, err := loadScopeCounts(ctx, tx, q)
	if err != nil || len(sizes) == 0 {
		return nil, err
	}
	// Prefer the same usable observation shown by the windows command.
	// The older series may have more points but cannot vouch for today's balance.
	live := map[string]meter.Window{}
	for _, w := range q.current {
		if !w.Stale {
			live[w.Group()] = w
		}
	}
	stmt, err := tx.PrepareContext(ctx, "SELECT file='local',sample FROM windows WHERE scope=? AND stamp>=? AND stamp<? ORDER BY stamp,file")
	if err != nil {
		return nil, err
	}
	defer func() { _ = stmt.Close() }()
	result := make([][]meter.Sample, 0, len(sizes))
	for _, v := range sizes {
		list, err := poolReadings(ctx, stmt, q.Filter, v, live[v.scope])
		if err != nil {
			return nil, err
		}
		if len(list) > 0 {
			result = append(result, list)
		}
	}
	return result, nil
}

func loadScopeCounts(ctx context.Context, tx *sql.Tx, f seriesQuery) ([]scopeCount, error) {
	// Count from the index first. Avoid fetching BLOBs for other accounts
	// and repeated growth of what is often a month of dense observations.
	pools, filters := poolFilter(f)
	args := append([]any{f.From.UnixMilli(), f.Until.UnixMilli()}, filters...)
	var q strings.Builder
	q.WriteString(eachScope)
	q.WriteString("SELECT scopes.scope,(SELECT count(*) FROM windows WHERE scope=scopes.scope AND stamp>=? AND stamp<?) AS readings")
	q.WriteString(" FROM scopes WHERE scopes.scope IS NOT NULL AND readings>0")
	q.WriteString(pools)
	q.WriteString(" ORDER BY scopes.scope")
	scopes, err := tx.QueryContext(ctx, q.String(), args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = scopes.Close() }()
	var sizes []scopeCount
	for scopes.Next() {
		var v scopeCount
		if err = scopes.Scan(&v.scope, &v.count); err != nil {
			return nil, err
		}
		sizes = append(sizes, v)
	}
	return sizes, scopes.Err()
}

func poolReadings(ctx context.Context, stmt *sql.Stmt, f Filter, sc scopeCount, live meter.Window) ([]meter.Sample, error) {
	groups, err := f.kept.read(ctx, stmt, sc, f.From.UnixMilli(), f.Until.UnixMilli())
	if err != nil {
		return nil, err
	}
	return selectBestPoolSeries(groups, *f.Until, live), nil
}

func scanPoolReadingGroups(ctx context.Context, stmt *sql.Stmt, sc scopeCount, fromMS, untilMS int64) (map[seriesKey][]meter.Sample, error) {
	rows, err := stmt.QueryContext(ctx, sc.scope, fromMS, untilMS)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	groups := map[seriesKey][]meter.Sample{}
	count := sc.count
	var local int64
	var data sql.RawBytes
	for rows.Next() {
		if err = rows.Scan(&local, &data); err != nil {
			return nil, err
		}
		a, ok, err := decodePoolSample(data, local)
		if err != nil {
			return nil, err
		}
		if ok {
			appendPoolSample(groups, &count, a)
		}
	}
	// The database indexes milliseconds. Preserve the true order of
	// sub-millisecond readings from different streams inside a bucket.
	compareTime := func(a, b meter.Sample) int { return a.AsOf.Compare(b.AsOf) }
	for _, list := range groups {
		if !slices.IsSortedFunc(list, compareTime) {
			slices.SortStableFunc(list, compareTime)
		}
	}
	return groups, rows.Err()
}

func appendPoolSample(groups map[seriesKey][]meter.Sample, hint *int, a meter.Sample) {
	k := seriesKey{a.Profile, a.Origin, a.Client}
	if *hint > 0 {
		groups[k] = make([]meter.Sample, 0, *hint)
		*hint = 0
	}
	groups[k] = append(groups[k], a)
}

func decodePoolSample(data []byte, local int64) (meter.Sample, bool, error) {
	var a meter.Sample
	if err := json.Unmarshal(data, &a); err != nil {
		return meter.Sample{}, false, err
	}
	if a.Account == "" || !a.Valid() {
		return meter.Sample{}, false, nil
	}
	a.Origin = originOf(a, local != 0)
	return a, true, nil
}

func selectBestPoolSeries(groups map[seriesKey][]meter.Sample, until time.Time, live meter.Window) []meter.Sample {
	var chosen []meter.Sample
	for k, list := range groups {
		if len(chosen) == 0 || prefersPoolSeries(k, list[len(list)-1], chosen[len(chosen)-1], until, live) {
			chosen = list
		}
	}
	return chosen
}

func poolSeriesRank(s meter.Sample, until time.Time, live meter.Window) int {
	if !live.Stale && live.AsOf.Equal(s.AsOf) && live.Origin == s.Origin && live.Profile == s.Profile && live.Client == s.Client {
		return 2
	}
	if s.Fresh(until) {
		return 1
	}
	return 0
}

func prefersPoolSeries(k seriesKey, cand, best meter.Sample, until time.Time, live meter.Window) bool {
	if x, y := poolSeriesRank(cand, until, live), poolSeriesRank(best, until, live); x != y {
		return x > y
	}
	if order := cand.AsOf.Compare(best.AsOf); order != 0 {
		return order > 0
	}
	return cmp.Or(cmp.Compare(k.origin, best.Origin), cmp.Compare(k.profile, best.Profile), cmp.Compare(k.client, best.Client)) < 0
}
