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

// requestOwner is the account that a request itself tells of: the one that it
// was sent with, else the one that its log belongs to. It is empty for neither.
const requestOwner = "CASE WHEN account NOT IN " + unknownNames + " THEN account WHEN creator NOT IN " + unknownNames + " THEN creator ELSE '' END"

// accountTimes are the times at which requests without an owner belong to the
// picked accounts of a subscription.
type accountTimes map[string]string // JSON arrays of quarter-hour bucket IDs

// PickAccount narrows a picked subscription to an account, and each further
// call adds one more. A subscription without any stays whole. The desktop account page,
// its model analysis and scoped quota cycles share this attribution rule.
func (f *Filter) PickAccount(subscription, account string) {
	if subscription == "" || account == "" {
		return
	}
	picks := []string{subscription + "|" + account}
	if f.accounts != "" {
		picks = append(picks, strings.Split(f.accounts, "\n")...)
	}
	slices.Sort(picks)
	f.accounts = strings.Join(slices.Compact(picks), "\n")
}

// accountList has the picked accounts of a subscription, none for all.
func (f Filter) accountList(subscription string) []string {
	var out []string
	for pick := range strings.SplitSeq(f.accounts, "\n") {
		if sub, account, ok := strings.Cut(pick, "|"); ok && sub == subscription {
			out = append(out, account)
		}
	}
	return out
}

// matchesAccount reports an account of a subscription that the picked ones let
// through.
func (f Filter) matchesAccount(subscription, account string) bool {
	list := f.accountList(subscription)
	return len(list) == 0 || slices.Contains(list, account)
}

// accountClause matches the requests of the picked accounts of a subscription.
// It is empty for all.
func (f Filter) accountClause(subscription string) (string, []any) {
	list := f.accountList(subscription)
	if len(list) == 0 {
		return "", nil
	}
	expr, args := anyOf(requestOwner, list)
	if f.unnamed == nil || (*f.unnamed)[subscription] == "" {
		return expr, args
	}
	// Bind the selected buckets once. A long OR of intervals can exceed
	// SQLite's expression depth limit on accounts with a long history.
	const inferred = requestOwner + "='' AND stamp/900000 IN (SELECT value FROM json_each(?))"
	return "(" + expr + " OR " + inferred + ")", append(args, (*f.unnamed)[subscription])
}

// cycleDay is the billing day of the picked accounts, or of the subscription
// without any. Accounts with different days share no cycle.
func (f Filter) cycleDay(p meter.Preferences) (day int, shared bool) {
	day = p.BillingDay(f.Subscription, f.Account)
	list := f.accountList(f.Subscription)
	if len(list) == 0 {
		return day, true
	}
	first := p.BillingDay(f.Subscription, list[0])
	for _, account := range list[1:] {
		if p.BillingDay(f.Subscription, account) != first {
			return day, false
		}
	}
	return first, true
}

// inferAccounts finds the times of the picked accounts, once for all figures
// of the report.
func (r *Report) inferAccounts(ctx context.Context, tx *sql.Tx, q Request, p meter.Preferences) error {
	times := accountTimes{}
	for _, sub := range r.Filter.subscriptionList() {
		if len(r.Filter.accountList(sub)) == 0 {
			continue
		}
		buckets, err := r.Filter.unnamedTimes(ctx, tx, sub, p.BillingDay(sub, ""), q.Now)
		if err != nil {
			return err
		}
		if len(buckets) > 0 {
			encoded, err := json.Marshal(buckets)
			if err != nil {
				return err
			}
			times[sub] = string(encoded)
		}
	}
	if len(times) > 0 {
		r.Filter.unnamed = &times
	}
	return nil
}

// unnamedTimes goes by the readings of each billing cycle, as the ledger does,
// so that both give a request to the same account.
func (f Filter) unnamedTimes(ctx context.Context, tx *sql.Tx, sub string, day int, now time.Time) ([]int64, error) {
	buckets, err := unnamedBuckets(ctx, tx, Filter{Subscription: sub, Inferred: f.Inferred, catalog: f.catalog})
	if err != nil {
		return nil, err
	}
	var selected []int64
	var cycle period
	var readers accountReaders
	for _, at := range buckets {
		if !at.Before(cycle.end) {
			cycle = billingPeriod(at, day, 0)
			if readers, err = quotaReaders(ctx, tx, cycle.evidence(Filter{Subscription: sub}, now)); err != nil {
				return nil, err
			}
		}
		if f.matchesAccount(sub, readers.owner(at)) {
			selected = append(selected, at.UnixMilli()/trendBucketMS)
		}
	}
	return selected, nil
}

// unnamedBuckets lists the quarter hours with requests that have no owner.
func unnamedBuckets(ctx context.Context, tx *sql.Tx, f Filter) ([]time.Time, error) {
	clause, args := f.clause()
	var q strings.Builder
	q.WriteString("SELECT DISTINCT stamp/900000*900000 AS bucket FROM ledger")
	q.WriteString(clause)
	q.WriteString(" AND " + requestOwner + "='' ORDER BY bucket")
	rows, err := tx.QueryContext(ctx, q.String(), args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []time.Time
	for rows.Next() {
		var stamp int64
		if err := rows.Scan(&stamp); err != nil {
			return nil, err
		}
		out = append(out, time.UnixMilli(stamp))
	}
	return out, rows.Err()
}

func quotaReaders(ctx context.Context, tx *sql.Tx, f Filter) (accountReaders, error) {
	series, err := budgetSeries(ctx, tx, seriesQuery{Filter: f, minutes: weekMinutes})
	if err != nil {
		return nil, err
	}
	var readers accountReaders
	for _, rows := range series {
		readers.add(rows)
	}
	return readers, nil
}
