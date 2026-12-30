package index

import (
	"cmp"
	"context"
	"database/sql"
	"maps"
	"slices"
	"strings"
	"time"
)

const (
	shortestWritingMS   = 50  // below this the clock of the log says more than the model
	referenceTokens     = 100 // a reply that is long enough to say how fast its model is
	referenceReplies    = 5
	outlierFactor       = 4 // a reply this far off its model had a wrong clock or a pause
	steadyReplies       = 5 // an average over fewer replies says little
	steadyTokensPerHour = 2000
	speedReferenceDays  = 30 // that tell what is usual for a model, at the least
)

// WritingSpeed is how fast a model writes: its output tokens, thinking and
// tool calls included, over the time from the first output of a reply to the
// last. The wait before the first output is not part of it.
type WritingSpeed struct {
	Replies int          `json:"replies"`
	Tokens  int64        `json:"tokens"`
	Millis  int64        `json:"duration_ms"`
	TPS     float64      `json:"tokens_per_second"`
	Share   float64      `json:"output_share"`
	LeftOut int          `json:"replies_left_out"`
	Hourly  *HourlySpeed `json:"hourly"`
}

// HourlySpeed compares the averages of single hours, so one odd reply is not
// the slowest or the fastest.
type HourlySpeed struct {
	Hours  int       `json:"hours"`
	Min    float64   `json:"min"`
	Median float64   `json:"median"`
	Max    float64   `json:"max"`
	Latest float64   `json:"latest"`
	At     time.Time `json:"latest_at"`
}

// SpeedDay is the average of a model on one day of the reader's clock, or in
// one hour where the charts show hours.
type SpeedDay struct {
	Model   string
	At      time.Time // its start
	Replies int
	TPS     float64
}

// writing is a reply with a recorded start and end.
type writing struct {
	at, tokens, ms int64
}

func (w writing) tps() float64 { return 1000 * float64(w.tokens) / float64(w.ms) }

type writings []writing

func (v writings) sum() (sum writing) {
	for _, w := range v {
		sum.tokens += w.tokens
		sum.ms += w.ms
	}
	return sum
}

// typical leaves out the replies whose recorded time cannot be right.
func (v writings) typical() writings {
	var long []float64
	for _, w := range v {
		if w.tokens >= referenceTokens {
			long = append(long, w.tps())
		}
	}
	if len(long) < referenceReplies {
		return v
	}
	usual := percentiles(long).P50
	return slices.DeleteFunc(slices.Clone(v), func(w writing) bool {
		return w.tps() > usual*outlierFactor || w.tps() < usual/outlierFactor
	})
}

func (v writings) since(stamp int64) writings {
	i, _ := slices.BinarySearchFunc(v, stamp, func(w writing, t int64) int { return cmp.Compare(w.at, t) })
	return v[i:]
}

// hourly compares the hours of a clock.
func (v writings) hourly(clock *time.Location) *HourlySpeed {
	hours := v.hours(clock)
	if len(hours) == 0 {
		return nil
	}
	speeds := make([]float64, len(hours))
	for i, hour := range hours {
		speeds[i] = hour.TPS
	}
	latest := hours[len(hours)-1]
	return &HourlySpeed{
		Hours: len(hours), Min: slices.Min(speeds), Median: percentiles(speeds).P50, Max: slices.Max(speeds),
		Latest: latest.TPS, At: latest.At.UTC(),
	}
}

func (v writings) hours(clock *time.Location) []SpeedDay {
	return v.averages(clock, steadyTokensPerHour, func(at time.Time) (start, end time.Time) {
		start = HourStart(at)
		return start, start.Add(time.Hour)
	})
}

func (v writings) days(clock *time.Location) []SpeedDay {
	return v.averages(clock, 0, func(at time.Time) (start, end time.Time) {
		start = Midnight(at)
		return start, MidnightAfter(at, 1)
	})
}

// averages splits the replies by the bounds around the first one that is left,
// and leaves out a part that is too small to tell. It expects the replies in
// the order of their times.
func (v writings) averages(clock *time.Location, fewestTokens int64, bounds func(time.Time) (start, end time.Time)) []SpeedDay {
	var out []SpeedDay
	for len(v) > 0 {
		start, end := bounds(time.UnixMilli(v[0].at).In(clock))
		n := max(1, len(v)-len(v.since(end.UnixMilli())))
		if sum := v[:n].sum(); n >= steadyReplies && sum.tokens >= fewestTokens {
			out = append(out, SpeedDay{At: start, Replies: n, TPS: sum.tps()})
		}
		v = v[n:]
	}
	return out
}

