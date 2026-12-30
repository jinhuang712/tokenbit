package index

import (
	"cmp"
	"context"
	"database/sql"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"
)

// Finding is a project that changed much from one week to the next.
type Finding struct {
	Project string  `json:"project"`
	Reason  string  `json:"reason"`
	Before  Summary `json:"before"`
	Now     Summary `json:"now"`
	Text    string  `json:"text"`
}

// Weekly compares a week with the same part of the week before it.
type Weekly struct {
	Previous      Filter             `json:"previous_filter"`
	Baseline      Summary            `json:"previous_totals"`
	Findings      []Finding          `json:"findings"`
	Models        []WeekModel        `json:"models"` // the largest change of tokens first
	Subscriptions []WeekSubscription `json:"subscriptions"`
	Speed         Change             `json:"tokens_per_second"`
	Quota         Change             `json:"highest_weekly_used_percent"`
	Refusals      Change             `json:"windows_refused"`
	RefusedBy     []string           `json:"-"` // the clients whose logs tell of Refusals
	Days          []WeekDay          `json:"-"` // both weeks whole, up to now
}

// Change is one figure of both weeks. Null is unknown, which is not zero.
type Change struct {
	Before *float64 `json:"before"`
	Now    *float64 `json:"now"`
}

// WeekModel is what a model used, and how fast it wrote.
type WeekModel struct {
	Model  string `json:"model"`
	Tokens Change `json:"total_tokens"`
	Speed  Change `json:"tokens_per_second"`
}

// WeekSubscription is what the usage of a subscription is worth, and the most
// of its weekly quota that was used. Requests that say nothing about who pays
// count for the subscription that their client points to.
type WeekSubscription struct {
	Subscription              string `json:"subscription"`
	USD                       Change `json:"api_equivalent_usd"`
	Partial                   bool   `json:"partial_prices"`
	PartialBefore, PartialNow bool   `json:"-"` // the columns behind the combined CLI flag
	Quota                     Change `json:"highest_weekly_used_percent"`
}

// WeekDay is what a day was worth, by subscription.
type WeekDay struct {
	Day time.Time
	USD map[string]float64
}

func (r *Report) weekly(ctx context.Context, tx *sql.Tx, f Filter) error {
	if f.From == nil || f.Until == nil || !f.Until.After(*f.From) || f.Until.Sub(*f.From) > 7*24*time.Hour+time.Hour {
		return ErrFilter
	}
	f.Group = "project"
	now, t, err := groupedContext(ctx, tx, f)
	if err != nil {
		return err
	}
	r.Totals = t
	from, until := f.From.AddDate(0, 0, -7), f.Until.AddDate(0, 0, -7)
	f.From, f.Until = &from, &until
	prev, baseline, err := groupedContext(ctx, tx, f)
	if err != nil {
		return err
	}
	r.Weekly = &Weekly{Previous: f, Baseline: baseline, Findings: buildWeeklyFindings(prev, now)}
	return r.compareWeeks(ctx, tx, weeks{*r.Filter.From, *r.Filter.Until})
}

const maxWeeklyFindings = 3

func buildWeeklyFindings(prev, now []Group) []Finding {
	facts := map[string]Finding{}
	for _, v := range prev {
		facts[v.Key] = Finding{Project: v.Key, Before: v.Summary}
	}
	for _, v := range now {
		p := facts[v.Key]
		p.Project = v.Key
		p.Now = v.Summary
		facts[v.Key] = p
	}
	var all []Finding
	for _, v := range facts {
		if v.Before.Count == 0 && v.Now.Count == 0 {
			continue
		}
		all = append(all, classifyWeeklyFinding(v))
	}
	slices.SortFunc(all, compareWeeklyFindings)
	limit := min(len(all), maxWeeklyFindings)
	out := make([]Finding, 0, limit)
	return append(out, all[:limit]...)
}

func classifyWeeklyFinding(v Finding) Finding {
	a, b := v.Before, v.Now
	switch {
	case a.Count == 0 || b.Count == 0:
		v.Reason = "no_comparable_baseline"
		v.Text = fmt.Sprintf("%d requests this week and %d the week before, nothing to compare", b.Count, a.Count)
	case a.Priced < a.Count || b.Priced < b.Count || a.Estimate == nil || b.Estimate == nil:
		v.Reason = "partial_prices"
		v.Text = fmt.Sprintf("requests %d → %d, %d of this week have a price, sums hold known prices only", a.Count, b.Count, b.Priced)
	case a.Count != b.Count && a.Nano/a.Count == b.Nano/b.Count:
		v.Reason = "volume"
		v.Text = fmt.Sprintf("requests %d → %d, value per request still $%.4f", a.Count, b.Count, *b.Estimate/float64(b.Count))
	default:
		v.Reason = "unit_and_volume"
		v.Text = fmt.Sprintf("requests %d → %d, value per request $%.4f → $%.4f", a.Count, b.Count, *a.Estimate/float64(a.Count), *b.Estimate/float64(b.Count))
	}
	return v
}

