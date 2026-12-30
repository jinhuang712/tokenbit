package pages

import (
	"slices"
	"strconv"
	"time"

	"github.com/jinhuang712/tokenbit/src/index"
)

// timeline is how the charts beside the figures split the picked range: into
// the hours of a short one, and into the days of a longer one.
type timeline struct {
	hourly bool
	at     span        // what the chart covers, which can begin and end within an hour or a day
	starts []time.Time // of the hours or days
	end    time.Time   // of the last one
	open   int         // the hour or day that still fills, or -1
	// litFrom is the first hour of the picked range. Those before it are the end
	// of yesterday on the chart of today, and are dim. It is 0 on all others.
	litFrom int
}

// timelineSpec describes the range and granularity of a chart timeline.
type timelineSpec struct {
	at         span
	hourly     bool
	running    bool
	todayChart bool // the first day goes back into yesterday
	now        time.Time
}

// newTimeline splits a range as of now. Today shows the last 24 hours, the one
// that still fills included.
func newTimeline(spec timelineSpec) timeline {
	t := timeline{hourly: spec.hourly, at: span{spec.at.from.Local(), spec.at.until.Local()}, open: -1}
	if spec.running {
		t.at.until = spec.now.Local() // the end that was asked for can lack a part of a millisecond
	}
	picked, until := t.at.from, t.at.until
	first := index.HourStart(picked)
	if spec.hourly && spec.todayChart && picked.Equal(index.Midnight(until)) {
		// Whole hours before midnight, which are not those of the clock where it
		// changed by half of one in between.
		first = index.ChartStart(picked, until)
		t.at.from = first
		until = until.Add(time.Nanosecond) // an hour that begins just now is there too
	}
	next := func(after int) time.Time { return index.MidnightAfter(t.at.from, after) }
	if spec.hourly {
		next = func(after int) time.Time { return first.Add(time.Duration(after) * time.Hour) }
	}
	t.starts, t.end = []time.Time{next(0)}, next(1)
	for t.end.Before(until) {
		t.starts, t.end = append(t.starts, t.end), next(len(t.starts)+1)
	}
	if spec.running && t.at.until.Before(t.end) {
		t.open = t.find(t.at.until)
	}
	if t.at.from.Before(picked) {
		t.litFrom = t.find(picked)
	}
	return t
}

// find is the hour or day that a time in the range belongs to. Usage comes by
// quarter hour, and the first one can begin before the range.
func (t timeline) find(at time.Time) int {
	i, begins := slices.BinarySearchFunc(t.starts, at, time.Time.Compare)
	if !begins {
		i--
	}
	return max(i, 0)
}

// last is the last hour or day that has begun. Nothing can be read or picked
// after it.
func (t timeline) last() int {
	if t.open >= 0 {
		return t.open
	}
	return len(t.starts) - 1
}

// whole is an hour or a day from its start to its end.
func (t timeline) whole(i int) span {
	if i+1 < len(t.starts) {
		return span{t.starts[i], t.starts[i+1]}
	}
	return span{t.starts[i], t.end}
}

// part is what the range covers of an hour or a day.
func (t timeline) part(i int) span {
	out := t.whole(i)
	if out.from.Before(t.at.from) {
		out.from = t.at.from
	}
	if t.at.until.Before(out.until) {
		out.until = t.at.until
	}
	return out
}

// stretch are hours or days in a row, up to but without to. The zero value is
// none.
type stretch struct{ from, to int }

// cut is the range over a stretch of the chart. There is none over all that is
// lit, which is the range already, and none that would be empty.
func (t timeline) cut(s stretch, now time.Time) (timeRange, bool) {
	if s.from == t.litFrom && s.to > t.last() {
		return timeRange{}, false
	}
	at := span{t.part(s.from).from, t.part(s.to - 1).until}
	if s.to > t.last() && t.open >= 0 {
		at.until = now
	}
	r := at.custom(now)
	if r.Until == 0 && at.from.Equal(index.Midnight(now.Local())) {
		r = timeRange{} // today
	}
	picked := r.at(now)
	return r, picked.from.Before(picked.until.Truncate(time.Millisecond))
}

// ---- words ----

// per picks the words of a chart of hours or of days.
func (t timeline) per(hour, day words) string {
	if t.hourly {
		return hour.String()
	}
	return day.String()
}

// overnight reports hours of more than one day.
func (t timeline) overnight() bool {
	return t.hourly && !pnSameDay(t.starts[0], t.starts[len(t.starts)-1])
}

func (t timeline) beginsDay(i int) bool {
	if i == 0 {
		return t.starts[0].Equal(index.Midnight(t.starts[0]))
	}
	return !pnSameDay(t.starts[i-1], t.starts[i])
}

// mark names an hour or a day under the chart. Midnight between two days has
// the date of the new one.
func (t timeline) mark(i int) string {
	if !t.hourly || t.overnight() && t.beginsDay(i) {
		return t.starts[i].Format(dayLayout())
	}
	return t.starts[i].Format("15:04")
}

// name names an hour or a day away from the chart.
func (t timeline) name(i int) string {
	if t.overnight() {
		return t.starts[i].Format(minuteLayout())
	}
	if t.hourly {
		return t.starts[i].Format("15:04")
	}
	return t.starts[i].Format(dayLayout())
}

// head names an hour or a day above its figures, with its times where the
// range covers only a part of it. The day that still fills has a mark of its
// own in the chart.
func (t timeline) head(i int) string {
	at, whole, day := t.part(i), t.whole(i), t.starts[i].Format(dayLayout())
	switch {
	case t.hourly && !t.overnight():
		return at.clocks()
	case !t.hourly && at.from.Equal(whole.from) && (i == t.open || at.until.Equal(whole.until)):
		return day
	}
	return day + clockAfter() + at.clocks()
}

// keys tell the hours and days of all charts apart, for what moves in them.
func (t timeline) keys(name string) []string {
	unit := " day "
	if t.hourly {
		unit = " hour "
	}
	out := make([]string, len(t.starts))
	for i, start := range t.starts {
		out[i] = name + unit + strconv.FormatInt(start.Unix(), 10)
	}
	return out
}