// firstReferenceDay is the first of the days that end with until and tell what
// is usual for a model.
func firstReferenceDay(until time.Time) time.Time {
	return MidnightAfter(until, 1-speedReferenceDays)
}

// speedReference are the first and the last day that tell what is usual for
// the models of a range. They end today while the range is recent, move back
// to an older one, and cover a longer one.
func speedReference(f Filter, now time.Time) (first, last time.Time) {
	last = localDay(now)
	first = firstReferenceDay(last)
	if f.From == nil || !f.From.Before(first) {
		return first, last
	}
	if f.Until != nil && f.Until.Before(now) {
		last = localDay(f.Until.Add(-time.Nanosecond))
	}
	if first = firstReferenceDay(last); f.From.Before(first) {
		first = localDay(*f.From)
	}
	return first, last
}

// modelSpeeds reads more than the range where that is short, so what is usual
// for a model does not depend on the range that the figures are for.
func (r *Report) modelSpeeds(ctx context.Context, tx *sql.Tx, q Request) error {
	first, last := speedReference(r.Filter, q.Now)
	until := MidnightAfter(last, 1)
	reference := r.Filter
	reference.From, reference.Until = &first, &until
	byRoute, err := loadWritings(ctx, tx, reference)
	if err != nil {
		return err
	}
	picked := weeks{from: *r.Filter.From, until: *r.Filter.Until}
	chart := r.chartFilter(q)
	charted := weeks{from: *chart.From, until: *chart.Until}
	for _, key := range slices.SortedFunc(maps.Keys(byRoute), func(a, b RouteKey) int { return strings.Compare(a.Model, b.Model) }) {
		all := byRoute[key]
		typical := all.typical()
		inRange := typical.during(picked)
		if q.Desktop {
			r.chartSpeeds(key.Model, typical.during(charted))
		}
		i := slices.IndexFunc(r.Models, func(m ModelRow) bool { return m.RouteKey == key })
		if i < 0 || len(inRange) == 0 {
			continue
		}
		sum := inRange.sum()
		r.Models[i].Writing = &WritingSpeed{
			Replies: len(inRange), Tokens: sum.tokens, Millis: sum.ms, TPS: sum.tps(),
			Share:   float64(sum.tokens) / float64(r.Models[i].Output),
			LeftOut: len(all.during(picked)) - len(inRange),
			Hourly:  inRange.hourly(time.Local),
		}
	}
	return nil
}

// chartSpeeds adds the hours of a model as its row compares them, or its days.
func (r *Report) chartSpeeds(model string, charted writings) {
	parts := charted.days
	if r.Hourly {
		parts = charted.hours
	}
	for _, part := range parts(time.Local) {
		part.Model = model
		r.SpeedDays = append(r.SpeedDays, part)
	}
}

func loadWritings(ctx context.Context, tx *sql.Tx, f Filter) (map[RouteKey]writings, error) {
	// An index of an older version is not changed by a reader.
	var ready bool
	if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM sqlite_schema WHERE type='table' AND name='output_times'").Scan(&ready); err != nil || !ready {
		return nil, err
	}
	clause, args := f.clause()
	var b strings.Builder
	b.WriteString("SELECT l.model,l.provider,l.client,l.connection,l.stamp,l.output,t.ms FROM (SELECT * FROM ledger")
	b.WriteString(clause)
	b.WriteString(" AND measured AND output>0) l JOIN output_times t ON t.file=l.file AND t.id=l.id WHERE t.ms>? ORDER BY l.stamp")
	rows, err := tx.QueryContext(ctx, b.String(), append(args, shortestWritingMS)...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := map[RouteKey]writings{}
	for rows.Next() {
		var k RouteKey
		var w writing
		if err := rows.Scan(&k.Model, &k.Provider, &k.Client, &k.Connection, &w.at, &w.tokens, &w.ms); err != nil {
			return nil, err
		}
		if f.Group == "model" {
			k = RouteKey{Model: k.Model}
		}
		out[k] = append(out[k], w)
	}
	return out, rows.Err()
}
