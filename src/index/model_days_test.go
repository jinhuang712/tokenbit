package index

import (
	"testing"
	"time"

	"github.com/jinhuang712/tokenbit/src/meter"
)

func sumOf(groups []Group) (sum int64) {
	for _, g := range groups {
		sum += g.Total
	}
	return sum
}

// partedAt sums what was used before a time, and leaves the rest.
func partedAt(groups []Group, at time.Time) (before int64, rest []Group) {
	i := 0
	for i < len(groups) && groups[i].Last.Before(at) {
		i++
	}
	return sumOf(groups[:i]), groups[i:]
}

// A chart adds up to the figures beside it, also where the range begins or
// ends within an hour or a day. That of today has the end of yesterday before
// them.
func TestChartsAddUpToTheRange(t *testing.T) {
	db := database(t)
	now := time.Date(2026, 5, 20, 16, 40, 12, 345_678_900, time.Local)
	var events []meter.Event
	for i := range 24 * 60 / 7 * 12 { // twelve days, every seven minutes
		e := event("e"+time.Duration(i).String(), int64(1+i%13), 1)
		e.At = now.Add(-time.Duration(i)*7*time.Minute - 5*time.Second)
		e.Client = []string{"claude", "codex", "opencode"}[i%3]
		e.Model = []string{"claude-opus-5-5", "gpt-6.3-astra"}[i%2]
		events = append(events, e)
	}
	save(t, db, change{key: "file", events: events})
	midnight := midnightOf(now)
	for _, c := range []struct {
		name        string
		from, until time.Time
		hourly      bool
	}{
		{"today", midnight, now, true},
		{"yesterday", midnight.AddDate(0, 0, -1), midnight, true},
		{"five hours that begin within one", now.Add(-5 * time.Hour), now, true},
		{"a part of a day", midnight.Add(-12*time.Hour - 20*time.Minute), midnight.Add(-9*time.Hour - 40*time.Minute), true},
		{"a few seconds", now.Add(-30 * time.Second), now, true},
		{"seven days", midnight.AddDate(0, 0, -6), now, false},
		{"days that begin and end within one", midnight.AddDate(0, 0, -8).Add(14*time.Hour + 7*time.Minute), midnight.AddDate(0, 0, -3).Add(9*time.Hour + 1*time.Minute), false},
	} {
		for _, command := range []string{"overview", "models"} {
			group := ""
			if command == "models" {
				group = "model"
			}
			r, err := db.Query(t.Context(), Request{Command: command, Desktop: true, TodayChart: c.name == "today", Now: now, Group: group, From: &c.from, Until: &c.until})
			if err != nil {
				t.Fatal(c.name, err)
			}
			chart := r.Usage
			if command == "models" {
				chart = r.ModelDays
				var table int64
				for _, m := range r.Models {
					table += m.Total
				}
				if table != r.Totals.Total {
					t.Errorf("%s: the table has %d of %d", c.name, table, r.Totals.Total)
				}
			}
			if c.name == "today" {
				var dim int64
				if dim, chart = partedAt(chart, midnight); dim == 0 {
					t.Errorf("%s: the chart has nothing of yesterday", command)
				}
			}
			if r.Totals.Total == 0 || sumOf(chart) != r.Totals.Total || r.Hourly != c.hourly {
				t.Errorf("%s of %s: the chart has %d of %d, hourly %v", command, c.name, sumOf(chart), r.Totals.Total, r.Hourly)
			}
			if sumOf(r.Days) <= r.Totals.Total {
				t.Errorf("%s of %s: the days end with the range", command, c.name)
			}
		}
	}
}

