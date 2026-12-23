package pages

import (
	"testing"
	"time"
)

// rangeNow is a Tuesday afternoon.
var rangeNow = time.Date(2026, 12, 22, 16, 40, 0, 123, time.Local)

func onDay(day int) time.Time {
	return time.Date(2026, 12, day, 0, 0, 0, 0, time.Local)
}

func daySpan(from, last time.Time) timeRange {
	return span{from, last.AddDate(0, 0, 1)}.custom(rangeNow)
}

func TestRangesComeToTimes(t *testing.T) {
	for _, c := range []struct {
		r           timeRange
		from, until time.Time
		words       [2]string
	}{
		{timeRange{}, onDay(22), rangeNow, [2]string{"12/22", "现在"}},
		{timeRange{Period: periodYesterday}, onDay(21), onDay(22), [2]string{"12/21", "12/21"}},
		{lastDays(7), onDay(16), rangeNow, [2]string{"12/16", "现在"}},
		{lastDays(1), onDay(22), rangeNow, [2]string{"12/22", "现在"}},
		{lastSeconds(5 * secondsPerHour), rangeNow.Add(-5 * time.Hour), rangeNow, [2]string{"5 小时前", "现在"}},
		{timeRange{Period: periodCustom, From: -2 * secondsPerWeek, Until: -3 * secondsPerDay}, rangeNow.Add(-14 * 24 * time.Hour), rangeNow.Add(-3 * 24 * time.Hour), [2]string{"2 周前", "3 天前"}},
		{daySpan(onDay(7), onDay(13)), onDay(7), onDay(14), [2]string{"12/07", "12/13"}},
		{span{onDay(7).Add(90 * time.Minute), onDay(8).Add(14 * time.Hour)}.custom(rangeNow), onDay(7).Add(90 * time.Minute), onDay(8).Add(14 * time.Hour), [2]string{"12/07 01:30", "12/08 14:00"}},
		{daySpan(onDay(20), onDay(22)), onDay(20), rangeNow, [2]string{"12/20", "现在"}},
	} {
		at := c.r.at(rangeNow)
		if !at.from.Equal(c.from) || !at.until.Equal(c.until) {
			t.Errorf("%+v came to %v", c.r, at)
		}
		if from, until := c.r.text(at, rangeNow); from != c.words[0] || until != c.words[1] {
			t.Errorf("%+v reads %s to %s", c.r, from, until)
		}
	}
	if got := dateText(time.Date(2025, 12, 30, 0, 0, 0, 0, time.Local), rangeNow); got != "2025/12/30" {
		t.Error("a day of another year has no year", got)
	}
}

func TestStepMovesByTheOwnLength(t *testing.T) {
	step := func(r timeRange, by int) timeRange { return r.step(r.at(rangeNow), by, rangeNow) }
	week := lastDays(7)
	before := step(week, -1)
	if before != daySpan(onDay(9), onDay(15)) {
		t.Fatal(before)
	}
	if again := step(before, 1); again != week {
		t.Fatal("a step back and on does not return", again)
	}
	if got := step(timeRange{Period: periodYesterday}, 1); got != (timeRange{}) {
		t.Fatal(got)
	}
	month := timeRange{Period: periodMonth}
	if got := step(step(month, -1), -1); got.Back != 2 || step(got, 1).Back != 1 {
		t.Fatal(got)
	}
	hours := step(lastSeconds(5*secondsPerHour), -1)
	if at := hours.at(rangeNow); at.until.Sub(at.from) != 5*time.Hour || rangeNow.Sub(at.until).Round(time.Second) != 5*time.Hour {
		t.Fatal(at)
	}
}

func TestEndsMoveToADay(t *testing.T) {
	move := func(r timeRange, end rangeEnd, day time.Time) timeRange {
		return r.setDay(r.at(rangeNow), end, day, rangeNow)
	}
	from := move(lastDays(7), rangeFrom, onDay(7))
	if from.From != onDay(7).Unix() || from.Until != 0 {
		t.Fatal(from)
	}
	both := move(from, rangeUntil, onDay(13))
	if both != daySpan(onDay(7), onDay(13)) {
		t.Fatal(both)
	}
	// The other end gives way instead of coming out on the wrong side.
	if got := move(both, rangeFrom, onDay(18)); got != daySpan(onDay(18), onDay(18)) {
		t.Fatal(got)
	}
	if got := move(both, rangeUntil, onDay(3)); got != daySpan(onDay(3), onDay(3)) {
		t.Fatal(got)
	}
	if got := move(both, rangeUntil, onDay(22)); got.Until != 0 {
		t.Fatal("today does not go on", got)
	}
	// A time stays when the day changes, and a count back from now does not.
	at := both.at(rangeNow)
	timed := both.setClock(at, rangeFrom, clockOn(onDay(7), 14*60+30), rangeNow)
	if got := move(timed, rangeFrom, onDay(9)); got.From != onDay(9).Add(14*time.Hour+30*time.Minute).Unix() {
		t.Fatal(got)
	}
	if got := move(lastSeconds(secondsPerDay), rangeFrom, onDay(9)); got.From != onDay(9).Unix() {
		t.Fatal(got)
	}
}

func TestEndsCountBackFromNow(t *testing.T) {
	week := daySpan(onDay(7), onDay(13))
	at := week.at(rangeNow)
	if got, ok := week.setBack(at, rangeUntil, 10*secondsPerDay, rangeNow); !ok || got.Until != -10*secondsPerDay || got.From != week.From {
		t.Fatal(got, ok)
	}
	if _, ok := week.setBack(at, rangeFrom, 2*secondsPerDay, rangeNow); ok {
		t.Fatal("begins after its end")
	}
	if _, ok := week.setBack(at, rangeUntil, 30*secondsPerDay, rangeNow); ok {
		t.Fatal("ends before it begins")
	}
	for seconds, want := range map[int64]string{secondsPerHour: "1 小时前", 36 * secondsPerHour: "36 小时前", 3 * secondsPerDay: "3 天前", 2 * secondsPerWeek: "2 周前"} {
		if got := backText(seconds); got != want {
			t.Error(got, want)
		}
	}
}