func compareWeeklyFindings(a, b Finding) int {
	da := absInt64(a.Now.Total - a.Before.Total)
	db := absInt64(b.Now.Total - b.Before.Total)
	return cmp.Or(cmp.Compare(db, da), cmp.Compare(a.Project, b.Project))
}

func absInt64(n int64) int64 {
	if n < 0 {
		return -n
	}
	return n
}

// weeks bounds the week of a report. The week before it is seven days
// earlier, by the calendar.
type weeks struct{ from, until time.Time }

func (w weeks) before() weeks {
	return weeks{w.from.AddDate(0, 0, -daysPerWeek), w.until.AddDate(0, 0, -daysPerWeek)}
}

// The two sides of a comparison.
const (
	sideBefore = iota
	sideNow
	sides
)

// side tells which of the two weeks a time is in. The rest of the week before
// is in neither.
func (w weeks) side(t time.Time) (int, bool) {
	b := w.before()
	switch {
	case !t.Before(w.from):
		return sideNow, t.Before(w.until)
	case !t.Before(b.from):
		return sideBefore, t.Before(b.until)
	}
	return 0, false
}

func (c *Change) at(side int) **float64 {
	if side == sideNow {
		return &c.Now
	}
	return &c.Before
}

// raise keeps the highest value.
func raise(p **float64, v float64) {
	if *p == nil || **p < v {
		*p = &v
	}
}

func known(p *float64) float64 {
	if p == nil {
		return 0
	}
	return *p
}

func (r *Report) compareWeeks(ctx context.Context, tx *sql.Tx, w weeks) error {
	f := r.Filter
	from := w.before().from
	f.From = &from
	uses, err := weekUses(ctx, tx, f, w)
	if err != nil {
		return err
	}
	r.Weekly.sum(uses, w)
	if err := r.weeklySpeeds(ctx, tx, f, w); err != nil {
		return err
	}
	if hasSubAccountFilter(f) {
		return nil // readings and refusals are of the whole subscription
	}
	r.weeklyRefusals(w)
	return r.weeklyQuotas(ctx, tx, f, w)
}

// weekUse is what one model used in a quarter of an hour.
type weekUse struct {
	at                          time.Time
	model, subscription         string
	tokens, nano, count, priced int64
}

