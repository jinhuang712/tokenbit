package index

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/jinhuang712/tokenbit/internal/meter"
)

func grouped(tx *sql.Tx, f Filter) ([]Group, Summary, error) {
	return groupedContext(context.Background(), tx, f)
}

func groupedQueryParts(group string) (string, string, string, error) {
	key, err := groupedKeyExpr(group)
	if err != nil {
		return "", "", "", err
	}
	dims := "'','','','','','','','','',"
	clause := " GROUP BY bucket ORDER BY max(stamp) DESC,bucket"
	switch group {
	case "route":
		dims = "'','',client,provider,'','',model,'',connection,"
		clause = " GROUP BY model,provider,client,connection ORDER BY max(stamp) DESC,model,provider,client,connection"
	case "session":
		dims = sessionGroupDims
	case "":
		clause = " HAVING count(*)>0"
	}
	return key, dims, clause, nil
}

const sessionGroupDims = `CASE WHEN min(profile)=max(profile) THEN min(profile) ELSE 'multiple' END,` +
	`CASE WHEN min(creator)=max(creator) THEN min(creator) ELSE 'multiple' END,` +
	`CASE WHEN min(client)=max(client) THEN min(client) ELSE 'multiple' END,` +
	`CASE WHEN min(provider)=max(provider) THEN min(provider) ELSE 'multiple' END,` +
	`CASE WHEN min(account)=max(account) THEN min(account) ELSE 'multiple' END,` +
	`CASE WHEN min(project)=max(project) THEN min(project) ELSE 'multiple' END,` +
	`CASE WHEN min(model)=max(model) THEN min(model) ELSE 'multiple' END,` +
	`CASE WHEN min(subscription)=max(subscription) THEN min(subscription) ELSE 'multiple' END,` +
	`CASE WHEN min(connection)=max(connection) THEN min(connection) ELSE 'multiple' END,`

func groupedKeyExpr(group string) (string, error) {
	switch group {
	case "":
		return "'all'", nil
	case "route":
		return "model", nil
	case "creator":
		return "coalesce(nullif(creator,''),'unknown')", nil
	case "day", "hour":
		return quarterHour, nil
	default:
		if !slices.Contains(Groups, group) {
			return "", ErrFilter
		}
		return group, nil
	}
}

func groupedContext(ctx context.Context, tx *sql.Tx, f Filter) ([]Group, Summary, error) {
	var total Summary
	key, dims, groupClause, err := groupedQueryParts(f.Group)
	if err != nil {
		return nil, total, err
	}
	clause, args := f.clause()
	var b strings.Builder
	b.WriteString("SELECT ")
	b.WriteString(key)
	b.WriteString(" AS bucket,")
	b.WriteString(dims)
	b.WriteString(`max(stamp),sum(measured),count(*)-sum(measured),sum(input),sum(cached*comparable),sum(written),sum(output),sum(reasoning),sum(total),
 sum(comparable),sum(input*comparable),count(nano),coalesce(sum(nano),0),sum(measured*(subscription='unknown')),
 sum(CASE WHEN measured AND account!='unknown' THEN total ELSE 0 END),
 sum(CASE WHEN measured AND account='unknown' AND account_basis LIKE 'conflicting_%' THEN total ELSE 0 END),
 sum(measured*(account='unknown')) FROM ledger`)
	b.WriteString(clause)
	b.WriteString(groupClause)
	rows, err := tx.QueryContext(ctx, b.String(), args...)
	if err != nil {
		return nil, total, err
	}
	defer func() { _ = rows.Close() }()
	return scanGroupedRows(rows, f.Group)
}

func scanGroupedRows(rows *sql.Rows, group string) ([]Group, Summary, error) {
	var result []Group
	var total Summary
	layout := timeKeyLayout(group)
	for rows.Next() {
		var g Group
		var stamp int64
		if err := rows.Scan(&g.Key, &g.Profile, &g.Creator, &g.Client, &g.Provider, &g.Account, &g.Project, &g.Model, &g.Subscription, &g.Connection, &stamp, &g.Count, &g.Activity, &g.Input, &g.Cached, &g.Written, &g.Output, &g.Reasoning, &g.Total, &g.Comparable, &g.Denominator, &g.Priced, &g.Nano, &g.Unassigned, &g.Attributed, &g.Ambiguous, &g.UnassignedRequests); err != nil {
			return nil, total, err
		}
		if group == "session" {
			g.ID = g.Key
		}
		g.Last = time.UnixMilli(stamp).UTC()
		g.finish()
		total.add(g.Summary)
		if layout == "" {
			result = append(result, g)
			continue
		}
		var err error
		if g.Key, err = localKey(g.Key, layout); err != nil {
			return nil, total, err
		}
		result = joinSameKey(result, g)
	}
	total.finish()
	return result, total, rows.Err()
}

