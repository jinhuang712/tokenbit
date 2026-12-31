package index

import (
	"bytes"
	"context"
	"database/sql"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/jinhuang712/tokenbit/src/codex"
	"github.com/jinhuang712/tokenbit/src/meter"
)

const maxSQLCutBuckets = 64

type budgetUsageKey struct {
	account, subscription, profile string
}

type budgetScope struct {
	account, subscription string
}

type budgetUsagePoint struct {
	stamp int64
	codex.Tokens
	count, comparable, denominator, priced, nano int64
}

func (p budgetUsagePoint) summary() Summary {
	return Summary{Tokens: p.Tokens, Count: p.count, Comparable: p.comparable, Denominator: p.denominator, Priced: p.priced, Nano: p.nano}
}

// Bound usage shares one series across clients and profiles. The Codex proxy
// has its own series per profile so a gauge can only match its account-scoped logs.
type budgetUsage map[budgetUsageKey][]budgetUsagePoint

const budgetUsageColumns = `stamp,input,cached*comparable AS cache_read,written,output,reasoning,total,comparable,input*comparable AS comparable_input,nano`

const boundScopeCutSQL = `SELECT sum(input),sum(cached*comparable),sum(written),sum(output),sum(reasoning),sum(total),
 sum(comparable),sum(input*comparable),count(*),count(nano),coalesce(sum(nano),0)
 FROM ledger WHERE account=? AND subscription=? AND stamp>=? AND stamp<?
 AND measured AND binding='local_binding' AND kind='included'`

type budgetCut struct {
	bucket, lo, hi int64
}

func loadBudgetUsage(tx *sql.Tx, f Filter, bounds ...int64) (*budgetUsage, error) {
	return loadBudgetUsageContext(context.Background(), tx, f, nil, bounds)
}

type budgetLoadPlan struct {
	scopes []budgetScope
	bounds []int64
	cuts   []budgetCut
}

func loadBudgetUsageContext(ctx context.Context, tx *sql.Tx, f Filter, scopes []budgetScope, bounds []int64) (*budgetUsage, error) {
	if f.From == nil || f.Until == nil || f.Until.Before(*f.From) {
		return nil, ErrFilter
	}
	usage := make(budgetUsage)
	bounds = normalizeBudgetBounds(bounds)
	if len(bounds) < 2 {
		return &usage, nil
	}
	cuts := buildBudgetCuts(bounds, f.From.UnixMilli(), f.Until.UnixMilli())
	if len(cuts) == 0 {
		return &usage, nil
	}
	plan := budgetLoadPlan{scopes: resolveBoundScopes(f, scopes), bounds: bounds, cuts: cuts}
	if err := usage.loadBound(ctx, tx, f, plan); err != nil {
		return nil, err
	}
	if f.matchesSubscription("chatgpt") {
		if err := usage.loadCodexProxy(ctx, tx, f, plan); err != nil {
			return nil, err
		}
	}
	return &usage, nil
}

func resolveBoundScopes(f Filter, scopes []budgetScope) []budgetScope {
	if len(scopes) > 0 {
		return scopes
	}
	if f.Account != "" && f.Subscription != "" && meter.ValidAccount(f.Account) && isBoundSubscription(f.Subscription) {
		return []budgetScope{{account: f.Account, subscription: f.Subscription}}
	}
	return nil
}

func isBoundSubscription(sub string) bool {
	return sub == "chatgpt" || sub == "claude" || sub == "opencode-go"
}

func normalizeBudgetBounds(bounds []int64) []int64 {
	if len(bounds) == 0 {
		return nil
	}
	slices.Sort(bounds)
	return slices.Compact(bounds)
}

func buildBudgetCuts(bounds []int64, fromMS, untilMS int64) []budgetCut {
	cuts := make([]budgetCut, 0, len(bounds)-1)
	for i := range len(bounds) - 1 {
		lo := max(bounds[i], fromMS)
		hi := min(bounds[i+1], untilMS)
		if lo < hi {
			cuts = append(cuts, budgetCut{bucket: bounds[i], lo: lo, hi: hi})
		}
	}
	return cuts
}

