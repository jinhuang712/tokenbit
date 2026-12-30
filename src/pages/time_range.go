package pages

import (
	"strconv"
	"strings"
	"time"

	"github.com/jinhuang712/tokenbit/src/index"
)

// timeRange is the stretch of time that the figures of a page are for. Its
// zero value is today.
type timeRange struct {
	Period     string // "", "yesterday", "7d" or another count of days, "month" for a billing period, or periodCustom
	Back       int    // billing periods or observed quota cycles back
	CycleGroup string // stable window series, independent of its next reset
	// The bounds of a custom range as unix times. One below zero counts back
	// from now, and an end of zero is now.
	From, Until int64
}

const (
	periodYesterday = "yesterday"
	periodMonth     = "month"
	periodQuota     = "quota"
	periodCustom    = "custom"

	secondsPerHour = 3600
	secondsPerDay  = hoursPerDay * secondsPerHour
	secondsPerWeek = pnDaysInWeek * secondsPerDay
	minutesPerDay  = hoursPerDay * minutesPerHour
)

// span is a range with the times it comes to.
type span struct{ from, until time.Time }

func lastDays(n int) timeRange {
	if n <= 1 {
		return timeRange{}
	}
	return timeRange{Period: strconv.Itoa(n) + "d"}
}

func lastSeconds(n int64) timeRange { return timeRange{Period: periodCustom, From: -n} }

// days is how many days up to now the range counts, today included.
func (r timeRange) days() int {
	n, _ := strconv.Atoi(strings.TrimSuffix(r.Period, "d"))
	return max(1, n)
}

// at is the range as of now. The index moves a billing period to its own day.
func (r timeRange) at(now time.Time) span {
	day := index.Midnight(now)
	switch r.Period {
	case periodYesterday:
		return span{index.MidnightAfter(day, -1), day}
	case periodMonth:
		return span{index.MidnightAfter(day, 1-day.Day()), now}
	case periodCustom:
		return span{momentAt(r.From, now), momentAt(r.Until, now)}
	}
	return span{index.MidnightAfter(day, 1-r.days()), now}
}

// momentAt is an end of a custom range. All but now itself are whole seconds,
// since a part of the range that is picked later keeps no less than that.
func momentAt(at int64, now time.Time) time.Time {
	switch {
	case at == 0:
		return now
	case at < 0:
		return now.Truncate(time.Second).Add(time.Duration(at) * time.Second)
	}
	return time.Unix(at, 0).In(now.Location())
}

// running reports a range that goes on to now.
func (r timeRange) running() bool {
	switch r.Period {
	case periodYesterday:
		return false
	case periodMonth, periodQuota:
		return r.Back == 0
	case periodCustom:
		return r.Until == 0
	}
	return true
}

// todayChart reports a range whose charts go back into yesterday on its first
// day: today, and a billing cycle that has just begun. A custom range keeps to
// the ends that the reader gave it, also where one is midnight.
func (r timeRange) todayChart() bool {
	return r.running() && r.Period != periodCustom && r.Period != periodQuota
}

// custom is a range between two times. An end that is not over yet is now.
func (s span) custom(now time.Time) timeRange {
	r := timeRange{Period: periodCustom, From: s.from.Unix(), Until: s.until.Unix()}
	if !s.until.Before(now) {
		r.Until = 0
	}
	return r
}

// whole reports a range of full days, the current one included.
func (s span) whole(now time.Time) bool {
	return s.from.Equal(index.Midnight(s.from)) && (s.until.Equal(index.Midnight(s.until)) || !s.until.Before(now))
}

// lastDay is the day that the range ends in.
func (s span) lastDay() time.Time { return index.Midnight(s.until.Add(-time.Nanosecond)) }

// step moves the range by its own length, back with -1 and on with 1. It is
// at times s now.
func (r timeRange) step(s span, by int, now time.Time) timeRange {
	if r.Period == periodMonth {
		r.Back -= by
		return r
	}
	if !s.whole(now) {
		length := max(s.until.Sub(s.from).Truncate(time.Second), time.Second)
		from := s.from.Add(time.Duration(by) * length)
		return span{from, from.Add(length)}.custom(now)
	}
	n := daysBetween(s.from, s.lastDay()) + 1
	from := index.MidnightAfter(s.from, by*n)
	next := span{from, index.MidnightAfter(from, n)}
	if by > 0 && next.lastDay().Equal(index.Midnight(now)) {
		return lastDays(n)
	}
	return next.custom(now)
}

// The two ends of a range.
type rangeEnd int

const (
	rangeFrom rangeEnd = iota
	rangeUntil
)

// moment is the end of the range that is asked for.
func (s span) moment(end rangeEnd) time.Time {
	if end == rangeFrom {
		return s.from
	}
	return s.until
}

// day is the day that an end is in.
func (s span) day(end rangeEnd) time.Time {
	if end == rangeFrom {
		return index.Midnight(s.from)
	}
	return s.lastDay()
}

// clock is the time of an end in minutes of its day, up to 24:00 for the end.
func (s span) clock(end rangeEnd) int {
	at := s.moment(end)
	if !at.Equal(index.Midnight(at)) {
		return at.Hour()*minutesPerHour + at.Minute()
	}
	if end == rangeFrom {
		return 0
	}
	return minutesPerDay
}

