package index

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"slices"
	"strings"
	"time"

	"github.com/jinhuang712/tokenbit/src/codex"
	"github.com/jinhuang712/tokenbit/src/meter"
)

const (
	trendBucketMS = 900_000
	nanoPerUnit   = 1e9
)

const detailEvidenceSQL = `SELECT file,profile,creator,account,account_basis,client,session,id,json_extract(CAST(raw AS TEXT),'$.line') FROM facts
 WHERE id=? AND file<>?
 UNION
 SELECT f.file,f.profile,f.creator,f.account,f.account_basis,f.client,f.session,f.id,json_extract(CAST(f.raw AS TEXT),'$.line') FROM facts f
 WHERE f.id IN (SELECT o.id FROM facts s JOIN links a ON a.file=s.file AND a.id=s.id JOIN links b ON a.uuid=b.uuid JOIN facts o ON b.file=o.file AND b.id=o.id WHERE s.id=? AND o.mirror=? AND o.client='opencode')
 ORDER BY 1,8`

func isScopedFilter(f Filter) bool {
	return f.Account != "" || f.Profile != "" || f.Creator != "" || f.AccountBasis != ""
}

// readDiagnostics reads the file diagnostics. Where records are uncertain, it
// adds the last write of the file, which no record of it can be later than.
const readDiagnostics = `SELECT diagnostics,CASE WHEN json_extract(CAST(diagnostics AS TEXT),'$.Skipped')>0
 THEN json_extract(CAST(state AS TEXT),'$.Modified') END FROM streams`

func coverageQuery(f Filter) (string, []any) {
	if isScopedFilter(f) && f.Session != "" {
		// The session ID may occur in two profiles. Do not attach the other
		// profile's file-level diagnostics to this scoped query.
		f.From, f.Until = nil, nil
		expr, params := f.clause()
		var b strings.Builder
		b.WriteString(readDiagnostics + " WHERE file IN (SELECT file FROM ledger")
		b.WriteString(expr)
		b.WriteByte(')')
		return b.String(), params
	}
	if f.Session != "" {
		return readDiagnostics + " WHERE session=? OR file IN (SELECT file FROM facts WHERE session=?)", []any{f.Session, f.Session}
	}
	return readDiagnostics + " WHERE diagnostics IS NOT NULL", nil
}

func (r *Report) coverage(ctx context.Context, tx *sql.Tx, q Request) error {
	// Read the compact file diagnostics, not every cursor and turn history.
	query, args := coverageQuery(r.Filter)
	rows, err := tx.QueryContext(ctx, query, args...)
	if err != nil {
		return err
	}
	defer func() { _ = rows.Close() }()
	found, err := r.scanCoverageRows(rows, q)
	if err != nil {
		return err
	}
	if err := r.dateGaps(ctx, tx); err != nil {
		return err
	}
	r.compactRejections(q.Command)
	if !found && r.Filter.Session != "" {
		return verifySessionPresence(ctx, tx, r.Filter)
	}
	return nil
}

func (r *Report) scanCoverageRows(rows *sql.Rows, q Request) (bool, error) {
	found := false
	for rows.Next() {
		var raw []byte
		var written sql.NullInt64
		if err := rows.Scan(&raw, &written); err != nil {
			return false, err
		}
		found = true
		if len(raw) == 0 {
			continue
		}
		var c streamDiagnostics
		if err := json.Unmarshal(raw, &c); err != nil {
			return false, err
		}
		if r.Filter.From != nil && written.Valid && time.Unix(0, written.Int64).Before(*r.Filter.From) {
			c.Skipped, c.Reasons = 0, nil
		}
		r.applyDiagnostics(c, q)
	}
	return found, rows.Err()
}

