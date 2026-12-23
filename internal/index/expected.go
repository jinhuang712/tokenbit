package index

import (
	"cmp"
	"context"
	"database/sql"
	"slices"
	"strings"
	"time"

	"github.com/jinhuang712/tokenbit/internal/meter"
)

const (
	daysPerWeek  = 7
	hoursPerDay  = 24
	evidenceDays = 30  // a new period starts with the readings of the last one
	maxUnpriced  = .01 // the share of tokens without a price that rounding hides
	unknownNames = "('','unknown')"
)

// ExpectedValue estimates what the quota of a subscription is worth at API
// prices over one billing period. A full week of an account is worth the
// usage between two readings over the share of the quota that went in
// between. Every account has a quota of its own, so their weeks add up.
//
// Only usage on this machine has a price here. Work done elsewhere moves the
// readings too, and makes the estimate too low. A plan with published limits
// is valued by those instead.
type ExpectedValue struct {
	Basis      string         `json:"basis"`
	Models     []string       `json:"basis_models,omitempty"` // that the limits are for
	From       time.Time      `json:"from"`
	End        time.Time      `json:"scheduled_end"`
	WeekUSD    *float64       `json:"estimated_week_usd"`
	PeriodUSD  *float64       `json:"estimated_period_usd"`
	LowerBound bool           `json:"lower_bound"` // some quota or usage could not be valued
	UsedShare  *float64       `json:"used_fraction"`
	Used       Summary        `json:"usage"` // on this machine
	Accounts   []AccountValue `json:"accounts"`

	readers accountReaders
}

// What an estimate rests on.
const (
	basisReadings = "readings"
	basisLimits   = "published_limits"
)

// Exceeded reports an estimate below what is known to have been used.
func (v *ExpectedValue) Exceeded() bool {
	return v.PeriodUSD != nil && v.UsedShare == nil && v.Used.Estimate != nil
}

// ByLimits reports an estimate from the published limits of a plan.
func (v *ExpectedValue) ByLimits() bool { return v.Basis == basisLimits }

// AccountValue is the estimate for the weekly quota of one account.
type AccountValue struct {
	Account string  `json:"account"`
	Pool    string  `json:"pool"`
	WeekUSD float64 `json:"estimated_week_usd"`
	LowUSD  float64 `json:"lowest_window_usd"`
	HighUSD float64 `json:"highest_window_usd"`
	Points  float64 `json:"observed_points"`
	Windows int     `json:"observed_windows"`
}

// poolModels finds the requests that draw on a pool, by a pattern for their
// models. The logs do not tell the models of any other pool apart.
var poolModels = map[string]string{"codex": "", "claude": "", "go": "", "gemini": "gemini%"}

type period struct{ from, end time.Time }

// days are whole, so that a change of the clock does not shift the estimate.
func (p period) days() float64 {
	const day = hoursPerDay * time.Hour
	return float64((p.end.Sub(p.from) + day/2) / day)
}

func (p period) running(now time.Time) bool { return p.end.After(now) }

// bound narrows a filter to the period, up to now while it runs.
func (p period) bound(f Filter, now time.Time) Filter {
	f.Group, f.From, f.Until = "", &p.from, &p.end
	if p.running(now) {
		f.Until = &now
	}
	return f
}

// billingPeriod bounds the period that now is in, or one that many before.
func billingPeriod(now time.Time, day, before int) period {
	start := cycleStart(now.Local(), day)
	// Calculate from the first of a month so the 29th–31st don't drift
	// after a short February.
	boundary := func(offset int) time.Time {
		last := time.Date(start.Year(), start.Month()+time.Month(offset)+1, 0, 0, 0, 0, 0, start.Location())
		return time.Date(last.Year(), last.Month(), min(day, last.Day()), 0, 0, 0, 0, last.Location())
	}
	return period{boundary(-before), boundary(1 - before)}
}

// quotaSpan is a stretch between two readings of one weekly window.
type quotaSpan struct {
	account, pool string
	from, until   time.Time
	points        float64
}

func (s quotaSpan) overlaps(o quotaSpan) bool {
	return s.account != o.account && s.pool == o.pool && s.from.Before(o.until) && o.from.Before(s.until)
}

