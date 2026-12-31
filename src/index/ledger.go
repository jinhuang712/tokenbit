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

// LedgerEntry is one subscription over its own billing cycle or quota month.
type LedgerEntry struct {
	Subscription string          `json:"subscription"`
	Value        *ExpectedValue  `json:"expected_value"`
	Paid         *float64        `json:"recorded_spend_usd"`
	Accounts     []LedgerAccount `json:"accounts,omitempty"`
	ByReadings   bool            `json:"accounts_from_readings"`     // some requests do not say whose they are
	Unnamed      float64         `json:"unnamed_api_equivalent_usd"` // whose account nothing tells
	Days         []LedgerDay     `json:"-"`                          // none while the share is unknown
}

// LedgerAccount is the part of one account in the period.
type LedgerAccount struct {
	Account   string   `json:"account"`
	USD       float64  `json:"api_equivalent_usd"`
	Count     int64    `json:"observations"`
	Priced    int64    `json:"priced_observations"`
	WeekUSD   *float64 `json:"estimated_week_usd"`
	PeriodUSD *float64 `json:"estimated_period_usd"`
}

// Exceeded reports an estimate below what the account is known to have used.
func (a LedgerAccount) Exceeded() bool { return a.PeriodUSD != nil && a.USD > *a.PeriodUSD }

// LedgerDay is how much of the period's quota had gone by the end of a day.
type LedgerDay struct {
	Day   time.Time
	USD   float64
	Share float64
}

// ledger values every subscription over its own period. On the desktop the
// filter spans them all.
func (r *Report) ledger(ctx context.Context, tx *sql.Tx, q Request, p meter.Preferences) error {
	for _, sub := range ledgerSubscriptions(r.Filter.described(), p) {
		entry, err := r.ledgerEntry(ctx, tx, q, p, sub)
		if err != nil {
			return err
		}
		if entry.Value.Used.Count > 0 || entry.Value.PeriodUSD != nil {
			r.Ledger = append(r.Ledger, entry)
		}
	}
	if !q.Desktop {
		return nil
	}
	r.Filter = r.ledgerPeriod(q, p).bound(r.Filter, q.Now)
	return r.coverage(ctx, tx, q)
}

func (r *Report) ledgerPeriod(q Request, p meter.Preferences) period {
	if len(r.Ledger) == 0 {
		return billingPeriod(q.Now, p.BillingDay("", ""), q.BillingCycle)
	}
	all := period{r.Ledger[0].Value.From, r.Ledger[0].Value.End}
	for _, e := range r.Ledger {
		if e.Value.From.Before(all.from) {
			all.from = e.Value.From
		}
		if e.Value.End.After(all.end) {
			all.end = e.Value.End
		}
	}
	return all
}

// ledgerSubscriptions are the known ones, then those that only a binding names.
func ledgerSubscriptions(catalog meter.Catalog, p meter.Preferences) []string {
	var out []string
	add := func(sub string) {
		if sub != "" && sub != "unknown" && !slices.Contains(out, sub) {
			out = append(out, sub)
		}
	}
	for _, rule := range catalog.Candidates {
		add(rule.Subscription)
	}
	for _, d := range catalog.Subscriptions {
		add(d.ID)
	}
	for _, b := range p.Bindings {
		add(b.Subscription)
	}
	return out
}

func (r *Report) ledgerEntry(ctx context.Context, tx *sql.Tx, q Request, p meter.Preferences, sub string) (LedgerEntry, error) {
	one := &Report{Windows: r.Windows, Filter: Filter{Subscription: sub, Inferred: r.Filter.Inferred, catalog: r.Filter.catalog, kept: r.Filter.kept}, divided: true}
	entry := LedgerEntry{Subscription: sub}
	if err := one.expectedValue(ctx, tx, q, p, billingPeriod(q.Now, p.BillingDay(sub, ""), q.BillingCycle)); err != nil {
		return entry, err
	}
	v := one.Expected
	entry.Value = v
	one.Filter = period{v.From, v.End}.bound(one.Filter, q.Now)
	one.Economics = &Economics{}
	one.payments(p, one.Filter)
	one.costs(p)
	entry.Paid = one.Economics.PaidUSD
	if gauge := one.monthlyGauge(one.Filter, q.Now); v.ByLimits() && gauge != nil {
		return entry, entry.follow(ctx, tx, one.Filter, *gauge)
	}
	entry.accumulate(v.uses, *one.Filter.Until)
	entry.divide(v.uses)
	return entry, nil
}

// ledgerUse is what one owner used in a quarter of an hour.
type ledgerUse struct {
	at            time.Time
	owner         string // empty when the requests do not say
	usd           float64
	count, priced int64
}

// ledgerUses reads what every owner used and the sum of it all at once, since
// each reading of a period goes through all requests of every subscription.
func ledgerUses(ctx context.Context, tx *sql.Tx, f Filter) (all Summary, uses []ledgerUse, err error) {
	clause, args := f.clause()
	var q strings.Builder
	q.WriteString(`SELECT stamp/900000*900000 AS bucket,
 ` + requestOwner + ` AS owner,
 coalesce(sum(CASE WHEN measured THEN nano END),0),count(CASE WHEN measured THEN nano END),
 ` + summaryColumns + ` FROM ledger`)
	q.WriteString(clause)
	q.WriteString(" GROUP BY bucket,owner ORDER BY bucket,owner")
	rows, err := tx.QueryContext(ctx, q.String(), args...)
	if err != nil {
		return all, nil, err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var u ledgerUse
		var part Summary
		var stamp, nano int64
		if err = rows.Scan(append([]any{&stamp, &u.owner, &nano, &u.priced}, part.places()...)...); err != nil {
			return all, nil, err
		}
		all.add(part)
		if part.Count == 0 {
			continue // nothing here has a size
		}
		u.at, u.usd, u.count = time.UnixMilli(stamp), float64(nano)/nanoPerUnit, part.Count
		uses = append(uses, u)
	}
	all.finish()
	return all, uses, rows.Err()
}

