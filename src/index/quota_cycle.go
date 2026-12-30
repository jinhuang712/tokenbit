package index

import (
	"context"
	"database/sql"
	"slices"
	"time"

	"github.com/jinhuang712/tokenbit/src/meter"
)

// QuotaCycle is the time between two resets of a quota window that a report is
// of. The window only sets the clock: no request says which pool it drew on, so
// the usage is all that of the account.
type QuotaCycle struct {
	Group        string    `json:"group"` // see meter.Sample.Group
	Subscription string    `json:"subscription,omitempty"`
	Account      string    `json:"account,omitempty"`
	Pool         string    `json:"pool,omitempty"`
	Minutes      int64     `json:"window_minutes,omitempty"`
	Monthly      bool      `json:"monthly,omitempty"`
	Start        time.Time `json:"starts_at,omitzero"`
	Reset        time.Time `json:"resets_at,omitzero"` // also while it is still to come
	Back         int       `json:"back"`
	HasPrevious  bool      `json:"has_previous"` // a completed one is on record
	Available    bool      `json:"available"`
	Reason       string    `json:"reason,omitempty"` // why it is not
}

// Why there is no such cycle.
const (
	cycleUnknown    = "unknown_group"
	cycleUnverified = "unverified_scope"
	cycleAmbiguous  = "ambiguous_window"
	cycleNoReset    = "reset_unreported"
	cycleNotStarted = "not_started"
	cycleAwaiting   = "awaiting_reset_observation"
	cyclePassed     = "reset_passed"
	cycleNoPrevious = "no_completed_cycle"
)

const (
	// monthClamp is how much later a month can begin than MonthBefore says: by the
	// three days that February lacks, and an hour where the clock changes.
	monthClamp = 73 * time.Hour
	// movingReset is the age below which an unused window tells nothing: its
	// reset may move along until the first request.
	movingReset = time.Minute
)

var cycleCommands = []string{"", "overview", "models", "usage"}

// quotaCycle finds the cycle that is asked for and narrows the report to it and
// to its account. Without one the report keeps no range, and has no usage.
func (r *Report) quotaCycle(ctx context.Context, tx *sql.Tx, q Request, resets []meter.Reset) error {
	if q.CycleBack < 0 || q.CycleBack > 1 || !slices.Contains(cycleCommands, q.Command) {
		return ErrFilter
	}
	r.Filter.From, r.Filter.Until = nil, nil
	r.Cycle = &QuotaCycle{Group: q.CycleGroup, Back: q.CycleBack}
	series := cycleSeries{group: q.CycleGroup, now: q.Now, resets: resets}
	newest, err := series.newest(ctx, tx)
	if err != nil {
		return err
	}
	if !r.Cycle.identify(newest.First) {
		return nil
	}
	r.Filter = r.Cycle.scope(r.Filter)
	span, reason := series.current(newest)
	previous, err := series.completed(ctx, tx, span)
	if err != nil {
		return err
	}
	r.Cycle.HasPrevious = previous != nil
	if q.CycleBack > 0 {
		span, reason = previous, cycleNoPrevious
	}
	if span == nil {
		r.Cycle.Reason = reason
		return nil
	}
	r.Cycle.Start, r.Cycle.Reset, r.Cycle.Available = span.from, span.end, true
	r.Filter.From, r.Filter.Until = &span.from, &span.end
	if span.running(q.Now) {
		r.Filter.Until = &q.Now
	}
	return nil
}

// withoutCycle reports a request for a cycle that nothing tells of.
func (r *Report) withoutCycle() bool { return r.Cycle != nil && !r.Cycle.Available }

// identify takes over whose window it is, and reports one of a known account.
func (c *QuotaCycle) identify(s meter.Sample) bool {
	if s.Used == nil {
		c.Reason = cycleUnknown
		return false
	}
	c.Subscription, c.Account, c.Pool, c.Minutes, c.Monthly = s.Subscription, s.Account, s.Pool, s.Minutes, s.Period == "monthly"
	if s.Origin == "claude_history" || !meter.ValidAccount(s.Account) {
		c.Reason = cycleUnverified
		return false
	}
	return true
}