func clockOn(day time.Time, minutes int) time.Time {
	if minutes%minutesPerDay == 0 {
		return index.MidnightAfter(day, minutes/minutesPerDay)
	}
	return time.Date(day.Year(), day.Month(), day.Day(), 0, minutes, 0, 0, day.Location())
}

// setDay moves one end to another day. The other end gives way when it would
// come out on the wrong side. An end that was a whole day stays one.
func (r timeRange) setDay(s span, end rangeEnd, day, now time.Time) timeRange {
	minutes := s.clock(end)
	switch {
	case end == rangeFrom && r.From <= 0:
		minutes = 0
	case end == rangeUntil && r.Until <= 0:
		minutes = minutesPerDay
	}
	return r.setClock(s, end, clockOn(day, minutes), now)
}

// setClock moves one end to a time.
func (r timeRange) setClock(s span, end rangeEnd, at, now time.Time) timeRange {
	out := s.custom(now)
	if r.Period == periodCustom {
		out = r // an end that counts back from now goes on doing so
	}
	whole := span{index.Midnight(at), index.MidnightAfter(at, 1)}
	if end == rangeFrom {
		if !at.Before(now) {
			at = whole.from
		}
		out.From = at.Unix()
		if !at.Before(s.until) {
			out.Until = whole.custom(now).Until
		}
		return out
	}
	out.Until = span{s.from, at}.custom(now).Until
	if !s.from.Before(at) {
		out.From = index.Midnight(at.Add(-time.Nanosecond)).Unix()
	}
	return out
}

// setBack moves one end to a count of seconds before now.
func (r timeRange) setBack(s span, end rangeEnd, seconds int64, now time.Time) (timeRange, bool) {
	out := s.custom(now)
	if r.Period == periodCustom {
		out = r
	}
	at := momentAt(-seconds, now)
	if end == rangeFrom {
		out.From = -seconds
		return out, seconds > 0 && at.Before(s.until)
	}
	out.Until = -seconds
	return out, seconds > 0 && s.from.Before(at)
}

// ---- words ----

var backUnits = []named{{"h", words{"小时", "hours"}}, {"d", words{"天", "days"}}, {"w", words{"周", "weeks"}}}

var backSeconds = map[string]int64{"h": secondsPerHour, "d": secondsPerDay, "w": secondsPerWeek}

// backParts splits a count of seconds into its largest whole unit.
func backParts(seconds int64) (count int64, unit string) {
	for _, unit := range []string{"w", "d", "h"} {
		if n := backSeconds[unit]; seconds%n == 0 {
			return seconds / n, unit
		}
	}
	return max(1, seconds/secondsPerHour), "h"
}

func backText(seconds int64) string {
	count, unit := backParts(seconds)
	for _, u := range backUnits {
		if u.key == unit {
			return Amount(count, u.name.zh+"前", strings.TrimSuffix(u.name.en, "s")) + Say("", " ago")
		}
	}
	return ""
}

// dateText names a day, with its year unless it is this one.
func dateText(day, now time.Time) string {
	if day.Year() != now.Year() {
		return day.Format(Say("2006/01/02", "Jan 2, 2006"))
	}
	return day.Format(dayLayout())
}

// text names the ends of the range. Times show only where a day is not whole.
func (r timeRange) text(s span, now time.Time) (from, until string) {
	from, until = dateText(s.from, now), Say("现在", "Now")
	switch {
	case r.Period == periodCustom && r.From < 0:
		from = backText(-r.From)
	case s.clock(rangeFrom) != 0:
		from += clockAfter() + s.from.Format("15:04")
	}
	switch {
	case r.Period == periodCustom && r.Until < 0:
		until = backText(-r.Until)
	case r.running():
	case s.clock(rangeUntil) == minutesPerDay:
		if until = dateText(s.lastDay(), now); s.clock(rangeFrom) != 0 {
			until += clockAfter() + "24:00" // without it, a part of a day would seem to end before it begins
		}
	default:
		until = dateText(s.until, now) + clockAfter() + s.until.Format("15:04")
	}
	return from, until
}

// clockAfter stands between a day and a time in it.
func clockAfter() string { return Say(" ", ", ") }

// name is the range in words: a day, a part of one, or what lies between two
// ends.
func (r timeRange) name(s span, now time.Time) string {
	if !r.running() && s.day(rangeFrom).Equal(s.lastDay()) {
		if s.clock(rangeFrom) == 0 && s.clock(rangeUntil) == minutesPerDay {
			return dateText(s.from, now)
		}
		return dateText(s.from, now) + clockAfter() + s.clocks()
	}
	from, until := r.text(s, now)
	if r.running() {
		until = Say("现在", "now")
	}
	return from + Say(" 至 ", " to ") + until
}

// clocks are the times of a span within one day.
func (s span) clocks() string {
	from, until := s.from.Format("15:04"), s.until.Format("15:04")
	if s.clock(rangeUntil) == minutesPerDay {
		until = "24:00"
	}
	if from == until { // less than a minute, or the hour that comes again as the clock goes back
		return from
	}
	return from + "–" + until
}