// Two days are short enough for hours, also when the clock changes in them.
func TestHoursOfUpToTwoDays(t *testing.T) {
	york, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	day := func(month time.Month, day int) time.Time { return time.Date(2026, month, day, 0, 0, 0, 0, york) }
	for _, c := range []struct {
		name        string
		from, until time.Time
		hours       int
		want        bool
	}{
		{"a day that loses an hour", day(3, 8), day(3, 9), 23, true},
		{"a day", day(3, 10), day(3, 11), 24, true},
		{"a day that gains an hour", day(11, 1), day(11, 2), 25, true},
		{"two days that lose an hour", day(3, 7), day(3, 9), 47, true},
		{"two days", day(3, 10), day(3, 12), 48, true},
		{"two days that gain an hour", day(10, 31), day(11, 2), 49, true},
		{"48 hours as the clock goes on", day(3, 7), day(3, 7).Add(48 * time.Hour), 48, true},
		{"three days", day(3, 10), day(3, 13), 72, false},
		{"three days that lose an hour", day(3, 7), day(3, 10), 71, false},
	} {
		if got := c.until.Sub(c.from); got != time.Duration(c.hours)*time.Hour {
			t.Fatal(c.name, "has", got)
		}
		if hourly(c.from, c.until) != c.want {
			t.Errorf("%s: hourly is not %v", c.name, c.want)
		}
		if !c.want || c.hours < 48 {
			continue
		}
		// A range that counts back from now begins up to a second early.
		if !hourly(c.from, c.until.Add(time.Second-1)) || hourly(c.from, c.until.Add(time.Second)) {
			t.Errorf("%s: a second more does not decide", c.name)
		}
	}
}

// The days of a billing cycle decide, not the ones that were asked for.
func TestACycleTurnsToDaysOnItsThirdDay(t *testing.T) {
	db := database(t)
	save(t, db, change{key: "file", events: []meter.Event{event("a", 10, 1)}})
	for day, want := range map[int]bool{1: true, 2: true, 3: false, 20: false} {
		now := time.Date(2026, 5, day, 10, 30, 0, 0, time.Local)
		from := midnightOf(now)
		for back, hourly := range map[int]bool{0: want, 1: false} {
			r, err := db.Query(t.Context(), Request{Desktop: true, Now: now, BillingPeriod: true, BillingCycle: back, From: &from, Until: &now})
			if err != nil {
				t.Fatal(err)
			}
			if r.Hourly != hourly {
				t.Errorf("day %d, %d cycles back: hourly is %v", day, back, r.Hourly)
			}
		}
	}
}

// In every zone the chart of today has the hours up to now, and those from
// midnight on add up to the figures, which stay with today.
func TestTodayAddsUpWhereTheClockChanges(t *testing.T) {
	for _, c := range []struct {
		name, zone string
		year       int
		month      time.Month
		day, hour  int
		back       time.Duration // from midnight to where the chart begins
	}{
		{"early", "America/New_York", 2026, 12, 28, 2, 21 * time.Hour},
		{"late", "America/New_York", 2026, 12, 28, 23, 0},
		{"late on a day of 23 hours", "America/New_York", 2026, 3, 8, 23, time.Hour},
		{"late on a day of 25 hours", "America/New_York", 2026, 11, 1, 23, 0},
		{"a day that begins at one", "America/Santiago", 2026, 9, 6, 2, 22 * time.Hour},
		{"a day with two midnights", "Asia/Amman", 2021, 10, 29, 2, 20 * time.Hour},
		{"half an hour off", "Asia/Kolkata", 2026, 12, 28, 2, 21 * time.Hour},
		{"a change of half an hour", "Australia/Lord_Howe", 2026, 10, 4, 10, 13 * time.Hour},
		{"the day after it", "Australia/Lord_Howe", 2026, 10, 5, 0, 23 * time.Hour},
		{"the day after the other one", "Australia/Lord_Howe", 2026, 4, 6, 0, 23 * time.Hour},
	} {
		t.Run(c.name, func(t *testing.T) {
			inZone(t, c.zone)
			now := time.Date(c.year, c.month, c.day, c.hour, 31, 0, 0, time.Local)
			midnight := Midnight(now)
			start := ChartStart(midnight, now)
			if midnight.Sub(start) != c.back {
				t.Fatal("the chart begins at", start)
			}
			checkTodayAddsUp(t, start, now)
		})
	}
}