// scope picks the account as its page on the desktop does.
func (c *QuotaCycle) scope(f Filter) Filter {
	f.Subscription, f.Subscriptions, f.Account, f.accounts = c.Subscription, "", "", ""
	f.Inferred = true
	f.PickAccount(c.Subscription, c.Account)
	return f
}

// cycleSeries are the readings of one quota window of an account.
type cycleSeries struct {
	group  string
	now    time.Time
	resets []meter.Reset
	latest meter.Window // the newest reading, with when its cycle began
}

func (s *cycleSeries) newest(ctx context.Context, tx *sql.Tx) (meter.WindowAgreement, error) {
	var newest meter.WindowAgreement
	err := s.read(ctx, tx, s.now, func(at meter.WindowAgreement) bool {
		newest = at
		return at.First.Used != nil
	})
	if err != nil {
		return newest, err
	}
	s.latest.Sample = newest.First
	s.latest.CycleBegan, err = cycleBegan(ctx, tx, newest.First, time.Time{})
	return newest, err
}

// cycleBegan is when the cycle of a reading began by schedule. That of a month
// is the reset that was read before it, where the calendar has one month between
// both. Without one the day is that of the reset after it, if known, or its own.
func cycleBegan(ctx context.Context, tx *sql.Tx, s meter.Sample, next time.Time) (time.Time, error) {
	nominal := s.CycleStart(nil)
	if s.Period != "monthly" || s.Reset.IsZero() {
		return nominal, nil
	}
	before, seen, err := resetBefore(ctx, tx, s, nominal.Add(monthClamp))
	fits := func(start time.Time) bool { return !start.After(seen) || meter.SameReset(start, seen) }
	if _, ok := meter.MonthUntil(before, s.Reset); ok && fits(before) {
		return before, err
	}
	if start, ok := meter.MonthUntil(s.Reset, next); ok && fits(start) {
		return start, err
	}
	return nominal, err
}

// resetBefore is the last reset that was read before the cycle of a reading, up
// to the time that it began at the latest, and when that cycle was first seen.
func resetBefore(ctx context.Context, tx *sql.Tx, s meter.Sample, latest time.Time) (before, seen time.Time, err error) {
	seen = s.AsOf
	err = cycleSeries{group: s.Group()}.read(ctx, tx, earlierOf(seen, latest), func(at meter.WindowAgreement) bool {
		if noCycle(at) != "" || !hasRun(at.First) {
			return false
		}
		if meter.SameReset(at.First.Reset, s.Reset) {
			seen = at.First.AsOf
			return false
		}
		before = at.First.Reset
		return true
	})
	return before, seen, err
}

// current is the cycle that runs now, or why none is known. The newest reading
// decides: an older one may tell of a window that has ended early since.
func (s cycleSeries) current(newest meter.WindowAgreement) (*period, string) {
	span, reason := s.cycleOf(newest)
	switch {
	case reason != "":
		return nil, reason
	case !span.from.Before(s.now):
		return nil, cycleNotStarted
	case span.running(s.now):
		return &span, ""
	case span.end.Before(newest.First.Reset):
		return nil, cycleAwaiting
	}
	return nil, cyclePassed
}

