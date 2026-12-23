package index

import (
	"fmt"
	"math"
	"testing"
	"time"

	"github.com/jinhuang712/tokenbit/internal/meter"
)

func near(got, want float64) bool { return math.Abs(got-want) < 1e-6 }

// replies makes n replies of a thousand tokens, a minute apart.
func replies(model string, from time.Time, n int, ms int64) []meter.Event {
	const tokens = 1000
	out := make([]meter.Event, n)
	for i := range out {
		e := event(fmt.Sprint(model, from.UnixMilli(), i), 100, 0)
		e.At = from.Add(time.Duration(i) * time.Minute)
		e.Model, e.OutputMS = model, ms
		e.Output, e.Total = tokens, e.Input+tokens
		out[i] = e
	}
	return out
}

func TestWritingSpeedLeavesOutWrongClocks(t *testing.T) {
	db := database(t)
	at := time.Date(2026, 5, 20, 10, 0, 0, 0, time.Local)
	events := replies("steady", at, 6, 10_000)                                 // 100 a second
	events = append(events, replies("steady", at.Add(time.Hour), 6, 5_000)...) // 200
	paused := replies("steady", at.Add(2*time.Hour), 1, 900_000)
	instant := replies("steady", at.Add(3*time.Hour), 1, 20)
	silent := replies("steady", at.Add(4*time.Hour), 1, 0)
	for _, more := range [][]meter.Event{paused, instant, silent} {
		events = append(events, more...)
	}
	save(t, db, change{key: "one", state: stream{Client: "claude"}, events: events})
	r, err := db.Query(t.Context(), Request{Command: "models", Now: at.Add(5 * time.Hour)})
	if err != nil || len(r.Models) != 1 || r.Models[0].Writing == nil {
		t.Fatal(r.Models, err)
	}
	w := r.Models[0].Writing
	if w.Replies != 12 || w.LeftOut != 1 || !near(w.TPS, 12_000/90.) || !near(w.Share, 12./15) {
		t.Fatalf("%+v", w)
	}
	if h := w.Hourly; h == nil || h.Hours != 2 || !near(h.Min, 100) || !near(h.Median, 150) || !near(h.Max, 200) || !near(h.Latest, 200) || !h.At.Equal(at.Add(time.Hour)) {
		t.Fatalf("%+v", w.Hourly)
	}
}

func TestSpeedDaysReachPastTheRange(t *testing.T) {
	db := database(t)
	now := time.Date(2026, 5, 20, 18, 0, 0, 0, time.Local)
	events := replies("old", now.AddDate(0, 0, -9), 5, 10_000)
	events = append(events, replies("old", now.AddDate(0, 0, -8), 4, 10_000)...) // too few to tell
	events = append(events, replies("new", now.Add(-time.Hour), 5, 4_000)...)
	save(t, db, change{key: "one", state: stream{Client: "claude"}, events: events})
	today := midnightOf(now)
	r, err := db.Query(t.Context(), Request{Command: "models", Now: now, Desktop: true, Speeds: true, From: &today})
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Models) != 1 || r.Models[0].Writing == nil || !near(r.Models[0].Writing.TPS, 250) {
		t.Fatalf("%+v", r.Models)
	}
	if len(r.SpeedDays) != 2 || r.SpeedDays[0].Model != "new" || !r.SpeedDays[0].Day.Equal(today) ||
		!r.SpeedDays[1].Day.Equal(today.AddDate(0, 0, -9)) || !near(r.SpeedDays[1].TPS, 100) {
		t.Fatalf("%+v", r.SpeedDays)
	}
}

func midnightOf(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, t.Location())
}

func TestChartStandsAroundTheRange(t *testing.T) {
	now := time.Date(2026, 12, 22, 16, 40, 0, 0, time.Local)
	day := func(month, day int) *time.Time {
		return new(time.Date(2026, time.Month(month), day, 0, 0, 0, 0, time.Local))
	}
	for _, c := range []struct {
		name             string
		from, until      *time.Time
		wantFrom, wantTo *time.Time
	}{
		{"no range", nil, nil, day(11, 23), day(12, 22)},
		{"a recent week", day(12, 7), day(12, 14), day(11, 23), day(12, 22)},
		{"an older week", day(11, 2), day(11, 9), day(10, 10), day(11, 8)},
		{"a long range up to now", day(10, 1), &now, day(10, 1), day(12, 22)},
		{"a long older range", day(9, 1), day(11, 1), day(9, 1), day(10, 31)},
	} {
		first, last := chartDays(Filter{From: c.from, Until: c.until}, now)
		if !first.Equal(*c.wantFrom) || !last.Equal(*c.wantTo) {
			t.Errorf("%s: %v to %v", c.name, first, last)
		}
	}
}