// dateGaps counts the uncertain requests that the ledger dates within the
// range alone, and the requests there are. A database is written every day, so
// its last write says nothing.
func (r *Report) dateGaps(ctx context.Context, tx *sql.Tx) error {
	c := &r.Coverage
	if r.Filter.From == nil || c.Gaps == 0 {
		return nil
	}
	expr, args := r.Filter.clause()
	var cache, usage int
	err := tx.QueryRowContext(ctx, `SELECT COUNT(*),COUNT(CASE WHEN client LIKE 'antigravity%' AND comparable=0 AND measured=1 THEN 1 END),
 COUNT(CASE WHEN client='opencode' AND measured=0 THEN 1 END) FROM ledger`+expr, args...).Scan(&c.Requests, &cache, &usage)
	if err != nil {
		return err
	}
	for reason, n := range map[string]int{"antigravity_cache_unknown": cache, "opencode_missing_usage": usage} {
		n = min(n, c.Reasons[reason])
		c.Gaps += n - c.Reasons[reason]
		if n > 0 {
			c.Reasons[reason] = n
		} else {
			delete(c.Reasons, reason)
		}
	}
	return nil
}

func (r *Report) applyDiagnostics(c streamDiagnostics, q Request) {
	if q.Command == "discover" || q.Command == "windows" || q.Command == "report" {
		r.collectRejections(c.Rejections, q.Now)
	}
	if c.Partial {
		r.Coverage.Partial++
	}
	r.Coverage.Unpaired += c.Unpaired
	if c.AwaitingSnapshot {
		r.Coverage.Unpaired++
	}
	r.Coverage.Gaps += c.Skipped
	for k, n := range c.Reasons {
		if r.Coverage.Reasons == nil {
			r.Coverage.Reasons = map[string]int{}
		}
		r.Coverage.Reasons[k] += n
	}
	if r.Filter.Session != "" && !isScopedFilter(r.Filter) {
		r.applySessionDiagnostics(c)
	}
}

func (r *Report) applySessionDiagnostics(c streamDiagnostics) {
	if c.Context != nil && (r.Context == nil || r.Context.At.Before(c.Context.At)) {
		r.Context = c.Context
	}
	if c.Limits != nil && (r.Limits == nil || c.Limits.AsOf.After(r.Limits.AsOf)) {
		r.Limits = c.Limits
	}
	if c.LastGap != "" {
		r.LastGap = c.LastGap
		r.LastGapLine = c.LastGapLine
	}
}

// collectRejections takes those that fit the filter. A rejection names neither a
// subscription nor a connection, and is only read from the login of a client. It
// counts for the subscription that the catalog gives to the connection of a log
// that names none, and for no subscription if there is none.
func (r *Report) collectRejections(rejections []meter.LimitRejection, now time.Time) {
	f, catalog := r.Filter, r.Filter.described()
	for _, hit := range rejections {
		if hit.AsOf.After(now) || f.Account != "" && f.Account != hit.Account || f.Profile != "" && f.Profile != hit.Profile || f.Client != "" && f.Client != hit.Client ||
			!f.matchesSubscription(catalog.Candidate(hit.Client, defaultConnection)) {
			continue
		}
		hit.ResetPassed = !hit.Reset.After(now)
		r.Rejections = append(r.Rejections, hit)
	}
}

func (r *Report) compactRejections(command string) {
	if len(r.Rejections) == 0 {
		return
	}
	slices.SortFunc(r.Rejections, func(a, b meter.LimitRejection) int {
		return cmp.Or(
			b.AsOf.Compare(a.AsOf),
			cmp.Compare(a.Profile, b.Profile),
			cmp.Compare(a.Session, b.Session),
			cmp.Compare(a.Period, b.Period),
			cmp.Compare(a.Client, b.Client),
			cmp.Compare(a.Account, b.Account),
			a.Reset.Compare(b.Reset),
		)
	})
	r.Rejections = slices.Compact(r.Rejections)
	if command != "windows" {
		return
	}
	// Retain the last rejection per client, profile and provider window.
	// Discovery still exposes the individual historical events.
	seen := map[string]bool{}
	r.Rejections = slices.DeleteFunc(r.Rejections, func(hit meter.LimitRejection) bool {
		key := hit.Client + "|" + hit.Profile + "|" + hit.Period
		prior := seen[key]
		seen[key] = true
		return prior
	})
}

