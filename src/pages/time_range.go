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
	Period string // "", "yesterday", "7d" or another count of days, "month" for a billing period, or periodCustom
	Back   int    // billing periods before this one
	// The bounds of a custom range as unix times. One below zero counts back
	// from now, and an end of zero is now.
	From, Until int64
}

const (
	periodYesterday = "yesterday"
	periodMonth     = "month"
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
		return span{day.AddDate(0, 0, -1), day}
	case periodMonth:
		return span{day.AddDate(0, 0, 1-day.Day()), now}
	case periodCustom:
		return span{momentAt(r.From, now), momentAt(r.Until, now)}
	}
	return span{day.AddDate(0, 0, 1-r.days()), now}
}

func momentAt(at int64, now time.Time) time.Time {
	if at <= 0 {
		return now.Add(time.Duration(at) * time.Second)
	}
	return time.Unix(at, 0).In(now.Location())
}

// running reports a range that goes on to now.
func (r timeRange) running() bool {
	switch r.Period {
	case periodYesterday:
		return false
	case periodMonth:
		return r.Back == 0
	case periodCustom:
		return r.Until == 0
	}
	return true
}

// framed reports a range that stands on its own among the days of a chart,
// unlike the usual ones that end today.
func (r timeRange) framed() bool { return r.Period == periodCustom || !r.running() }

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
		length := s.until.Sub(s.from)
		from := s.from.Add(time.Duration(by) * length)
		return span{from, from.Add(length)}.custom(now)
	}
	n := daysBetween(s.from, s.lastDay()) + 1
	from := s.from.AddDate(0, 0, by*n)
	next := span{from, from.AddDate(0, 0, n)}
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
	if minutes := at.Hour()*minutesPerHour + at.Minute(); minutes > 0 || end == rangeFrom {
		return minutes
	}
	return minutesPerDay
}

func clockOn(day time.Time, minutes int) time.Time {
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
	whole := span{index.Midnight(at), index.Midnight(at).AddDate(0, 0, 1)}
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
	at := now.Add(-time.Duration(seconds) * time.Second)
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
		from += s.from.Format(" 15:04")
	}
	switch {
	case r.Period == periodCustom && r.Until < 0:
		until = backText(-r.Until)
	case r.running():
	case s.clock(rangeUntil) == minutesPerDay:
		until = dateText(s.lastDay(), now)
	default:
		until = dateText(s.until, now) + s.until.Format(" 15:04")
	}
	return from, until
}