func weekUses(ctx context.Context, tx *sql.Tx, f Filter, w weeks) ([]weekUse, error) {
	clause, args := f.clause()
	var q strings.Builder
	// The end of the week before can lie within a quarter of an hour.
	q.WriteString(`SELECT max(stamp),model,subscription,coalesce(client,''),coalesce(connection,''),
 binding='no_billing_evidence' AND account_basis NOT LIKE 'conflicting_%' AS open,
 sum(total),coalesce(sum(nano),0),count(*),count(nano) FROM ledger`)
	q.WriteString(clause)
	q.WriteString(" AND measured GROUP BY stamp/900000,stamp<?,model,subscription,client,connection,open ORDER BY max(stamp)")
	rows, err := tx.QueryContext(ctx, q.String(), append(args, w.before().until.UnixMilli())...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	catalog := f.described()
	var out []weekUse
	for rows.Next() {
		var u weekUse
		var stamp int64
		var client, connection string
		var open bool
		if err := rows.Scan(&stamp, &u.model, &u.subscription, &client, &connection, &open, &u.tokens, &u.nano, &u.count, &u.priced); err != nil {
			return nil, err
		}
		u.at = time.UnixMilli(stamp)
		if candidate := catalog.Candidate(client, connection); u.subscription == "unknown" && open && f.infers(candidate) {
			u.subscription = candidate
		}
		out = append(out, u)
	}
	return out, rows.Err()
}

// weekSum is what something used in the two weeks.
type weekSum struct{ tokens, nano, count, priced [sides]int64 }

func (s *weekSum) add(u weekUse, side int) {
	s.tokens[side] += u.tokens
	s.nano[side] += u.nano
	s.count[side] += u.count
	s.priced[side] += u.priced
}

func (s *weekSum) tokenChange() Change {
	before, now := float64(s.tokens[sideBefore]), float64(s.tokens[sideNow])
	return Change{&before, &now}
}

// usd is unknown when nothing that was used has a price.
func (s *weekSum) usd() Change {
	var c Change
	for side := range sides {
		if s.count[side] == 0 || s.priced[side] > 0 {
			raise(c.at(side), float64(s.nano[side])/nanoPerUnit)
		}
	}
	return c
}

// sum adds the usage up by model, by subscription and by day.
func (v *Weekly) sum(uses []weekUse, w weeks) {
	models, subs := map[string]*weekSum{}, map[string]*weekSum{}
	add := func(sums map[string]*weekSum, key string, u weekUse, side int) {
		if sums[key] == nil {
			sums[key] = &weekSum{}
		}
		sums[key].add(u, side)
	}
	for _, u := range uses {
		v.day(localDay(u.at)).USD[u.subscription] += float64(u.nano) / nanoPerUnit
		if side, ok := w.side(u.at); ok {
			add(models, u.model, u, side)
			add(subs, u.subscription, u, side)
		}
	}
	for model, s := range models {
		v.Models = append(v.Models, WeekModel{Model: model, Tokens: s.tokenChange()})
	}
	slices.SortFunc(v.Models, func(a, b WeekModel) int {
		return cmp.Or(cmp.Compare(b.Tokens.size(), a.Tokens.size()), cmp.Compare(a.Model, b.Model))
	})
	for sub, s := range subs {
		before, now := s.priced[sideBefore] != s.count[sideBefore], s.priced[sideNow] != s.count[sideNow]
		v.Subscriptions = append(v.Subscriptions, WeekSubscription{Subscription: sub, USD: s.usd(), Partial: before || now, PartialBefore: before, PartialNow: now})
	}
	slices.SortFunc(v.Subscriptions, func(a, b WeekSubscription) int {
		return cmp.Or(cmp.Compare(known(b.USD.Now), known(a.USD.Now)), cmp.Compare(known(b.USD.Before), known(a.USD.Before)), cmp.Compare(a.Subscription, b.Subscription))
	})
}

// size is how far the two figures are apart.
func (c Change) size() float64 { return math.Abs(known(c.Now) - known(c.Before)) }

// day finds the day of a time, which comes in order.
func (v *Weekly) day(day time.Time) *WeekDay {
	if n := len(v.Days); n == 0 || !v.Days[n-1].Day.Equal(day) {
		v.Days = append(v.Days, WeekDay{day, map[string]float64{}})
	}
	return &v.Days[len(v.Days)-1]
}

// weeklySpeeds averages each model and all of them. It reads the days that
// the model page reads, so both leave out the same replies.
func (r *Report) weeklySpeeds(ctx context.Context, tx *sql.Tx, f Filter, w weeks) error {
	if first := firstReferenceDay(w.until.Local()); first.Before(*f.From) {
		f.From = &first
	}
	f.Group = "model"
	byModel, err := loadWritings(ctx, tx, f)
	if err != nil {
		return err
	}
	var before, now writings
	for key, all := range byModel {
		kept := all.typical()
		b, n := kept.during(w.before()), kept.during(w)
		before, now = append(before, b...), append(now, n...)
		i := slices.IndexFunc(r.Weekly.Models, func(m WeekModel) bool { return m.Model == key.Model })
		if i >= 0 {
			r.Weekly.Models[i].Speed = Change{b.steady(), n.steady()}
		}
	}
	r.Weekly.Speed = Change{before.steady(), now.steady()}
	return nil
}

func (v writings) during(w weeks) writings {
	v = v.since(w.from.UnixMilli())
	return v[:len(v)-len(v.since(w.until.UnixMilli()))]
}

// steady is the average speed, unknown over too few replies.
func (v writings) steady() *float64 {
	if len(v) < steadyReplies {
		return nil
	}
	tps := v.sum().tps()
	return &tps
}

// weeklyQuotas finds the highest reading of a weekly quota in each week, from
// whichever source it came.
func (r *Report) weeklyQuotas(ctx context.Context, tx *sql.Tx, f Filter, w weeks) error {
	var q strings.Builder
	args := []any{w.before().from.UnixMilli(), w.until.UnixMilli(), w.before().until.UnixMilli(), w.from.UnixMilli(), weekMinutes}
	q.WriteString(`WITH reading AS (SELECT stamp,CAST(sample AS TEXT) AS j FROM windows WHERE stamp>=? AND stamp<? AND (stamp<? OR stamp>=?))
 SELECT coalesce(json_extract(j,'$.subscription'),''),max(stamp),max(json_extract(j,'$.used_percent')) FROM reading
 WHERE json_extract(j,'$.window_minutes')=? AND json_extract(j,'$.used_percent') BETWEEN 0 AND 100`)
	if f.hasSubscriptionFilter() {
		only, picked := anyOf("json_extract(j,'$.subscription')", f.subscriptionList())
		q.WriteString(" AND " + only)
		args = append(args, picked...)
	}
	if f.Account != "" {
		q.WriteString(" AND json_extract(j,'$.account')=?")
		args = append(args, f.Account)
	}
	q.WriteString(" GROUP BY 1,stamp>=? ORDER BY 1")
	rows, err := tx.QueryContext(ctx, q.String(), append(args, w.from.UnixMilli())...)
	if err != nil {
		return err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var sub string
		var stamp int64
		var used float64
		if err := rows.Scan(&sub, &stamp, &used); err != nil {
			return err
		}
		if side, ok := w.side(time.UnixMilli(stamp)); ok {
			raise(r.Weekly.subscription(sub).Quota.at(side), used)
			raise(r.Weekly.Quota.at(side), used)
		}
	}
	return rows.Err()
}

// subscription finds an entry, or adds one that used nothing.
func (v *Weekly) subscription(name string) *WeekSubscription {
	i := slices.IndexFunc(v.Subscriptions, func(s WeekSubscription) bool { return s.Subscription == name })
	if i < 0 {
		i = len(v.Subscriptions)
		v.Subscriptions = append(v.Subscriptions, WeekSubscription{Subscription: name, USD: Change{new(float64), new(float64)}})
	}
	return &v.Subscriptions[i]
}

// weeklyRefusals counts the windows in which a client was refused. Many sessions
// run into one limit, so it counts once, when it was first met.
func (r *Report) weeklyRefusals(w weeks) {
	type window struct {
		client, profile, period string
		reset                   time.Time
	}
	first := map[window]time.Time{}
	for _, hit := range r.Rejections {
		k := window{hit.Client, hit.Profile, hit.Period, hit.Reset.UTC()}
		if at, ok := first[k]; !ok || hit.AsOf.Before(at) {
			first[k] = hit.AsOf
		}
	}
	r.Rejections = nil
	if len(first) == 0 {
		return
	}
	var n [sides]float64
	for k, at := range first {
		if side, ok := w.side(at); ok {
			n[side]++
		}
		if !slices.Contains(r.Weekly.RefusedBy, k.client) {
			r.Weekly.RefusedBy = append(r.Weekly.RefusedBy, k.client)
		}
	}
	slices.Sort(r.Weekly.RefusedBy)
	r.Weekly.Refusals = Change{&n[sideBefore], &n[sideNow]}
}

// Midnight is when the day of t began, in the zone of t.
func Midnight(t time.Time) time.Time { return MidnightAfter(t, 0) }

// MidnightAfter is when the day began that is so many days after the one of t.
// In Chile and a few other places the clock goes on at midnight, and the day
// begins at one. In Jordan it went back to midnight, and the day began with the
// first of the two.
func MidnightAfter(t time.Time, days int) time.Time {
	noon := time.Date(t.Year(), t.Month(), t.Day()+days, 12, 0, 0, 0, t.Location())
	start := time.Date(noon.Year(), noon.Month(), noon.Day(), 0, 0, 0, 0, t.Location())
	if start.Day() != noon.Day() { // Date fell back to the evening before
		_, start = start.ZoneBounds()
	}
	if last := start.Add(-time.Nanosecond); last.Day() == noon.Day() { // Date took the second midnight
		_, was := last.Zone()
		_, is := start.Zone()
		start = start.Add(time.Duration(is-was) * time.Second)
	}
	return start
}

// WeekRange is the week that lies that many weeks back, from Monday to Monday. This week ends now.
func WeekRange(now time.Time, week int) (time.Time, time.Time) {
	now = now.Local()
	from := MidnightAfter(now, -(int(now.Weekday())+6)%7-7*week)
	until := MidnightAfter(from, 7)
	if week == 0 {
		until = now
	}
	return from, until
}