// completed is the last cycle that a reading tells of and that is over. One that
// overlaps the current one did not run to its reset, and nothing says when it
// ended. One that a confirmed reset ended as it began is none.
func (s cycleSeries) completed(ctx context.Context, tx *sql.Tx, current *period) (*period, error) {
	limit := s.now
	if current != nil {
		limit = current.from
	}
	var last *period
	var told meter.Window
	err := s.read(ctx, tx, limit, func(at meter.WindowAgreement) bool {
		span, reason := s.cycleOf(at)
		if reason != "" || !completedBefore(at.First, span, limit) {
			return false
		}
		last, told.Sample = &span, at.First
		return true
	})
	if err != nil || last == nil {
		return nil, err
	}
	told.CycleBegan, err = cycleBegan(ctx, tx, told.Sample, s.latest.Reset)
	last.from, last.end = told.CycleStart(s.resets).UTC(), earlierOf(last.end, limit)
	if !last.from.Before(last.end) {
		return nil, err
	}
	return last, err
}

func completedBefore(sample meter.Sample, span period, limit time.Time) bool {
	if !hasRun(sample) || !span.from.Before(span.end) || meter.SameReset(span.from, span.end) {
		return false
	}
	return !span.end.After(limit) || meter.SameReset(span.end, limit)
}

func earlierOf(a, b time.Time) time.Time {
	if b.Before(a) {
		return b
	}
	return a
}

// hasRun reports a window that was used or whose reset stood still.
func hasRun(s meter.Sample) bool {
	return *s.Used > 0 || s.AsOf.Sub(s.CycleStart(nil)) >= movingReset
}

// noCycle is why the readings of one moment tell of no cycle, if they do not.
func noCycle(at meter.WindowAgreement) string {
	switch a := at.First; {
	case at.ResetConflict:
		return cycleAmbiguous
	case a.Reset.IsZero():
		return cycleNoReset
	case !a.Fixed && *a.Used == 0:
		return cycleNotStarted
	}
	return ""
}

// cycleOf is the cycle that the readings of one moment tell of, or why they
// tell of none. A confirmed reset ends it early.
func (s cycleSeries) cycleOf(at meter.WindowAgreement) (period, string) {
	if reason := noCycle(at); reason != "" {
		return period{}, reason
	}
	a := at.First
	w := meter.Window{Sample: a}
	if meter.SameWindowReset(a.Reset, s.latest.Reset) {
		w.CycleBegan = s.latest.CycleBegan
	}
	span := period{w.CycleStart(s.resets).UTC(), a.Reset.UTC()}
	for _, reset := range s.resets {
		if reset.Matches(a) && reset.At.After(a.AsOf) && !reset.At.After(s.now) {
			span.end = earlierOf(span.end, reset.At.UTC())
		}
	}
	return span, ""
}

// read goes through the readings up to a time, the newest first, until yield has
// what it looks for.
func (s cycleSeries) read(ctx context.Context, tx *sql.Tx, until time.Time, yield func(meter.WindowAgreement) bool) error {
	rows, err := tx.QueryContext(ctx, "SELECT file='local',sample FROM windows WHERE scope=? AND stamp<=? ORDER BY stamp DESC,file", s.group, until.UnixMilli())
	if err != nil {
		return err
	}
	defer func() { _ = rows.Close() }()
	return eachMoment(rows, until, yield)
}

// eachMoment gives the readings of the same millisecond together, which is as
// exact as the index keeps them. The first and the last ones may be none.
func eachMoment(rows *sql.Rows, until time.Time, yield func(meter.WindowAgreement) bool) error {
	var at meter.WindowAgreement
	for rows.Next() {
		a, ok, err := scanCycleReading(rows, until)
		if err != nil {
			return err
		}
		if !ok {
			continue
		}
		if a.AsOf.UnixMilli() != at.First.AsOf.UnixMilli() {
			if yield(at) {
				return nil
			}
			at = meter.WindowAgreement{}
		}
		at.Add(a)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	yield(at)
	return nil
}

func scanCycleReading(rows *sql.Rows, until time.Time) (meter.Sample, bool, error) {
	var local int64
	var data sql.RawBytes
	if err := rows.Scan(&local, &data); err != nil {
		return meter.Sample{}, false, err
	}
	a, ok, err := decodePoolSample(data, local)
	return a, ok && !a.AsOf.After(until), err
}