func verifySessionPresence(ctx context.Context, tx *sql.Tx, f Filter) error {
	if isScopedFilter(f) {
		var exists bool
		if err := tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM facts WHERE session=?)", f.Session).Scan(&exists); err != nil {
			return err
		}
		if exists {
			return nil
		}
	}
	return ErrSession
}

func (r *Report) discovery(ctx context.Context, tx *sql.Tx) error {
	catalog := r.Filter.described()
	rows, err := tx.QueryContext(ctx, `SELECT profile,creator,request_account,account_basis,client,provider,connection,account,model,version,subscription,binding,max(stamp) FROM ledger
 GROUP BY profile,creator,request_account,account_basis,client,provider,connection,account,model,version,subscription,binding ORDER BY max(stamp) DESC,client,model`)
	if err != nil {
		return err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var v Route
		var stamp int64
		if err = rows.Scan(&v.Profile, &v.Creator, &v.RequestAccount, &v.AccountBasis, &v.Client, &v.Provider, &v.Connection, &v.Account, &v.Model, &v.Version, &v.Subscription, &v.Binding, &stamp); err != nil {
			return err
		}
		v.Last = time.UnixMilli(stamp).UTC()
		v.Candidate = catalog.Candidate(v.Client, v.Connection)
		r.Routes = append(r.Routes, v)
	}
	return rows.Err()
}

// logins has the accounts that the logs of Codex and Claude Code name, and when
// each was last at work. The configuration page needs no other part of a route.
func (r *Report) logins(ctx context.Context, tx *sql.Tx) error {
	rows, err := tx.QueryContext(ctx, `SELECT client,profile,creator,account,subscription,max(stamp) FROM ledger
 WHERE client IN ('codex','claude') GROUP BY client,profile,creator,account,subscription`)
	if err != nil {
		return err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var v Route
		var stamp int64
		if err = rows.Scan(&v.Client, &v.Profile, &v.Creator, &v.Account, &v.Subscription, &stamp); err != nil {
			return err
		}
		v.Last = time.UnixMilli(stamp).UTC()
		r.Routes = append(r.Routes, v)
	}
	return rows.Err()
}

func (r *Report) details(ctx context.Context, tx *sql.Tx, q Request) error {
	f := r.Filter
	if err := r.loadDetailEvents(ctx, tx, f); err != nil {
		return err
	}
	r.trimEvents(q)
	return r.attachDetailEvidence(ctx, tx, f)
}

func (r *Report) loadDetailEvents(ctx context.Context, tx *sql.Tx, f Filter) error {
	clause, args := f.clause()
	var b strings.Builder
	b.WriteString("SELECT l.file,l.profile,l.creator,l.provider,l.connection,l.account,l.request_account,l.account_basis,l.subscription,l.kind,l.binding,l.nano,l.price,l.input,l.cached,l.written,l.output,l.reasoning,l.total,l.comparable,")
	b.WriteString(storedColumnsOf("f"))
	b.WriteString(" FROM (SELECT * FROM ledger")
	b.WriteString(clause)
	b.WriteString(") l JOIN facts f ON f.file=l.file AND f.id=l.id ORDER BY l.stamp,l.id")
	rows, err := tx.QueryContext(ctx, b.String(), args...)
	if err != nil {
		return err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		v, err := scanDetailEvent(rows)
		if err != nil {
			return err
		}
		r.Events = append(r.Events, v)
	}
	return rows.Err()
}

