package index

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/jinhuang712/tokenbit/src/meter"
)

// SchemaVersion numbers the JSON that the commands answer with, not the database.
// It goes up when a field gets another name or another meaning.
const SchemaVersion = 4

// Query answers one request from a single state of the index.
func (s *Store) Query(ctx context.Context, q Request) (Report, error) {
	q.Now = normalizeQueryNow(q)
	registered := s.registered()
	var r Report
	err := s.withReadTx(ctx, func(tx *sql.Tx) error {
		return queryReportTx(ctx, tx, q, registered, &r)
	})
	return r, err
}

func queryReportTx(ctx context.Context, tx *sql.Tx, q Request, registered extView, r *Report) error {
	catalog, err := loadCatalog(ctx, tx)
	if err != nil {
		return err
	}
	q.catalog = &catalog
	if !q.picksAccounts() || !q.hasSubscriptionFilter() {
		q.accounts = ""
	}
	*r = Report{Version: SchemaVersion, Filter: q.Filter, Catalog: catalog, exts: registered}
	p, err := loadObservation(ctx, tx, q, r)
	if err != nil {
		return err
	}
	if err = r.extensions(ctx, tx); err != nil {
		return err
	}
	if err = prepareRequest(ctx, tx, &q, p, r); err != nil {
		return err
	}
	if err = r.inferAccounts(ctx, tx, q, p); err != nil {
		return err
	}
	if err = populateReportContext(ctx, tx, q, p, r); err != nil {
		return err
	}
	if err = r.subscriptions(ctx, tx, q, p); err != nil {
		return err
	}
	if err = executeQueryCommand(ctx, tx, q, p, r); err != nil {
		return err
	}
	r.trim(q)
	return r.explainNothing(ctx, tx, q)
}

// The account remains selected when switching a quota cycle to a date
// range in model analysis. Ledger and weekly report filters are plan-wide.
func (q Request) picksAccounts() bool {
	return q.Desktop && (q.Command == "overview" || q.Command == "" || q.Command == "models")
}

func normalizeQueryNow(q Request) time.Time {
	now := q.Now
	if now.IsZero() {
		now = time.Now().UTC()
	}
	if q.Command == "economics" {
		now = now.Truncate(time.Millisecond)
	}
	return now
}

func loadObservation(ctx context.Context, tx *sql.Tx, q Request, r *Report) (meter.Preferences, error) {
	var stamp int64
	var b, config []byte
	if err := tx.QueryRowContext(ctx, "SELECT revision,checked,status,settings FROM observation").Scan(&r.Revision, &stamp, &b, &config); err != nil {
		if errors.Is(err, sql.ErrNoRows) || isMissingTableError(err, "observation") {
			return meter.Preferences{}, ErrNotIndexed
		}
		return meter.Preferences{}, err
	}
	if stamp == 0 {
		return meter.Preferences{}, ErrNotIndexed
	}
	r.Checked = time.UnixMilli(stamp).UTC()
	r.Stale = q.Now.Sub(r.Checked) > time.Minute || r.Checked.After(q.Now.Add(time.Minute))
	if err := json.Unmarshal(b, &r.Status); err != nil {
		return meter.Preferences{}, err
	}
	var p meter.Preferences
	if err := json.Unmarshal(config, &p); err != nil {
		return meter.Preferences{}, err
	}
	r.Settings, r.Aliases = p, p.Aliases
	return p, nil
}

// prepareRequest settles whose usage and which range the report is of.
func prepareRequest(ctx context.Context, tx *sql.Tx, q *Request, p meter.Preferences, r *Report) error {
	if q.CycleGroup != "" {
		if err := r.quotaCycle(ctx, tx, *q, p.Resets); err != nil || r.withoutCycle() {
			return err
		}
		q.Filter, q.BillingPeriod, q.TodayChart = r.Filter, false, false
	}
	return prepareReportRequest(*q, p, r)
}

func prepareReportRequest(q Request, p meter.Preferences, r *Report) error {
	if q.Command == "models" {
		if err := prepareModelsFilter(q, r); err != nil {
			return err
		}
	}
	if q.Command == "economics" && !q.Desktop {
		return r.budgetRange(q, p)
	}
	if q.BillingPeriod {
		day, _ := r.Filter.cycleDay(p)
		one := billingPeriod(q.Now, day, q.BillingCycle)
		r.Filter.From = &one.from
		if !one.running(q.Now) {
			r.Filter.Until = &one.end
		}
	}
	if f := r.Filter; f.From != nil && f.Until != nil {
		r.Hourly = hourly(f.From.Local(), *f.Until)
	}
	return nil
}