// expectedValue fills the estimate for one period. A narrower filter has no
// estimate, since its usage is only a part of what moved the readings.
func (r *Report) expectedValue(ctx context.Context, tx *sql.Tx, q Request, p meter.Preferences, span period) error {
	if hasSubAccountFilter(r.Filter) {
		return nil
	}
	limits, err := r.limits(ctx, tx, q, p, span)
	if err != nil {
		return err
	}
	span = limits.period(span)
	used, err := r.usageIn(ctx, tx, span, q.Now)
	if err != nil {
		return err
	}
	v := &ExpectedValue{Basis: basisReadings, From: span.from, End: span.end, Used: used, Accounts: []AccountValue{}}
	r.Expected = v
	if limits != nil {
		v.publish(limits)
		return nil
	}
	f := span.bound(r.Filter, q.Now)
	if before := q.Now.AddDate(0, 0, -evidenceDays); span.running(q.Now) && before.Before(span.from) {
		f.From = &before
	}
	return v.estimate(ctx, tx, f, p.Resets)
}

// usageIn sums the period. The totals of the report's own range serve when
// that is the period, as it often is.
func (r *Report) usageIn(ctx context.Context, tx *sql.Tx, span period, now time.Time) (Summary, error) {
	if r.Filter.From != nil && r.Filter.From.Equal(span.from) {
		return r.Totals, nil
	}
	_, used, err := groupedContext(ctx, tx, span.bound(r.Filter, now))
	return used, err
}

// estimate values the readings that the filter selects.
func (v *ExpectedValue) estimate(ctx context.Context, tx *sql.Tx, f Filter, resets []meter.Reset) error {
	spans, err := v.spans(ctx, tx, f, resets)
	if err != nil {
		return err
	}
	if err := v.value(ctx, tx, f, spans); err != nil {
		return err
	}
	v.finish()
	return nil
}

// spans lists the stretches that are long enough to value, for each account
// from its richest series of readings.
func (v *ExpectedValue) spans(ctx context.Context, tx *sql.Tx, f Filter, resets []meter.Reset) ([]quotaSpan, error) {
	series, err := budgetSeries(ctx, tx, seriesQuery{Filter: f, minutes: weekMinutes})
	if err != nil {
		return nil, err
	}
	type scope struct{ account, pool string }
	best := map[scope][]quotaSpan{}
	seen := map[scope]bool{}
	for _, rows := range series {
		k := scope{rows[0].Account, rows[0].Pool}
		seen[k] = true
		v.readers.add(rows)
		if _, ok := poolModels[k.pool]; !ok {
			continue
		}
		if spans := weeklySpans(rows, resets, *f.From, *f.Until); spanPoints(spans) > spanPoints(best[k]) {
			best[k] = spans
		}
	}
	v.LowerBound = len(best) < len(seen)
	var out []quotaSpan
	for _, spans := range best {
		out = append(out, spans...)
	}
	slices.SortFunc(out, func(a, b quotaSpan) int {
		return cmp.Or(cmp.Compare(a.account, b.account), cmp.Compare(a.pool, b.pool), a.from.Compare(b.from))
	})
	return out, nil
}

func spanPoints(spans []quotaSpan) float64 {
	var sum float64
	for _, s := range spans {
		sum += s.points
	}
	return sum
}

func weeklySpans(rows []meter.Sample, resets []meter.Reset, from, until time.Time) []quotaSpan {
	segments := meter.SplitQuota(rows, resets, until)
	if len(segments) == 0 {
		return nil
	}
	prepareSegments(segments, from)
	var out []quotaSpan
	for i, s := range segments {
		if s.Samples == 0 || s.First.Used == nil || s.Last.Used == nil {
			continue
		}
		span := quotaSpan{account: s.First.Account, pool: s.First.Pool, points: *s.Last.Used - *s.First.Used}
		span.from, span.until = calibrationRange(segments, i)
		if opened := s.First.Reset.Add(-weekMinutes * time.Minute); s.Samples == 1 && s.Reset == nil && !s.First.Reset.IsZero() {
			// One reading still tells what went since its window opened.
			span.from, span.points = opened, *s.Last.Used
			span.until = time.UnixMilli(s.Last.AsOf.UnixMilli() + 1)
		}
		if span.points >= minCalibrationDelta && span.from.Before(span.until) {
			out = append(out, span)
		}
	}
	return out
}