func (b budgetUsage) loadBound(ctx context.Context, tx *sql.Tx, f Filter, plan budgetLoadPlan) error {
	if len(plan.scopes) > 0 && len(plan.cuts) <= maxSQLCutBuckets {
		return b.loadBoundScopes(ctx, tx, plan.scopes, plan.cuts)
	}
	from, until := time.UnixMilli(plan.cuts[0].lo), time.UnixMilli(plan.cuts[len(plan.cuts)-1].hi)
	clause, args := (Filter{From: &from, Until: &until, Account: f.Account, Subscription: f.Subscription, Subscriptions: f.Subscriptions}).clause()
	var q strings.Builder
	q.WriteString(`SELECT account,subscription,'',`)
	q.WriteString(budgetUsageColumns)
	q.WriteString(` FROM ledger`)
	q.WriteString(clause)
	q.WriteString(` AND measured AND binding='local_binding' AND kind='included'
 AND account NOT IN ('','unknown','multiple') AND subscription IN ('chatgpt','claude','opencode-go') AND subscription NOT IN ` + unknownNames + `
 ORDER BY stamp`)
	return b.loadStream(ctx, tx, plan.bounds, q.String(), args)
}

func (b budgetUsage) loadBoundScopes(ctx context.Context, tx *sql.Tx, scopes []budgetScope, cuts []budgetCut) error {
	stmt, err := tx.PrepareContext(ctx, boundScopeCutSQL)
	if err != nil {
		return err
	}
	defer func() { _ = stmt.Close() }()
	for _, sc := range scopes {
		if err = b.loadOneBoundScope(ctx, stmt, sc, cuts); err != nil {
			return err
		}
	}
	return nil
}

func (b budgetUsage) loadOneBoundScope(ctx context.Context, stmt *sql.Stmt, sc budgetScope, cuts []budgetCut) error {
	key := budgetUsageKey{account: sc.account, subscription: sc.subscription}
	for _, c := range cuts {
		var in, cached, written, out, reason, total, comp, denom sql.NullInt64
		var count, priced, nano int64
		err := stmt.QueryRowContext(ctx, sc.account, sc.subscription, c.lo, c.hi).Scan(
			&in, &cached, &written, &out, &reason, &total, &comp, &denom, &count, &priced, &nano,
		)
		if err != nil {
			return err
		}
		if count == 0 {
			continue
		}
		b.appendPrefix(key, c.bucket, Summary{
			Input: in.Int64, Cached: cached.Int64, Written: written.Int64,
			Output: out.Int64, Reasoning: reason.Int64, Total: total.Int64,
			Comparable: comp.Int64, Denominator: denom.Int64, Count: count, Priced: priced, Nano: nano,
		})
	}
	return nil
}

func (b budgetUsage) loadCodexProxy(ctx context.Context, tx *sql.Tx, f Filter, plan budgetLoadPlan) error {
	from, until := time.UnixMilli(plan.cuts[0].lo), time.UnixMilli(plan.cuts[len(plan.cuts)-1].hi)
	clause, args := (Filter{From: &from, Until: &until, Creator: f.Account}).clause()
	// Parse each committed stream cursor once, even for a long session.
	// The ledger resolves request identities. Alternate measured copies can
	// still rule out the proxy when they show a distinct route or binding.
	var q strings.Builder
	q.WriteString(`WITH candidates AS MATERIALIZED (
 SELECT file,id,session,creator,profile,`)
	q.WriteString(budgetUsageColumns)
	q.WriteString(` FROM ledger`)
	q.WriteString(clause)
	q.WriteString(` AND measured AND client||'|'||connection IN ('codex|openai','codex|default') AND client='codex' AND provider IN ('openai','default') AND connection IN ('openai','default')
 AND subscription='unknown' AND kind='unknown' AND binding='no_billing_evidence'
 AND account='unknown' AND account_basis='creator_only'
 AND creator NOT IN ('','unknown','multiple') AND profile NOT IN ('','multiple')
 ), scoped AS MATERIALIZED (
 SELECT s.file,s.session,json_extract(CAST(s.state AS TEXT),'$.Profile') AS profile,
 json_extract(CAST(s.state AS TEXT),'$.Cursor.Account') AS creator
 FROM (SELECT DISTINCT file FROM candidates) c JOIN streams s ON s.file=c.file
 WHERE s.client='codex' AND json_extract(CAST(s.state AS TEXT),'$.Cursor.AccountScoped')=1
 )
 SELECT c.creator,'chatgpt',c.profile,c.stamp,c.input,c.cache_read,c.written,c.output,c.reasoning,c.total,c.comparable,c.comparable_input,c.nano
 FROM candidates c JOIN scoped s ON (s.file,s.session,s.profile,s.creator)=(c.file,c.session,c.profile,c.creator)
 WHERE NOT EXISTS (
 SELECT 1 FROM facts other WHERE other.id=c.id AND other.file<>c.file AND other.measured
 AND (other.client<>'codex' OR other.provider NOT IN ('openai','default') OR other.connection NOT IN ('openai','default')
 OR other.binding<>'no_billing_evidence')
 )
 ORDER BY c.stamp`)
	return b.loadStream(ctx, tx, plan.bounds, q.String(), args)
}