func prepareModelsFilter(q Request, r *Report) error {
	f := r.Filter
	if f.Group == "" {
		f.Group = "model"
	}
	if f.Group != "model" && f.Group != "route" {
		return ErrFilter
	}
	if f.Until == nil {
		until := q.Now.Truncate(time.Millisecond)
		f.Until = &until
	}
	if f.From == nil {
		end := f.Until.Local()
		if q.Until != nil {
			end = end.Add(-time.Nanosecond) // An explicit midnight bound excludes that day.
		}
		from := MidnightAfter(end, -6)
		f.From = &from
	}
	if !f.From.Before(*f.Until) {
		return ErrFilter
	}
	r.Filter = f
	return nil
}

func populateReportContext(ctx context.Context, tx *sql.Tx, q Request, p meter.Preferences, r *Report) error {
	sumSourceCoverage(r)
	ledger := q.Desktop && q.Command == "economics" // It finds its range first.
	if !ledger && !r.withoutCycle() {
		if err := r.coverage(ctx, tx, q); err != nil {
			return err
		}
	}
	if err := populateQuotaAndWindows(ctx, tx, q, p, r); err != nil {
		return err
	}
	if q.Desktop && q.Command != "activity" && q.Command != "discover" {
		if err := r.idleCycles(ctx, tx, q.Now, p.Resets); err != nil {
			return err
		}
		return loadDistinctAccounts(ctx, tx, r)
	}
	return nil
}

func sumSourceCoverage(r *Report) {
	for _, v := range r.Sources {
		r.Coverage.Pending += v.Pending
		r.Coverage.Missing += v.Missing
		r.Coverage.Failed += v.Failed
	}
}

// quotaNow reports a query about the quotas as they are now.
func (q Request) quotaNow() bool {
	return q.Desktop || q.Command == "windows" || q.Command == "discover"
}

func populateQuotaAndWindows(ctx context.Context, tx *sql.Tx, q Request, p meter.Preferences, r *Report) error {
	// Historical CLI reports never consult today's quota or mute state.
	// A desktop viewing an old billing cycle still monitors the current windows.
	current := q.quotaNow() || q.Command == "economics" && r.Filter.Until.Equal(q.Now)
	if current || q.Command == "status" {
		if err := r.quotaStatus(ctx, tx, q.Desktop, q.Now, p.Resets); err != nil {
			return err
		}
	}
	if !current {
		return nil
	}
	if err := r.windows(ctx, tx, windowQueryOptions{now: q.Now, desktop: q.Desktop, resets: p.Resets}); err != nil {
		return err
	}
	if !q.quotaNow() {
		return nil
	}
	if q.Command != "windows" {
		r.offerQuotas(p.Disabled)
	}
	return r.observations(ctx, tx, q)
}

func loadDistinctAccounts(ctx context.Context, tx *sql.Tx, r *Report) error {
	rows, err := tx.QueryContext(ctx, "SELECT DISTINCT account FROM ledger ORDER BY account")
	if err != nil {
		return err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var id string
		if err = rows.Scan(&id); err != nil {
			return err
		}
		r.Accounts = append(r.Accounts, id)
	}
	return rows.Err()
}

func executeQueryCommand(ctx context.Context, tx *sql.Tx, q Request, p meter.Preferences, r *Report) error {
	r.MetricState = "not_requested"
	if r.withoutCycle() {
		return nil
	}
	switch q.Command {
	case "models":
		return executeModelsCommand(ctx, tx, q, p, r)
	case "economics":
		if q.Desktop {
			return r.ledger(ctx, tx, q, p)
		}
		return r.economics(ctx, tx, q, p)
	case "discover":
		if q.Desktop {
			return r.logins(ctx, tx)
		}
		r.Bindings = p.Bindings
		return r.discovery(ctx, tx)
	case "windows", "status":
		return nil
	case "usage", "activity", "report", "overview", "":
		return executeUsageCommand(ctx, tx, q, p, r)
	default:
		return ErrFilter
	}
}

func executeModelsCommand(ctx context.Context, tx *sql.Tx, q Request, p meter.Preferences, r *Report) error {
	if err := r.modelMetrics(ctx, tx, q); err != nil {
		return err
	}
	r.measure(p)
	if !q.Desktop || q.Speeds {
		if err := r.modelSpeeds(ctx, tx, q); err != nil {
			return err
		}
	}
	if !q.Desktop {
		return nil
	}
	if err := r.modelDays(ctx, tx, q); err != nil {
		return err
	}
	return r.allDays(ctx, tx)
}