func scanDetailEvent(rows *sql.Rows) (Detail, error) {
	var v Detail
	var stored storedEvent
	var nano *int64
	var account, profile, creator, provider, connection string
	var tokens codex.Tokens
	var cacheComparable bool
	places := []any{&v.File, &profile, &creator, &provider, &connection, &account, &v.RequestAccount, &v.AccountBasis, &v.Subscription, &v.Kind, &v.Binding, &nano, &v.Price, &tokens.Input, &tokens.Cached, &tokens.Written, &tokens.Output, &tokens.Reasoning, &tokens.Total, &cacheComparable}
	if err := rows.Scan(append(places, stored.places()...)...); err != nil {
		return Detail{}, err
	}
	var err error
	if v.Event, err = stored.event(); err != nil {
		return Detail{}, err
	}
	// A Codex copy may contribute a stronger measurement than the original record.
	if v.Client == "codex" && v.Basis == "response" {
		v.Tokens, v.NoCache = tokens, !cacheComparable
	}
	v.Price = meter.Relabel(v.Price)
	v.Account = account
	v.Profile = profile
	v.Creator = creator
	v.Provider, v.Connection = provider, connection // copies can disagree
	v.AccountConflict = strings.HasPrefix(v.AccountBasis, "conflicting_")
	if nano != nil {
		n := float64(*nano) / nanoPerUnit
		v.Estimate = &n
	}
	return v, nil
}

func (r *Report) attachDetailEvidence(ctx context.Context, tx *sql.Tx, f Filter) error {
	evidence, err := tx.PrepareContext(ctx, detailEvidenceSQL)
	if err != nil {
		return err
	}
	defer func() { _ = evidence.Close() }()
	for i, e := range r.Events {
		list, err := queryEventEvidence(ctx, evidence, e, f)
		if err != nil {
			return err
		}
		r.Events[i].Evidence = list
	}
	return nil
}

func queryEventEvidence(ctx context.Context, stmt *sql.Stmt, e Detail, f Filter) ([]Evidence, error) {
	others, err := stmt.QueryContext(ctx, e.ID, e.File, e.ID, e.Session)
	if err != nil {
		return nil, err
	}
	defer func() { _ = others.Close() }()
	var list []Evidence
	for others.Next() {
		var v Evidence
		if err = others.Scan(&v.File, &v.Profile, &v.Creator, &v.Account, &v.AccountBasis, &v.Client, &v.Session, &v.ID, &v.Line); err != nil {
			return nil, err
		}
		if matchesEvidenceFilter(v, f) {
			list = append(list, v)
		}
	}
	return list, others.Err()
}

func matchesEvidenceFilter(v Evidence, f Filter) bool {
	if f.Account != "" && v.Account != f.Account {
		return false
	}
	if f.Profile != "" && v.Profile != f.Profile {
		return false
	}
	if f.AccountBasis != "" && f.AccountBasis != v.AccountBasis {
		return false
	}
	if f.Creator != "" && f.Creator != v.Creator && (f.Creator != "unknown" || v.Creator != "") {
		return false
	}
	return true
}

func canUseTrendTable(f Filter) bool {
	if f.Profile != "" || f.AccountBasis != "" || f.Creator != "" || f.Project != "" || f.hasSubscriptionFilter() || f.Model != "" || f.Client != "" || f.Provider != "" || f.Account != "" || f.Session != "" || f.Connection != "" {
		return false
	}
	if f.From != nil && f.From.UnixMilli()%trendBucketMS != 0 {
		return false
	}
	return f.Until == nil || f.Until.UnixMilli()%trendBucketMS == 0
}

// A graph only needs total tokens for each client. Reuse the committed
// projection unless the selected dimensions or unaligned bounds require
// querying the ledger.
func trend(ctx context.Context, tx *sql.Tx, f Filter) ([]Group, error) {
	clause, args := f.clause()
	var b strings.Builder
	if canUseTrendTable(f) {
		b.WriteString("SELECT stamp,client,total FROM client_trend")
		b.WriteString(clause)
		b.WriteString(" AND total!=0 ORDER BY stamp,client")
	} else {
		b.WriteString("SELECT stamp/900000*900000 AS bucket,coalesce(client,'') AS tool,sum(total) FROM ledger")
		b.WriteString(clause)
		b.WriteString(" GROUP BY bucket,tool HAVING sum(total)!=0 ORDER BY bucket,tool")
	}
	rows, err := tx.QueryContext(ctx, b.String(), args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []Group
	for rows.Next() {
		var g Group
		var t int64
		if err = rows.Scan(&t, &g.Client, &g.Total); err != nil {
			return nil, err
		}
		g.Last = time.UnixMilli(t).UTC()
		out = append(out, g)
	}
	return out, rows.Err()
}