// checkTodayAddsUp has use every eleven minutes up to now, and a chart that
// begins at start.
func checkTodayAddsUp(t *testing.T, start, now time.Time) {
	t.Helper()
	midnight := Midnight(now)
	var events []meter.Event
	var today, before int64
	for i := range 2 * 24 * 60 / 11 {
		e := event("e"+time.Duration(i).String(), int64(1+i%13), 1)
		e.At = now.Add(-time.Duration(i)*11*time.Minute - time.Second)
		events = append(events, e)
		if !e.At.Before(midnight) {
			today += e.Total
		} else if !e.At.Before(start) {
			before += e.Total
		}
	}
	db := database(t)
	save(t, db, change{key: "file", events: events})
	for _, command := range []string{"overview", "models"} {
		r, err := db.Query(t.Context(), Request{Command: command, Desktop: true, TodayChart: true, Now: now, From: &midnight, Until: &now})
		if err != nil {
			t.Fatal(err)
		}
		dim, lit := partedAt(append(r.Usage, r.ModelDays...), midnight)
		if r.Totals.Total != today || sumOf(lit) != today || dim != before || !r.Filter.From.Equal(midnight) {
			t.Errorf("%s: %d lit of %d, %d dim of %d, and the figures have %d from %v on", command, sumOf(lit), today, dim, before, r.Totals.Total, r.Filter.From)
		}
	}
}

// Only a range that the page calls today goes back in its chart, and only while
// it begins today.
func TestOnlyTheChartOfTodayGoesBack(t *testing.T) {
	now := time.Date(2026, 5, 20, 16, 40, 12, 345_678_900, time.Local)
	midnight := midnightOf(now)
	at := func(d time.Duration) *time.Time {
		one := midnight.Add(d)
		return &one
	}
	cutOff := now.Truncate(time.Millisecond)
	today, given := Request{TodayChart: true, Now: now}, Request{Now: now}
	for _, c := range []struct {
		name        string
		q           Request
		from, until *time.Time
		hourly      bool
		want        *time.Time
	}{
		{"today", today, at(0), &now, true, at(-7 * time.Hour)},
		{"today as the models ask for it", today, at(0), &cutOff, true, at(-7 * time.Hour)},
		{"today without an end", today, at(0), nil, true, at(-7 * time.Hour)},
		{"a cycle on its second day", today, at(-24 * time.Hour), &now, true, at(-24 * time.Hour)},
		{"days", today, at(0), &now, false, at(0)},
		{"given ends that are midnight and now", given, at(0), &cutOff, true, at(0)},
		{"yesterday", given, at(-24 * time.Hour), at(0), true, at(-24 * time.Hour)},
		{"five hours", given, at(11 * time.Hour), &now, true, at(11 * time.Hour)},
	} {
		r := Report{Filter: Filter{From: c.from, Until: c.until}, Hourly: c.hourly}
		if got := r.chartFilter(c.q); !got.From.Equal(*c.want) || got.Until != c.until || r.Filter.From != c.from {
			t.Errorf("%s: the chart is from %v, the figures from %v", c.name, got.From, r.Filter.From)
		}
	}
	if got := (&Report{Hourly: true}).chartFilter(today); got.From != nil {
		t.Error("all of the history begins at", got.From)
	}
}

// A billing cycle that began today has the chart of today. The figures stay with
// the cycle.
func TestTheFirstDayOfACycleGoesBack(t *testing.T) {
	db := database(t)
	now := time.Date(2026, 5, 1, 2, 31, 0, 0, time.Local)
	yesterday, today := event("a", 10, 1), event("b", 3, 1)
	yesterday.At, today.At = now.Add(-5*time.Hour), now.Add(-time.Hour)
	save(t, db, change{key: "file", events: []meter.Event{yesterday, today}})
	for _, goesBack := range []bool{false, true} {
		r, err := db.Query(t.Context(), Request{Desktop: true, TodayChart: goesBack, Now: now, BillingPeriod: true, Until: &now})
		if err != nil {
			t.Fatal(err)
		}
		dim, lit := partedAt(r.Usage, midnightOf(now))
		if (dim == 10) != goesBack || sumOf(lit) != 3 || r.Totals.Total != 3 || !r.Filter.From.Equal(midnightOf(now)) {
			t.Errorf("%v: %d of yesterday, %d of today, and %d in the figures", goesBack, dim, sumOf(lit), r.Totals.Total)
		}
	}
}
