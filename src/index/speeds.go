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
	millisPerHour       = 3600 * 1000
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

// SpeedDay is the average of a model on one day of the reader's clock.
type SpeedDay struct {
	Model   string
	Day     time.Time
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

// hourly expects the replies in the order of their times.
func (v writings) hourly() *HourlySpeed {
	var speeds []float64
	out := &HourlySpeed{}
	for len(v) > 0 {
		hour := v[0].at / millisPerHour
		n := len(v) - len(v.since((hour+1)*millisPerHour))
		sum := v[:n].sum()
		if n >= steadyReplies && sum.tokens >= steadyTokensPerHour {
			speeds = append(speeds, sum.tps())
			out.At = time.UnixMilli(hour * millisPerHour).UTC()
		}
		v = v[n:]
	}
	if len(speeds) == 0 {
		return nil
	}
	out.Hours, out.Latest = len(speeds), speeds[len(speeds)-1]
	out.Min, out.Max = slices.Min(speeds), slices.Max(speeds)
	out.Median = percentiles(speeds).P50
	return out
}

func (v writings) daily(model string, first time.Time) []SpeedDay {
	var out []SpeedDay
	for v = v.since(first.UnixMilli()); len(v) > 0; {
		at := time.UnixMilli(v[0].at).In(first.Location())
		day := time.Date(at.Year(), at.Month(), at.Day(), 0, 0, 0, 0, first.Location())
		n := len(v) - len(v.since(day.AddDate(0, 0, 1).UnixMilli()))
		if n >= steadyReplies {
			out = append(out, SpeedDay{Model: model, Day: day, Replies: n, TPS: v[:n].sum().tps()})
		}
		v = v[n:]
	}
	return out
}

// firstModelDay is where a chart of days that ends with until begins.
func firstModelDay(until time.Time) time.Time {
	return time.Date(until.Year(), until.Month(), until.Day()+1-DaysShown, 0, 0, 0, 0, until.Location())
}

// modelSpeeds always reads the days of the chart, so what is usual for a model
// does not depend on the range that the figures are for.
func (r *Report) modelSpeeds(ctx context.Context, tx *sql.Tx, q Request) error {
	byRoute, err := loadWritings(ctx, tx, r.chartFilter())
	if err != nil {
		return err
	}
	picked := weeks{from: *r.Filter.From, until: *r.Filter.Until}
	for _, key := range slices.SortedFunc(maps.Keys(byRoute), func(a, b RouteKey) int { return strings.Compare(a.Model, b.Model) }) {
		all := byRoute[key]
		kept := all.typical()
		if q.Desktop {
			r.SpeedDays = append(r.SpeedDays, kept.daily(key.Model, r.ChartFrom)...)
		}
		i := slices.IndexFunc(r.Models, func(m ModelRow) bool { return m.RouteKey == key })
		inRange := kept.during(picked)
		if i < 0 || len(inRange) == 0 {
			continue
		}
		sum := inRange.sum()
		r.Models[i].Writing = &WritingSpeed{
			Replies: len(inRange), Tokens: sum.tokens, Millis: sum.ms, TPS: sum.tps(),
			Share:   float64(sum.tokens) / float64(r.Models[i].Output),
			LeftOut: len(all.during(picked)) - len(inRange),
			Hourly:  inRange.hourly(),
		}
	}
	return nil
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