func (s *Store) Query(ctx context.Context, q Request) (Report, error) {
	q.Now = normalizeQueryNow(q)
	var r Report
	err := s.withReadTx(ctx, func(tx *sql.Tx) error {
		r = Report{Version: 3, Filter: q.Filter}
		p, err := loadObservation(ctx, tx, q, &r)
		if err != nil {
			return err
		}
		if err = prepareReportRequest(q, p, &r); err != nil {
			return err
		}
		if err = populateReportContext(ctx, tx, q, p, &r); err != nil {
			return err
		}
		if err = r.subscriptions(ctx, tx, q, p); err != nil {
			return err
		}
		if err = executeQueryCommand(ctx, tx, q, p, &r); err != nil {
			return err
		}
		r.trim(q)
		return r.explainNothing(ctx, tx, q)
	})
	return r, err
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
		one := billingPeriod(q.Now, p.BillingDay(r.Filter.Subscription, r.Filter.Account), q.Cycle)
		r.Filter.From = &one.from
		if !one.running(q.Now) {
			r.Filter.Until = &one.end
		}
	}
	r.ChartFrom, r.ChartTo = chartDays(r.Filter, q.Now)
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
		from := time.Date(end.Year(), end.Month(), end.Day()-6, 0, 0, 0, 0, end.Location())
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
	if !q.Desktop || q.Command != "economics" { // The ledger finds its range first.
		if err := r.coverage(ctx, tx, q); err != nil {
			return err
		}
	}
	if err := populateQuotaAndWindows(ctx, tx, q, p, r); err != nil {
		return err
	}
	if q.Desktop && q.Command != "activity" && q.Command != "discover" {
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

func populateQuotaAndWindows(ctx context.Context, tx *sql.Tx, q Request, p meter.Preferences, r *Report) error {
	// Historical CLI reports never consult today's quota or mute state.
	// A desktop viewing an old cycle still monitors the current windows.
	current := q.Desktop || q.Command == "windows" || q.Command == "discover" || q.Command == "economics" && r.Filter.Until.Equal(q.Now)
	if current || q.Command == "status" {
		if err := r.quotaStatus(ctx, tx, q.Desktop, q.Now, p.Resets); err != nil {
			return err
		}
	}
	if current {
		return r.windows(ctx, tx, windowQueryOptions{now: q.Now, desktop: q.Desktop, resets: p.Resets})
	}
	return nil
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
	if err := r.modelDays(ctx, tx); err != nil {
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
		if err := r.allDays(ctx, tx); err != nil || f.Subscription == "" {
			return err
		}
		return r.expectedValue(ctx, tx, q, p, billingPeriod(q.Now, p.BillingDay(f.Subscription, f.Account), 0))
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
	if f.Subscription != "" && f.Subscription != v.Subscription {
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

func cycleStart(now time.Time, day int) time.Time {
	start := func(month time.Month) time.Time {
		last := time.Date(now.Year(), month+1, 0, 0, 0, 0, 0, now.Location())
		return time.Date(now.Year(), month, min(day, last.Day()), 0, 0, 0, 0, now.Location())
	}
	v := start(now.Month())
	if v.After(now) {
		return start(now.Month() - 1)
	}
	return v
}

// candidates are the subscriptions that a client's connections usually belong
// to. No connections means any of them.
var candidates = []struct {
	client       string
	connections  []string
	subscription string
}{
	{"codex", []string{"openai", "default"}, "chatgpt"},
	{"claude", nil, "claude"},
	{"gemini", nil, "google-ai-ultra"},
	{"antigravity", nil, "google-ai-ultra"},
	{"antigravity-cli", nil, "google-ai-ultra"},
	{"opencode", []string{"opencode-go"}, "opencode-go"},
}

// Candidate is a hint for setup and for a filter that asks for inferred
// usage. It is never passed to the billing calculation.
func Candidate(client, connection string) string {
	for _, c := range candidates {
		if c.client == client && (c.connections == nil || slices.Contains(c.connections, connection)) {
			return c.subscription
		}
	}
	return ""
}

// inferredClause matches a subscription's confirmed requests and those that
// nothing is known about but whose client and connection point to it.
// Conflicting evidence stays out.
func inferredClause(subscription string) (string, []any) {
	args := []any{subscription}
	var routes []string
	for _, c := range candidates {
		if c.subscription != subscription {
			continue
		}
		route := "client=?"
		args = append(args, c.client)
		if len(c.connections) > 0 {
			route += " AND connection IN (?" + strings.Repeat(",?", len(c.connections)-1) + ")"
			for _, connection := range c.connections {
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