// accumulate sums the usage day by day, as a part of the estimated period.
func (e *LedgerEntry) accumulate(uses []ledgerUse, until time.Time) {
	if e.Value.UsedShare == nil {
		return
	}
	var sum float64
	for day := localDay(e.Value.From); day.Before(until); day = MidnightAfter(day, 1) {
		for len(uses) > 0 && uses[0].at.Before(MidnightAfter(day, 1)) {
			sum += uses[0].usd
			uses = uses[1:]
		}
		e.Days = append(e.Days, LedgerDay{day, sum, sum / *e.Value.PeriodUSD})
	}
}

// follow takes the days from the official readings of the month, which count
// what every machine used. A day without a reading is left out.
func (e *LedgerEntry) follow(ctx context.Context, tx *sql.Tx, f Filter, gauge meter.Window) error {
	until := f.Until.Add(time.Millisecond) // the newest reading can be from this very moment
	f.Until = &until
	series, err := budgetSeries(ctx, tx, seriesQuery{Filter: f, minutes: gauge.Minutes})
	if err != nil {
		return err
	}
	for _, rows := range series {
		for _, reading := range rows {
			if sameMonth(reading, gauge) {
				e.read(*reading.Used/percentScale, localDay(reading.AsOf))
			}
		}
	}
	return nil
}

// sameMonth reports a reading of the gauge's own running month.
func sameMonth(s meter.Sample, gauge meter.Window) bool {
	return s.Account == gauge.Account && s.Pool == gauge.Pool && s.Period == gauge.Period && s.Used != nil && meter.SameWindowReset(s.Reset, gauge.Reset)
}

// read keeps the last share of each day.
func (e *LedgerEntry) read(share float64, day time.Time) {
	d := LedgerDay{day, share * *e.Value.PeriodUSD, share}
	if n := len(e.Days); n > 0 && e.Days[n-1].Day.Equal(day) {
		e.Days[n-1] = d
		return
	}
	e.Days = append(e.Days, d)
}

func localDay(t time.Time) time.Time { return Midnight(t.Local()) }

// divide gives the usage and the estimate of the period to its accounts.
func (e *LedgerEntry) divide(uses []ledgerUse) {
	v := e.Value
	for _, a := range v.Accounts {
		one := e.account(a.Account)
		if one.WeekUSD == nil {
			one.WeekUSD, one.PeriodUSD = new(float64), new(float64)
		}
		*one.WeekUSD += a.WeekUSD
		*one.PeriodUSD += a.WeekUSD * period{v.From, v.End}.days() / daysPerWeek
	}
	for _, u := range uses {
		if u.owner == "" {
			u.owner = v.readers.owner(u.at)
			e.ByReadings = true
		}
		if u.owner == "" {
			e.Unnamed += u.usd
			continue
		}
		one := e.account(u.owner)
		one.USD += u.usd
		one.Count += u.count
		one.Priced += u.priced
	}
	slices.SortFunc(e.Accounts, func(a, b LedgerAccount) int { return cmp.Compare(a.Account, b.Account) })
	if slices.ContainsFunc(e.Accounts, LedgerAccount.Exceeded) {
		v.LowerBound, v.AccountOver = true, true
	}
}

func (e *LedgerEntry) account(id string) *LedgerAccount {
	i := slices.IndexFunc(e.Accounts, func(a LedgerAccount) bool { return a.Account == id })
	if i < 0 {
		i = len(e.Accounts)
		e.Accounts = append(e.Accounts, LedgerAccount{Account: id})
	}
	return &e.Accounts[i]
}

// accountReaders are the accounts of a subscription, each with the time from
// its first to its last quota reading.
type accountReaders []accountReader

type accountReader struct {
	account     string
	first, last time.Time
}

func (rs *accountReaders) add(rows []meter.Sample) {
	first, last := rows[0].AsOf, rows[len(rows)-1].AsOf
	i := slices.IndexFunc(*rs, func(r accountReader) bool { return r.account == rows[0].Account })
	if i < 0 {
		*rs = append(*rs, accountReader{rows[0].Account, first, last})
		return
	}
	one := &(*rs)[i]
	if first.Before(one.first) {
		one.first = first
	}
	if last.After(one.last) {
		one.last = last
	}
}

// owner is the account that a request without a name belongs to: the one that
// was being read then, else the one that was read last before, else the one
// that was read first. While two were being read, nothing tells them apart.
func (rs accountReaders) owner(at time.Time) string {
	var during, before, after []accountReader
	for _, r := range rs {
		switch {
		case at.Before(r.first):
			after = append(after, r)
		case at.After(r.last):
			before = append(before, r)
		default:
			during = append(during, r)
		}
	}
	switch {
	case len(during) == 1:
		return during[0].account
	case len(during) > 1:
		return ""
	case len(before) > 0:
		return slices.MaxFunc(before, func(a, b accountReader) int { return a.last.Compare(b.last) }).account
	case len(after) > 0:
		return slices.MinFunc(after, func(a, b accountReader) int { return a.first.Compare(b.first) }).account
	}
	return ""
}
