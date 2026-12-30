package index

import (
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"testing"
	"time"

	"github.com/jinhuang712/tokenbit/src/meter"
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

func TestSpeedDaysKeepToTheRange(t *testing.T) {
	db := database(t)
	now := time.Date(2026, 5, 20, 18, 0, 0, 0, time.Local)
	events := replies("old", now.AddDate(0, 0, -9), 5, 10_000)
	events = append(events, replies("old", now.AddDate(0, 0, -8), 4, 10_000)...) // too few to tell
	events = append(events, replies("old", now.AddDate(0, 0, -7), 5, 8_000)...)
	events = append(events, replies("new", now.Add(-time.Hour), 5, 4_000)...)
	save(t, db, change{key: "one", state: stream{Client: "claude"}, events: events})
	today := midnightOf(now)
	for _, c := range []struct {
		back int
		want []SpeedDay
	}{
		{0, []SpeedDay{{"new", now.Add(-time.Hour), 5, 250}}},
		{8, []SpeedDay{{"new", today, 5, 250}, {"old", today.AddDate(0, 0, -7), 5, 125}}},
		{9, []SpeedDay{{"new", today, 5, 250}, {"old", today.AddDate(0, 0, -9), 5, 100}, {"old", today.AddDate(0, 0, -7), 5, 125}}},
	} {
		from := today.AddDate(0, 0, -c.back)
		r, err := db.Query(t.Context(), Request{Command: "models", Now: now, Desktop: true, Speeds: true, From: &from, Group: "model"})
		if err != nil {
			t.Fatal(err)
		}
		if !slices.EqualFunc(r.SpeedDays, c.want, func(a, b SpeedDay) bool {
			return a.Model == b.Model && a.At.Equal(b.At) && a.Replies == b.Replies && near(a.TPS, b.TPS)
		}) {
			t.Errorf("%d days back: %+v", c.back, r.SpeedDays)
		}
	}
}

// What is usual for a model rests on thirty days, so a reply that is left out
// of these is also left out of today, on the page and in the command line.
func TestTodayLeavesOutWhatTheMonthDoes(t *testing.T) {
	db := database(t)
	now := time.Date(2026, 5, 20, 18, 0, 0, 0, time.Local)
	today := midnightOf(now)
	month := replies("steady", now.AddDate(0, 0, -20), 60, 10_000) // 100 a second
	var day []meter.Event
	for _, one := range []struct {
		hour, n int
		ms      int64
	}{{9, 12, 1_000}, {10, 6, 8_000}, {12, 6, 5_000}, {13, 3, 4_000}} { // 1000 a second, 125, 200, and too few to tell
		day = append(day, replies("steady", today.Add(time.Duration(one.hour)*time.Hour), one.n, one.ms)...)
	}
	// Today alone would take its many fast replies for the usual ones.
	var alone writings
	for _, e := range day {
		alone = append(alone, writing{e.At.UnixMilli(), e.Output, e.OutputMS})
	}
	if kept := alone[:18].typical(); len(kept) != 12 || !near(kept.sum().tps(), 1000) {
		t.Fatal("today does not need the month:", kept)
	}
	save(t, db, change{key: "one", state: stream{Client: "claude"}, events: append(month, day...)})
	var first *WritingSpeed
	for _, desktop := range []bool{false, true} {
		r, err := db.Query(t.Context(), Request{Command: "models", Now: now, Desktop: desktop, TodayChart: desktop, Speeds: true, From: &today})
		if err != nil || len(r.Models) != 1 || r.Models[0].Writing == nil {
			t.Fatal(r.Models, err)
		}
		w := r.Models[0].Writing
		if w.LeftOut != 12 || w.Replies != 15 || w.Hourly == nil || w.Hourly.Hours != 2 || !near(w.Hourly.Min, 125) || !near(w.Hourly.Max, 200) {
			t.Fatalf("desktop %v: %+v, %+v", desktop, w, w.Hourly)
		}
		if first == nil {
			first = w
		} else if !near(first.TPS, w.TPS) || *first.Hourly != *w.Hourly {
			t.Errorf("the page has %+v and the command line %+v", w, first)
		}
		if !desktop {
			if len(r.SpeedDays) != 0 {
				t.Error("the command line has a chart", r.SpeedDays)
			}
			continue
		}
		// The hours of the chart are the ones that the row compares.
		if len(r.SpeedDays) != 2 || !near(r.SpeedDays[0].TPS, w.Hourly.Min) || !near(r.SpeedDays[1].TPS, w.Hourly.Max) || !r.SpeedDays[1].At.Equal(w.Hourly.At) {
			t.Errorf("%+v beside %+v", r.SpeedDays, w.Hourly)
		}
	}
}

// The hours of yesterday stand in the chart of today alone. The row and the
// command line keep to today, and the month decides what is left out of both.
func TestTheSpeedsOfYesterdayStandInTheChartAlone(t *testing.T) {
	db := database(t)
	now := time.Date(2026, 5, 20, 10, 30, 0, 0, time.Local)
	today := midnightOf(now)
	events := replies("steady", now.AddDate(0, 0, -20), 60, 10_000) // 100 a second
	for _, one := range []struct {
		hour int
		ms   int64
	}{{-16, 5_000}, {-4, 8_000}, {-2, 1_000}, {8, 5_000}, {9, 1_000}} { // too old for the chart, 125, wrong, 200, and wrong
		events = append(events, replies("steady", today.Add(time.Duration(one.hour)*time.Hour), 6, one.ms)...)
	}
	save(t, db, change{key: "one", state: stream{Client: "claude"}, events: events})
	var rows []string
	for _, desktop := range []bool{false, true} {
		r, err := db.Query(t.Context(), Request{Command: "models", Now: now, Desktop: desktop, TodayChart: desktop, Speeds: true, From: &today})
		if err != nil || len(r.Models) != 1 {
			t.Fatal(r.Models, err)
		}
		w := r.Models[0].Writing
		if w == nil || w.Replies != 6 || w.LeftOut != 6 || !near(w.TPS, 200) || w.Hourly == nil || w.Hourly.Hours != 1 || !near(w.Hourly.Min, 200) {
			t.Fatalf("desktop %v: %+v", desktop, w)
		}
		row, err := json.Marshal(struct {
			Filter Filter
			Totals Summary
			Models []ModelRow
		}{r.Filter, r.Totals, r.Models})
		if err != nil {
			t.Fatal(err)
		}
		rows = append(rows, string(row))
		if !desktop {
			continue
		}
		if s := r.SpeedDays; len(s) != 2 || !s[0].At.Equal(today.Add(-4*time.Hour)) || !near(s[0].TPS, 125) || !s[1].At.Equal(today.Add(8*time.Hour)) || !near(s[1].TPS, 200) {
			t.Errorf("the chart has %+v", s)
		}
	}
	if rows[0] != rows[1] {
		t.Errorf("the command line answers\n%s\nand the page\n%s", rows[0], rows[1])
	}
}

// inZone has the clock of the computer in another place.
func inZone(t *testing.T, name string) {
	t.Helper()
	zone, err := time.LoadLocation(name)
	if err != nil {
		t.Fatal(err)
	}
	was := time.Local
	time.Local = zone
	t.Cleanup(func() { time.Local = was })
}

// The hours of a computer in India begin at half past those of UTC, in the
// table, in the command line and in the chart.
func TestSpeedsFollowTheClockOfTheComputer(t *testing.T) {
	inZone(t, "Asia/Kolkata")
	db := database(t)
	today := time.Date(2026, 5, 20, 0, 0, 0, 0, time.Local)
	now := today.Add(18 * time.Hour)
	// Split by the hours of UTC, the ones from 10:30 on would join both parts.
	events := replies("steady", today.Add(10*time.Hour+10*time.Minute), 45, 10_000)                              // 100 a second up to 10:55
	events = append(events, replies("steady", today.Add(11*time.Hour+time.Minute), 28, 5_000)...)                // 200 up to 11:29
	events = append(events, replies("steady", today.Add(14*time.Hour+31*time.Minute), 28, 4_000)...)             // 250 from 14:31 to 14:59
	events = append(events, replies("steady", today.Add(23*time.Hour+31*time.Minute-24*time.Hour), 5, 4_000)...) // yesterday, late
	save(t, db, change{key: "one", state: stream{Client: "claude"}, events: events})
	for _, desktop := range []bool{false, true} {
		r, err := db.Query(t.Context(), Request{Command: "models", Now: now, Desktop: desktop, TodayChart: desktop, Speeds: true, From: &today})
		if err != nil || len(r.Models) != 1 || r.Models[0].Writing == nil {
			t.Fatal(r.Models, err)
		}
		h := r.Models[0].Writing.Hourly
		if h == nil || h.Hours != 3 || !near(h.Min, 100) || !near(h.Median, 200) || !near(h.Max, 250) || !near(h.Latest, 250) || !h.At.Equal(today.Add(14*time.Hour)) {
			t.Fatalf("desktop %v: %+v", desktop, h)
		}
		if !desktop {
			continue
		}
		for i, hour := range []int{-1, 10, 11, 14} { // the first one is of yesterday, and only in the chart
			if len(r.SpeedDays) != 4 || !r.SpeedDays[i].At.Equal(today.Add(time.Duration(hour)*time.Hour)) {
				t.Fatalf("the hours of the chart are %+v", r.SpeedDays)
			}
		}
	}
}

// Where the clock is half an hour off, its hours are too.
func TestHoursFollowTheClock(t *testing.T) {
	kolkata, err := time.LoadLocation("Asia/Kolkata")
	if err != nil {
		t.Fatal(err)
	}
	var v writings
	start := time.Date(2026, 5, 20, 10, 0, 0, 0, kolkata)
	for _, minute := range []int{0, 10, 20, 40, 50, 59, 60, 70, 80, 100, 110} { // six in one hour, five in the next
		ms := int64(10_000)
		if minute >= 60 {
			ms = 5_000
		}
		v = append(v, writing{start.Add(time.Duration(minute) * time.Minute).UnixMilli(), 1000, ms})
	}
	hours := v.hours(kolkata)
	if len(hours) != 2 || !hours[0].At.Equal(start) || hours[0].Replies != 6 || !hours[1].At.Equal(start.Add(time.Hour)) || hours[1].Replies != 5 {
		t.Fatalf("%+v", hours)
	}
	if h := v.hourly(kolkata); h == nil || h.Hours != 2 || !near(h.Min, 100) || !near(h.Max, 200) || !h.At.Equal(start.Add(time.Hour)) {
		t.Fatalf("%+v", h)
	}
	if h := v.hourly(time.UTC); h != nil && h.Hours == 2 && near(h.Min, 100) && near(h.Max, 200) {
		t.Fatal("the hours of another clock are the same", h)
	}
	// An hour with enough replies and too few tokens says little.
	for i := range v {
		v[i].tokens = 300
	}
	if got := v.hours(kolkata); len(got) != 0 {
		t.Fatal(got)
	}
	if got := v.days(kolkata); len(got) != 1 || !got[0].At.Equal(Midnight(start)) || got[0].Replies != 11 {
		t.Fatal(got)
	}
}

func midnightOf(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, t.Location())
}

func TestSpeedReferenceStandsAroundTheRange(t *testing.T) {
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
		first, last := speedReference(Filter{From: c.from, Until: c.until}, now)
		if !first.Equal(*c.wantFrom) || !last.Equal(*c.wantTo) {
			t.Errorf("%s: %v to %v", c.name, first, last)
		}
	}
}