func (b budgetUsage) loadStream(ctx context.Context, tx *sql.Tx, bounds []int64, query string, args []any) error {
	rows, err := tx.QueryContext(ctx, query, args...)
	if err != nil {
		return err
	}
	defer func() { _ = rows.Close() }()
	var lastKey budgetUsageKey
	var rawAcct, rawSub, rawProf sql.RawBytes
	var stamp int64
	var measured Summary
	var nano sql.NullInt64
	// Rows are chronological across accounts. Coalesce all requests
	// between consecutive cuts into one prefix entry per account.
	for rows.Next() {
		if err = rows.Scan(&rawAcct, &rawSub, &rawProf, &stamp, &measured.Input, &measured.Cached, &measured.Written,
			&measured.Output, &measured.Reasoning, &measured.Total, &measured.Comparable, &measured.Denominator, &nano); err != nil {
			return err
		}
		bucket, ok := advanceBounds(&bounds, stamp)
		if !ok {
			continue
		}
		lastKey = internUsageKey(lastKey, rawAcct, rawSub, rawProf)
		measured.Count, measured.Priced, measured.Nano = 1, 0, nano.Int64
		if nano.Valid {
			measured.Priced = 1
		}
		b.appendPrefix(lastKey, bucket, measured)
	}
	return rows.Err()
}

func advanceBounds(bounds *[]int64, stamp int64) (int64, bool) {
	b := *bounds
	for len(b) > 1 && stamp >= b[1] {
		b = b[1:]
	}
	*bounds = b
	if len(b) <= 1 || stamp < b[0] {
		return 0, false
	}
	return b[0], true
}

func internUsageKey(prev budgetUsageKey, acct, sub, prof []byte) budgetUsageKey {
	if !bytes.Equal(acct, []byte(prev.account)) {
		prev.account = string(acct)
	}
	if !bytes.Equal(sub, []byte(prev.subscription)) {
		prev.subscription = string(sub)
	}
	if !bytes.Equal(prof, []byte(prev.profile)) {
		prev.profile = string(prof)
	}
	return prev
}

func (b budgetUsage) appendPrefix(key budgetUsageKey, stamp int64, measured Summary) {
	points := b[key]
	if n := len(points); n > 0 {
		last := points[n-1]
		measured.add(last.summary())
		if stamp == last.stamp {
			points = points[:n-1]
		}
	}
	b[key] = append(points, budgetUsagePoint{
		stamp: stamp, Tokens: measured.Tokens, count: measured.Count,
		comparable: measured.Comparable, denominator: measured.Denominator, priced: measured.Priced, nano: measured.Nano,
	})
}

func (b *budgetUsage) sum(scope meter.Sample, start, end time.Time) Summary {
	if !start.Before(end) || !meter.ValidAccount(scope.Account) || !supportedBudgetScope(scope) {
		return Summary{}
	}
	key := budgetUsageKey{account: scope.Account, subscription: scope.Subscription}
	s := budgetUsageBetween((*b)[key], start.UnixMilli(), end.UnixMilli())
	s.Attributed = s.Total
	if scope.Subscription == "chatgpt" && scope.Profile != "" {
		key.profile = scope.Profile
		proxy := budgetUsageBetween((*b)[key], start.UnixMilli(), end.UnixMilli())
		proxy.Unassigned, proxy.UnassignedRequests = proxy.Count, proxy.Count
		s.add(proxy)
	}
	s.finish()
	return s
}

func supportedBudgetScope(s meter.Sample) bool {
	switch s.Subscription {
	case "chatgpt":
		return s.Client == "codex" && s.Pool == "codex"
	case "claude":
		return s.Client == "claude" && s.Pool == "claude" && s.Origin != "claude_history"
	case "opencode-go":
		return s.Client == "opencode" && s.Pool == "go"
	}
	return false
}

func budgetUsageBetween(points []budgetUsagePoint, start, end int64) Summary {
	at := func(stamp int64) Summary {
		i := sort.Search(len(points), func(i int) bool { return points[i].stamp >= stamp })
		if i == 0 {
			return Summary{}
		}
		return points[i-1].summary()
	}
	s, before := at(end), at(start)
	s.Input -= before.Input
	s.Cached -= before.Cached
	s.Written -= before.Written
	s.Output -= before.Output
	s.Reasoning -= before.Reasoning
	s.Total -= before.Total
	s.Comparable -= before.Comparable
	s.Denominator -= before.Denominator
	s.Count -= before.Count
	s.Nano -= before.Nano
	s.Priced -= before.Priced
	return s
}