func executeUsageCommand(ctx context.Context, tx *sql.Tx, q Request, p meter.Preferences, r *Report) error {
	f := r.Filter
	if q.Command == "report" {
		if err := r.weekly(ctx, tx, f); err != nil {
			return err
		}
	} else if err := populateGroupedUsage(ctx, tx, q, r); err != nil {
		return err
	}
	r.measure(p)
	if !q.Desktop {
		return nil
	}
	return loadDesktopTrends(ctx, tx, q, p, r)
}

func populateGroupedUsage(ctx context.Context, tx *sql.Tx, q Request, r *Report) error {
	f := r.Filter
	gs, t, err := groupedContext(ctx, tx, f)
	if err != nil {
		return err
	}
	r.Totals = t
	if f.Group == "session" {
		r.Sessions = gs
	} else if f.Group != "" {
		r.Groups = gs
	}
	if f.Session != "" {
		return r.details(ctx, tx, q)
	}
	return nil
}

func loadDesktopTrends(ctx context.Context, tx *sql.Tx, q Request, p meter.Preferences, r *Report) error {
	f := r.Filter
	switch q.Command {
	case "overview", "":
		if err := r.rangeUsage(ctx, tx, q); err != nil {
			return err
		}
		if err := r.allDays(ctx, tx); err != nil || f.Subscription == "" {
			return err
		}
		day, shared := f.cycleDay(p)
		if !shared { // no one period is that of every picked account
			return nil
		}
		return r.expectedValue(ctx, tx, q, p, billingPeriod(q.Now, day, 0))
	default:
		return nil
	}
}

func (r *Report) measure(p meter.Preferences) {
	r.MetricState = "measured"
	if r.Totals.Count == 0 {
		r.MetricState = "no_observations"
	} else if r.Coverage.Gaps+r.Coverage.Pending+r.Coverage.Failed+r.Coverage.Partial > 0 {
		// A deleted log keeps the usage that was read from it.
		r.MetricState = "partial"
	}
	r.CacheHit = r.Totals.CacheHit
	r.payments(p, r.Filter)
}

func hasSubAccountFilter(f Filter) bool {
	return f.Profile != "" || f.Creator != "" || f.AccountBasis != "" || f.Client != "" || f.Session != "" || f.Provider != "" || f.Connection != "" || f.Project != "" || f.Model != ""
}

func paymentMatchesFilter(v meter.Payment, f Filter) bool {
	if f.Account != "" && f.Account != v.Account {
		return false
	}
	if !f.matchesSubscription(v.Subscription) || !f.matchesAccount(v.Subscription, v.Account) {
		return false
	}
	if f.From != nil && v.At.Before(*f.From) {
		return false
	}
	return f.Until == nil || v.At.Before(*f.Until)
}

func (r *Report) payments(p meter.Preferences, f Filter) {
	if hasSubAccountFilter(f) {
		return
	}
	var paid, extra int64
	for _, v := range p.Payments {
		if !paymentMatchesFilter(v, f) {
			continue
		}
		r.Payments = append(r.Payments, v)
		if v.Kind == "extra" {
			extra += v.Cents
		} else {
			paid += v.Cents
		}
	}
	if paid > 0 {
		n := float64(paid) / 100
		r.Paid = &n
	}
	if extra > 0 {
		n := float64(extra) / 100
		r.Extra = &n
	}
}

func billingCycleStart(now time.Time, day int) time.Time {
	start := func(month time.Month) time.Time {
		last := time.Date(now.Year(), month+1, 0, 12, 0, 0, 0, now.Location())
		return Midnight(time.Date(now.Year(), month, min(day, last.Day()), 12, 0, 0, 0, now.Location()))
	}
	v := start(now.Month())
	if v.After(now) {
		return start(now.Month() - 1)
	}
	return v
}

// defaultConnection is the one of a request whose log names none.
const defaultConnection = meter.DefaultConnection

// inferredClause matches a subscription's confirmed requests and those that
// nothing is known about but whose client and connection point to it.
// Conflicting evidence stays out.
func inferredClause(catalog meter.Catalog, subscription string) (string, []any) {
	args := []any{subscription}
	var routes []string
	for _, c := range catalog.SubscriptionConnections(subscription) {
		route := "client=?"
		args = append(args, c.Client)
		switch {
		case c.Connection != "":
			route += " AND connection=?"
			args = append(args, c.Connection)
		case len(c.Except) > 0:
			route += " AND connection NOT IN (?" + strings.Repeat(",?", len(c.Except)-1) + ")"
			for _, connection := range c.Except {
				args = append(args, connection)
			}
		}
		routes = append(routes, "("+route+")")
	}
	if len(routes) == 0 {
		return "subscription=?", args
	}
	return "(subscription=? OR subscription='unknown' AND binding='no_billing_evidence'" +
		" AND account_basis NOT LIKE 'conflicting_%' AND (" + strings.Join(routes, " OR ") + "))", args
}