// value prices the usage of every span and gathers it by account.
func (v *ExpectedValue) value(ctx context.Context, tx *sql.Tx, f Filter, spans []quotaSpan) error {
	var tokens, unpriced int64
	valued := map[string]bool{}
	for _, s := range spans {
		u, err := usageInSpan(ctx, tx, f, s)
		if err != nil {
			return err
		}
		shared := u.unnamed && slices.ContainsFunc(spans, s.overlaps)
		if u.nano == 0 || shared {
			continue
		}
		tokens += u.total
		unpriced += u.unpriced
		valued[s.account+"|"+s.pool] = true
		v.add(s, float64(u.nano)/nanoPerUnit)
	}
	for _, s := range spans {
		v.LowerBound = v.LowerBound || !valued[s.account+"|"+s.pool]
	}
	v.LowerBound = v.LowerBound || float64(unpriced) > maxUnpriced*float64(tokens)
	return nil
}

// add takes a span into its account. WeekUSD holds the plain sum until finish.
func (v *ExpectedValue) add(s quotaSpan, usd float64) {
	full := usd / s.points * percentScale
	i := slices.IndexFunc(v.Accounts, func(a AccountValue) bool { return a.Account == s.account && a.Pool == s.pool })
	if i < 0 {
		i = len(v.Accounts)
		v.Accounts = append(v.Accounts, AccountValue{Account: s.account, Pool: s.pool, LowUSD: full, HighUSD: full})
	}
	a := &v.Accounts[i]
	a.WeekUSD += usd
	a.Points += s.points
	a.Windows++
	a.LowUSD, a.HighUSD = min(a.LowUSD, full), max(a.HighUSD, full)
}

func (v *ExpectedValue) finish() {
	if len(v.Accounts) == 0 {
		v.LowerBound = false
		return
	}
	var week float64
	for i := range v.Accounts {
		a := &v.Accounts[i]
		a.WeekUSD *= percentScale / a.Points
		week += a.WeekUSD
	}
	whole := week * period{v.From, v.End}.days() / daysPerWeek
	v.WeekUSD, v.PeriodUSD = &week, &whole
	v.shareUsed()
}

// shareUsed is the known usage as a part of the whole. It stays unknown when
// none of the usage has a price. More than the whole cannot have been used:
// the readings then moved for work elsewhere, and the whole is worth more.
func (v *ExpectedValue) shareUsed() {
	var usd float64
	switch {
	case v.Used.Estimate != nil:
		usd = *v.Used.Estimate
	case v.Used.Count > 0:
		return
	}
	share := usd / *v.PeriodUSD
	if share > 1 {
		v.LowerBound = true
		return
	}
	v.UsedShare = &share
}

type spanUsage struct {
	nano, total, unpriced int64
	unnamed               bool // some requests do not say whose they are
}

// usageInSpan sums the requests that moved the readings of a span. A request
// that names another account did not.
func usageInSpan(ctx context.Context, tx *sql.Tx, f Filter, s quotaSpan) (spanUsage, error) {
	f.From, f.Until = &s.from, &s.until
	clause, args := f.clause()
	var q strings.Builder
	q.WriteString(`SELECT coalesce(sum(nano),0),coalesce(sum(total),0),coalesce(sum(CASE WHEN nano IS NULL THEN total END),0),
 coalesce(max(account IN ` + unknownNames + ` AND creator IN ` + unknownNames + `),0) FROM ledger`)
	q.WriteString(clause)
	q.WriteString(` AND measured AND kind IN ('included','unknown')
 AND (account=? OR account IN ` + unknownNames + ` AND (creator=? OR creator IN ` + unknownNames + `))`)
	args = append(args, s.account, s.account)
	if models := poolModels[s.pool]; models != "" {
		q.WriteString(" AND model LIKE ?")
		args = append(args, models)
	}
	var u spanUsage
	err := tx.QueryRowContext(ctx, q.String(), args...).Scan(&u.nano, &u.total, &u.unpriced, &u.unnamed)
	return u, err
}
