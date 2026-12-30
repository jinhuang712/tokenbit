package pages

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/tokenbit/src/index"
)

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

func TestTodayGoesBackADayOfHours(t *testing.T) {
	inZone(t, "America/New_York")
	for _, c := range []struct {
		month time.Month
		day   int
		lit   int // at half past ten
	}{{12, 22, 13}, {3, 8, 14}, {11, 1, 12}} {
		now := time.Date(2026, c.month, c.day, 10, 30, 0, 0, time.Local)
		line := newTimeline(timelineSpec{at: timeRange{}.at(now), hourly: true, running: true, todayChart: true, now: now})
		if len(line.starts) != 24 || line.open != 23 || line.last() != 23 || line.litFrom != c.lit || !line.end.Equal(now.Add(30*time.Minute)) {
			t.Errorf("%d/%d has %d hours, lit from %d, %d is open, up to %v", c.month, c.day, len(line.starts), line.litFrom, line.open, line.end)
		}
		for i, start := range line.starts {
			if start.Minute() != 0 || line.find(start) != i || line.find(start.Add(59*time.Minute)) != i {
				t.Error("an hour is not where it belongs", i, start)
			}
		}
		// The day before is over, so none of its hours is open.
		at := timeRange{Period: periodYesterday}.at(now)
		if line = newTimeline(timelineSpec{at: at, hourly: true, now: now}); len(line.starts) != 24 || line.open != -1 || line.last() != 23 || line.litFrom != 0 {
			t.Error("yesterday has", len(line.starts), "hours, and open is", line.open)
		}
	}
}

// Where the clock goes on at midnight, a day begins at one. No day may lose its
// hours or its usage for that, nor the ones around it.
func TestDaysThatBeginAtOne(t *testing.T) {
	for zone, on := range map[string]time.Time{
		"America/Santiago": time.Date(2026, 9, 6, 0, 0, 0, 0, time.UTC),
		"America/Havana":   time.Date(2026, 3, 8, 0, 0, 0, 0, time.UTC),
		"Atlantic/Azores":  time.Date(2026, 3, 29, 0, 0, 0, 0, time.UTC),
		"Asia/Beirut":      time.Date(2026, 3, 29, 0, 0, 0, 0, time.UTC),
	} {
		t.Run(zone, func(t *testing.T) {
			inZone(t, zone)
			clock := func(day, hour, minute int) time.Time {
				return time.Date(on.Year(), on.Month(), on.Day()+day, hour, minute, 0, 0, time.Local)
			}
			for _, day := range []int{-1, 0, 1} {
				for _, hour := range []int{1, 2, 12, 22, 23} {
					now := clock(day, hour, 30)
					line := newTimeline(timelineSpec{at: timeRange{}.at(now), hourly: true, running: true, todayChart: true, now: now})
					lit := line.litFrom
					if want := 23 - int(now.Sub(index.Midnight(now)).Hours()); len(line.starts) != 24 || line.open != 23 || lit != want || !line.starts[23].Equal(clock(day, hour, 0)) {
						t.Errorf("at %v there are %d hours from %v to %v, lit from %d, open is %d", now, len(line.starts), line.starts[0], line.end, lit, line.open)
					}
					at := timeRange{Period: periodYesterday}.at(now)
					before := newTimeline(timelineSpec{at: at, hourly: true, now: now})
					if want := map[int]int{-1: 24, 0: 24, 1: 23}[day]; len(before.starts) != want || !before.end.Equal(line.starts[lit]) {
						t.Errorf("the day before %v has %d hours up to %v", now, len(before.starts), before.end)
					}
				}
			}
			now := clock(3, 12, 30)
			var r index.Report
			r.Hourly = false
			for i := -5; i <= 3; i++ {
				for _, hour := range []int{1, 12, 23} {
					r.Days = append(r.Days, index.Group{Client: "claude", Last: clock(i, hour, 0).UTC(), Total: 10})
				}
			}
			week := lastDays(7).at(now)
			v := &Screen{Select: Selection{timeRange: lastDays(7)}, Now: now, From: week.from, Until: now}
			populateDays(v, r, now)
			for i, d := range v.Days[len(v.Days)-9:] {
				if want := clock(i-5, 12, 0); d.Total != 30 && i < 8 || d.At.Day() != want.Day() || !d.At.Equal(index.Midnight(want)) {
					t.Errorf("%v has %d", d.At, d.Total)
				}
			}
			if last := v.Days[len(v.Days)-1]; last.Total != 30 || !last.At.Equal(index.Midnight(now)) {
				t.Error("today is", last)
			}
			line := newTimeline(timelineSpec{at: week, running: true, now: now})
			if len(line.starts) != 7 || line.open != 6 {
				t.Fatal(line.starts)
			}
			for i, start := range line.starts {
				if head := clock(i-3, 12, 0).Format(dayLayout()); start.Day() != clock(i-3, 12, 0).Day() || line.head(i) != head || line.mark(i) != head {
					t.Error("day", i, "begins at", start, "and is", line.head(i))
				}
			}
			// A click on that day leads to the whole of it.
			r1, ok := line.cut(stretch{3, 4}, now)
			at := r1.at(now)
			from, until := r1.text(at, now)
			day := on.Format(dayLayout())
			if !ok || at.until.Sub(at.from) != 23*time.Hour || from != day || until != day || r1.name(at, now) != day {
				t.Error(at, from, until, r1.name(at, now))
			}
			if back := r1.step(at, -1, now).at(now); back.until != at.from || back.until.Sub(back.from) != 24*time.Hour {
				t.Error("the day before is", back)
			}
			v = &Screen{From: week.from, Until: now, Now: now, Weekly: &index.Weekly{}}
			if days := ledgerDays(v); len(days) != 7 || !days[4].Equal(index.Midnight(clock(1, 12, 0))) {
				t.Error("the ledger has", days)
			}
			v.From, v.Until = index.WeekRange(now, 1)
			if w := newWeekDays(v); len(w.days) != pnDaysInWeek || v.Until.Hour() != 0 {
				t.Error("the week has", len(w.days), "days up to", v.Until)
			}
		})
	}
}

// Half a minute into a day it is not midnight again.
func TestTheFirstMinuteOfADay(t *testing.T) {
	for seconds, want := range map[int]string{30: "12/22 00:00", 70: "12/22 00:00–00:01"} {
		now := onDay(22).Add(time.Duration(seconds) * time.Second)
		line := newTimeline(timelineSpec{at: timeRange{}.at(now), hourly: true, running: true, todayChart: true, now: now})
		if len(line.starts) != 24 || line.open != 23 || line.litFrom != 23 || line.head(23) != want {
			t.Error(seconds, "seconds after midnight the open hour is", line.head(23), "of", len(line.starts))
		}
		early := span{onDay(21), now}
		r := early.custom(rangeNow)
		if _, until := r.text(early, rangeNow); until != "12/22 "+want[len(want)-5:] || early.clock(rangeUntil) != seconds/60 {
			t.Error(seconds, "seconds after midnight reads", until)
		}
	}
	if whole := (span{onDay(21), onDay(22)}); whole.clock(rangeUntil) != minutesPerDay || whole.clocks() != "00:00–24:00" {
		t.Error(whole.clocks())
	}
}

func TestTheChartCoversItsRangeAlone(t *testing.T) {
	day := index.Midnight(rangeNow)
	at := func(back, hour, minute int) time.Time {
		return day.AddDate(0, 0, -back).Add(time.Duration(hour)*time.Hour + time.Duration(minute)*time.Minute)
	}
	month := span{at(1, 0, 0), rangeNow} // a billing cycle on its second day
	for _, c := range []struct {
		name        string
		r           timeRange
		at          span
		hourly      bool
		parts, open int
		first       string
	}{
		{"today", timeRange{}, timeRange{}.at(rangeNow), true, 24, 23, "12/21 17:00–18:00"},
		{"from midnight on", span{day, rangeNow}.custom(rangeNow), span{day, rangeNow}, true, 17, 16, "00:00–01:00"},
		{"yesterday", timeRange{Period: periodYesterday}, span{at(1, 0, 0), day}, true, 24, -1, "00:00–01:00"},
		{"five hours", lastSeconds(5 * secondsPerHour), lastSeconds(5 * secondsPerHour).at(rangeNow), true, 6, 5, "11:40–12:00"},
		{"24 hours", lastSeconds(secondsPerDay), lastSeconds(secondsPerDay).at(rangeNow), true, 25, 24, "12/21 16:40–17:00"},
		{"48 hours", lastSeconds(2 * secondsPerDay), lastSeconds(2 * secondsPerDay).at(rangeNow), true, 49, 48, "12/20 16:40–17:00"},
		{"the second day of a cycle", timeRange{Period: periodMonth}, month, true, 41, 40, "12/21 00:00–01:00"},
		{"a few hours", span{at(3, 11, 40), at(3, 14, 20)}.custom(rangeNow), span{at(3, 11, 40), at(3, 14, 20)}, true, 4, -1, "11:40–12:00"},
		{"an hour", span{at(3, 11, 0), at(3, 12, 0)}.custom(rangeNow), span{at(3, 11, 0), at(3, 12, 0)}, true, 1, -1, "11:00–12:00"},
		{"seven days", lastDays(7), lastDays(7).at(rangeNow), false, 7, 6, "12/16"},
		{"thirty days", lastDays(30), lastDays(30).at(rangeNow), false, 30, 29, "11/23"},
		{"a cycle", timeRange{Period: periodMonth}, timeRange{Period: periodMonth}.at(rangeNow), false, 22, 21, "12/01"},
		{"the cycle before", timeRange{Period: periodMonth, Back: 1}, span{day.AddDate(0, -1, -21), day.AddDate(0, 0, -21)}, false, 30, -1, "11/01"},
		{"days from within one", span{at(6, 14, 30), at(2, 9, 0)}.custom(rangeNow), span{at(6, 14, 30), at(2, 9, 0)}, false, 5, -1, "12/16 14:30–24:00"},
	} {
		line := newTimeline(timelineSpec{at: c.at, hourly: c.hourly, running: c.r.running(), todayChart: c.r.todayChart(), now: rangeNow})
		if len(line.starts) != c.parts || line.open != c.open || line.head(0) != c.first {
			t.Errorf("%s: %d parts, open %d, the first %q", c.name, len(line.starts), line.open, line.head(0))
		}
	}
	five := newTimeline(timelineSpec{at: lastSeconds(5 * secondsPerHour).at(rangeNow), hourly: true, running: true, now: rangeNow})
	if five.head(1) != "12:00–13:00" || five.head(5) != "16:00–16:40" {
		t.Error(five.head(1), five.head(5))
	}
	days := newTimeline(timelineSpec{at: span{at(6, 14, 30), at(2, 9, 0)}, now: rangeNow})
	if days.head(1) != "12/17" || days.head(4) != "12/20 00:00–09:00" {
		t.Error(days.head(1), days.head(4))
	}
	if week := newTimeline(timelineSpec{at: lastDays(7).at(rangeNow), running: true, now: rangeNow}); week.head(6) != "12/22" {
		t.Error("the open day is", week.head(6))
	}
}

// The end of a range of models lacks a part of a millisecond.
func TestTheOpenHourDoesNotRestOnTheEnd(t *testing.T) {
	for _, now := range []time.Time{rangeNow, index.Midnight(rangeNow).Add(16 * time.Hour), index.Midnight(rangeNow).Add(16*time.Hour + 300*time.Nanosecond)} {
		at := timeRange{}.at(now)
		at.until = at.until.Truncate(time.Millisecond)
		if line := newTimeline(timelineSpec{at: at, hourly: true, running: true, todayChart: true, now: now}); line.open != 23 || line.starts[23].Hour() != 16 {
			t.Error("at", now, "the open hour is", line.open)
		}
	}
}

// Whatever is picked on a chart is a range that the index can answer, and lies
// within what the chart shows.
func TestEveryCutIsARange(t *testing.T) {
	midnight := index.Midnight(rangeNow)
	for _, now := range []time.Time{rangeNow, midnight.Add(time.Nanosecond), midnight.Add(time.Second), midnight.Add(30 * time.Minute), midnight.Add(16 * time.Hour), midnight.Add(16*time.Hour + time.Microsecond), midnight.Add(24*time.Hour - time.Millisecond)} {
		for _, r := range []timeRange{
			{}, {Period: periodCustom, From: index.Midnight(now).Unix()}, {Period: periodYesterday}, lastSeconds(secondsPerHour), lastSeconds(5 * secondsPerHour), lastSeconds(secondsPerDay), lastSeconds(2 * secondsPerDay), lastDays(7),
			{Period: periodCustom, From: -3*secondsPerDay - 5000, Until: -3 * secondsPerDay}, {Period: periodCustom, From: -9 * secondsPerDay, Until: -3 * secondsPerDay},
		} {
			at := r.at(now)
			line := newTimeline(timelineSpec{at: at, hourly: inHours(at), running: r.running(), todayChart: r.todayChart(), now: now})
			for from := 0; from <= line.last(); from++ {
				for to := from + 1; to <= line.last()+1; to++ {
					cut, ok := line.cut(stretch{from, to}, now)
					if from == line.litFrom && to == line.last()+1 {
						if ok {
							t.Error(r, "at", now, "is cut to itself")
						}
						continue
					}
					got := cut.at(now)
					switch {
					case !ok && got.until.Sub(got.from) >= time.Second:
						t.Error(r, "at", now, "has no cut from", from, "to", to)
					case ok && (!got.from.Before(got.until.Truncate(time.Millisecond)) || got.until.After(now) || got.from.Before(line.at.from) || got.until.After(at.until)):
						t.Error(r, "at", now, "is cut to", got)
					}
				}
			}
		}
	}
}

func TestRangesHaveNames(t *testing.T) {
	at := func(day, hour int) time.Time { return onDay(day).Add(time.Duration(hour) * time.Hour) }
	custom := func(from, until time.Time) timeRange { return span{from, until}.custom(rangeNow) }
	for _, c := range []struct {
		r      timeRange
		zh, en string
	}{
		{timeRange{}, "今天", "Today"},
		{timeRange{Period: periodYesterday}, "昨天", "Yesterday"},
		{lastDays(7), "近 7 天", "Last 7 days"},
		{timeRange{Period: periodMonth}, "本账期", "This cycle"},
		{timeRange{Period: periodMonth, Back: 1}, "上一账期", "Last cycle"},
		{lastSeconds(secondsPerHour), "最近 1 小时", "Last 1 hour"},
		{lastSeconds(secondsPerDay), "最近 24 小时", "Last 24 hours"},
		{lastSeconds(2 * secondsPerWeek), "近 14 天", "Last 14 days"},
		{custom(at(7, 0), at(14, 0)), "12/07 至 12/13", "Dec 7 to Dec 13"},
		{custom(at(7, 0), at(8, 0)), "12/07", "Dec 7"},
		{custom(at(7, 11), at(7, 12)), "12/07 11:00–12:00", "Dec 7, 11:00–12:00"},
		{custom(at(7, 23), at(8, 0)), "12/07 23:00–24:00", "Dec 7, 23:00–24:00"},
		{custom(at(7, 11), at(8, 12)), "12/07 11:00 至 12/08 12:00", "Dec 7, 11:00 to Dec 8, 12:00"},
		{custom(at(20, 0), rangeNow), "12/20 至 现在", "Dec 20 to now"},
	} {
		span := c.r.at(rangeNow)
		v := &Screen{Select: Selection{timeRange: c.r}, Now: rangeNow, From: span.from, Until: span.until}
		zh := v.chartName()
		inEnglish.Store(true)
		en := v.chartName()
		inEnglish.Store(false)
		if zh != c.zh || en != c.en {
			t.Errorf("%+v is %q and %q, not %q and %q", c.r, zh, en, c.zh, c.en)
		}
	}
}

// The labels under a chart stand apart, at any width of the window and over
// any range, and a day that begins among the hours has its date.
func TestLabelsUnderAChartStandApart(t *testing.T) {
	inZone(t, "Europe/Berlin")
	const apart, pages = 6, 268 // and what lies beside the charts
	noon := func(month time.Month, day int) time.Time {
		return time.Date(2026, month, day, 12, 25, 0, 0, time.Local)
	}
	ranges := map[string]timeRange{"today": {}, "7d": lastDays(7), "14d": lastDays(14), "22d": lastDays(22), "30d": lastDays(30), "90d": lastDays(90), "400d": lastDays(400)}
	for _, hours := range []int64{1, 5, 6, 12, 24, 25, 36, 47, 48} {
		ranges[fmt.Sprint(hours, "h")] = lastSeconds(hours * secondsPerHour)
	}
	check := func(p *ui.Painter, width float32, name string, r timeRange, now time.Time) {
		at := r.at(now)
		line := newTimeline(timelineSpec{at: at, hourly: strings.HasSuffix(name, "h") || name == "today", running: r.running(), todayChart: r.todayChart(), now: now})
		scale := scaleDays(ui.Rect{X: 40, W: width}, len(line.starts), 100)
		ticks, end := scale.ticks(line), float32(0)
		if len(ticks) == 0 {
			t.Errorf("%s over %.0f has no label", name, width)
		}
		for n, i := range ticks {
			label := pnPlotLabel(p, line.mark(i))
			left := scale.labelLeft(i, label.Width)
			if n > 0 && left < end+apart {
				t.Errorf("%s of %v over %.0f: %q begins at %.0f, and the one before ends at %.0f", name, now, width, line.mark(i), left, end)
			}
			if end = left + label.Width; end > scale.box.X+scale.box.W+4 {
				t.Errorf("%s over %.0f: %q runs over the edge", name, width, line.mark(i))
			}
		}
		for i := 1; line.hourly && i < len(line.starts); i++ {
			begins := line.starts[i].Hour() == 0
			if begins && (!slices.Contains(ticks, i) || line.mark(i) != line.starts[i].Format(dayLayout())) {
				t.Errorf("%s over %.0f: the day of %v has no date", name, width, line.starts[i])
			}
		}
	}
	for _, language := range []bool{false, true} {
		inEnglish.Store(language)
		drawn := false
		tt := ui.NewTester(func() {
			ui.Box().Draw(func(p *ui.Painter, _ ui.Rect) {
				drawn = true
				for _, width := range []float32{leastWidth - pages, 980 - pages, WindowWidth - pages, 1800} {
					for name, r := range ranges {
						for _, now := range []time.Time{noon(12, 22), noon(3, 29), noon(3, 30), noon(10, 25), noon(10, 26)} { // the clock changes on two of them
							check(p, width, name, r, now)
						}
					}
				}
			})
		}, 100, 100)
		tt.Frame()
		tt.Close()
		if !drawn {
			t.Error("nothing was drawn")
		}
	}
	inEnglish.Store(false)
}

func TestLabelsAreEvenOnTheClock(t *testing.T) {
	marks := func(r timeRange, hourly bool, width float32) string {
		line := newTimeline(timelineSpec{at: r.at(rangeNow), hourly: hourly, running: r.running(), todayChart: r.todayChart(), now: rangeNow})
		var out []string
		for _, i := range scaleDays(ui.Rect{W: width}, len(line.starts), 100).ticks(line) {
			out = append(out, line.mark(i))
		}
		return strings.Join(out, " ")
	}
	for _, c := range []struct {
		r      timeRange
		hourly bool
		width  float32
		want   string
	}{
		{timeRange{}, true, 712, "18:00 21:00 12/22 03:00 06:00 09:00 12:00 15:00"},
		{timeRange{}, true, 400, "18:00 12/22 06:00 12:00"},
		{lastSeconds(5 * secondsPerHour), true, 712, "11:00 12:00 13:00 14:00 15:00 16:00"},
		{lastSeconds(secondsPerDay), true, 712, "18:00 21:00 12/22 03:00 06:00 09:00 12:00 15:00"},
		{lastSeconds(2 * secondsPerDay), true, 712, "18:00 12/21 06:00 12:00 18:00 12/22 06:00 12:00"},
		{lastDays(7), false, 712, "12/16 12/17 12/18 12/19 12/20 12/21 12/22"},
		{lastDays(14), false, 712, "12/09 12/11 12/13 12/15 12/17 12/19 12/21"},
		{lastDays(30), false, 712, "11/23 11/30 12/07 12/14 12/21"},
		{lastDays(30), false, 862, "11/23 11/30 12/07 12/14 12/21"},
		{lastDays(90), false, 712, "09/24 10/08 10/22 11/05 11/19 12/03 12/17"},
	} {
		if got := marks(c.r, c.hourly, c.width); got != c.want {
			t.Errorf("%v over %.0f: %s, want %s", c.r, c.width, got, c.want)
		}
	}
}

// One hour alone stands in the middle, with its strip around it.
func TestAnHourAloneStandsInTheMiddle(t *testing.T) {
	box := ui.Rect{X: 100, Y: 10, W: 712, H: 100}
	scale := scaleDays(box, 1, 100)
	if middle := scale.box.X + scale.box.W/2; scale.x(0) != middle || scale.day(box.X, 1) != 0 || scale.day(box.X+box.W, 1) != 0 {
		t.Fatal(scale.x(0), middle)
	}
	strip := ui.Rect{X: scale.x(0) - pnStripAlone/2, Y: box.Y, W: pnStripAlone, H: 100}
	if drawn := scaleDays(pnStripFrame(strip, 0, 1), 1, 100); drawn.x(0) != scale.x(0) || drawn.box.Y != box.Y || drawn.box.H != box.H {
		t.Fatal(drawn, scale)
	}
	for _, hour := range []timeRange{hourSpanOf(-4, 9, 10), hourSpanOf(0, 16, 24)} {
		v := charted(&Screen{Select: Selection{timeRange: hour}, Now: overviewNow, From: hour.at(overviewNow).from, Until: hour.at(overviewNow).until, Days: overviewDays()})
		if len(v.Usage) != 1 || (v.Line.open == 0) != hour.running() {
			t.Fatal(v.Line)
		}
		v.Usage[0].Total, v.Usage[0].Tools[toolClaude] = 5e6, 5e6
		p := openOverview(t, v)
		p.Advance(3 * time.Second)
		name := v.about("每小时用量，最高 " + v.Line.name(0) + " 5.0M")
		chart, ok := p.Find(name)
		if !ok {
			t.Fatal("no chart", name, p.Texts())
		}
		scale := scaleDays(chart, 1, pnPlotTall)
		img, y := p.Image(), int(scale.box.Y) // the hour is as high as the chart
		var ink []int
		for x := int(scale.box.X); x < int(scale.box.X+scale.box.W); x++ {
			if img.RGBAAt(x, y) != img.RGBAAt(int(chart.X)+60, y+60) {
				ink = append(ink, x)
			}
		}
		if middle := int(scale.x(0)); len(ink) == 0 || ink[0] < middle-5 || ink[len(ink)-1] > middle+5 || ink[0]+ink[len(ink)-1] < 2*middle-3 || ink[0]+ink[len(ink)-1] > 2*middle+3 {
			t.Error(name, "is not in the middle, at", middle, ink)
		}
		if err := p.Hover(name); err != nil {
			t.Fatal(err)
		}
		p.Advance(time.Second)
		checkTipAside(t, p.Tester, v.Line.head(0), chart, scale.x(0))
	}
}

// checkTipAside finds the tip of the only hour of a chart, on the chart and
// clear of the hour itself.
func checkTipAside(t *testing.T, tt *ui.Tester, head string, chart ui.Rect, middle float32) {
	t.Helper()
	for _, a := range tt.AccessAll() {
		if a.Name != head {
			continue
		}
		if a.Bounds.X < middle+pnStripAlone/2 || a.Bounds.X+a.Bounds.W > chart.X+chart.W || a.Bounds.Y < chart.Y {
			t.Errorf("the tip of %s is at %v, the hour at %.0f of %v", head, a.Bounds, middle, chart)
		}
		return
	}
	t.Error("the hour says nothing", tt.Texts())
}

func TestTheTipOfAnHourAloneStaysOnTheChart(t *testing.T) {
	hour := hourSpanOf(0, 9, 10)
	for _, width := range []float32{leastWidth, WindowWidth} {
		for _, view := range []string{"", viewSpeed} {
			v := modelsOver(Selection{Page: "models", View: view, timeRange: hour}, hour.at(overviewNow).from.Add(15*time.Minute))
			tt := ui.NewTesterWith(func() { panel(v, func(Selection) {}, func(string) {}) }, width, MinHeight, ui.TesterOptions{Now: overviewNow})
			t.Cleanup(tt.Close)
			settle(t, tt)
			i := slices.IndexFunc(tt.Texts(), func(text string) bool { return strings.HasPrefix(text, "12/22 09:00–10:00 每小时") })
			if i < 0 {
				t.Fatal("no chart", tt.Texts())
			}
			chart, _ := tt.Find(tt.Texts()[i])
			middle := scaleDays(chart, 1, pnModelPlot).x(0)
			tt.MoveTo(ui.Point{X: middle + 20, Y: chart.Y + 60})
			tt.Advance(time.Second)
			checkTipAside(t, tt, "09:00–10:00", chart, middle)
		}
	}
}

// What moves is known by when it was, so an hour never becomes a day.
func TestHoursAndDaysMoveApart(t *testing.T) {
	seen := map[string]timeline{}
	add := func(line timeline) {
		for i, key := range line.keys("use") {
			one := timeline{hourly: line.hourly, starts: line.starts[i : i+1]}
			if was, ok := seen[key]; ok && (was.hourly != one.hourly || !was.starts[0].Equal(one.starts[0])) {
				t.Error("two have the key", key)
			}
			seen[key] = one
		}
	}
	add(newTimeline(timelineSpec{at: timeRange{}.at(rangeNow), hourly: true, running: true, todayChart: true, now: rangeNow}))
	add(newTimeline(timelineSpec{at: lastDays(7).at(rangeNow), running: true, now: rangeNow}))
	add(newTimeline(timelineSpec{at: timeRange{Period: periodYesterday}.at(rangeNow), hourly: true, now: rangeNow}))
	if len(seen) != 24+7+17 { // the last seven hours of yesterday are on both charts
		t.Error(len(seen))
	}
}

// ---- with the sample logs ----

func TestEveryChartAddsUpToItsFigures(t *testing.T) {
	db := sampleIndex(t)
	day := index.Midnight(pictureTime)
	at := func(back, hour, minute int) time.Time {
		return day.AddDate(0, 0, -back).Add(time.Duration(hour)*time.Hour + time.Duration(minute)*time.Minute)
	}
	speeds := 0
	for name, r := range map[string]timeRange{
		"today": {}, "yesterday": {Period: periodYesterday}, "five hours": lastSeconds(5 * secondsPerHour), "24 hours": lastSeconds(secondsPerDay),
		"7d": lastDays(7), "30d": lastDays(30), "cycle": {Period: periodMonth}, "last cycle": {Period: periodMonth, Back: 1},
		"hours": span{at(1, 11, 40), at(1, 14, 20)}.custom(pictureTime), "days": span{at(9, 13, 7), at(3, 11, 2)}.custom(pictureTime),
	} {
		for _, sub := range []Subs{"", "claude"} {
			v := samplePage(t, db, Selection{Subscription: sub, timeRange: r})
			var chart int64
			for _, p := range v.Usage[v.Line.litFrom:] {
				chart += p.Total
			}
			if chart != v.Total.Token || chart == 0 || len(v.Usage) != len(v.Line.starts) {
				t.Errorf("%s of %q: the chart has %d of %d", name, sub, chart, v.Total.Token)
			}
		}
		v := samplePage(t, db, Selection{Page: "models", View: viewSpeed, timeRange: r})
		var chart, table int64
		for _, d := range v.ModelDays[v.Line.litFrom:] {
			chart += d.Total
		}
		for _, m := range v.Models {
			table += m.Total
		}
		if chart != v.Total.Token || table != chart || chart == 0 {
			t.Errorf("%s of the models: the chart has %d and the table %d of %d", name, chart, table, v.Total.Token)
		}
		if !v.Line.hourly {
			continue
		}
		speeds += speedsMatchTheirRows(t, name, v)
	}
	if speeds == 0 {
		t.Error("no model had hours to compare")
	}
	todayAddsUpAtAnyHour(t, db)
	givenEndsStayAsTheyAre(t, db)
}

// speedsMatchTheirRows compares the lit hours of each line with its row, and
// counts the rows that had some.
func speedsMatchTheirRows(t *testing.T, name string, v *Screen) (rows int) {
	t.Helper()
	points := speedDays(v)
	for _, m := range v.Models {
		hours := slices.DeleteFunc(points[m.Model], func(p dayPoint) bool { return p.day < v.Line.litFrom })
		if m.Writing == nil || m.Writing.Hourly == nil {
			if len(hours) > 0 {
				t.Error(name, m.Model, "has hours that its row leaves out")
			}
			continue
		}
		rows++
		fastest := func(a, b dayPoint) int { return int(1e6 * (a.value - b.value)) }
		h := m.Writing.Hourly
		if len(hours) != h.Hours || slices.MinFunc(hours, fastest).value != h.Min || slices.MaxFunc(hours, fastest).value != h.Max || hours[len(hours)-1].value != h.Latest {
			t.Errorf("%s, %s: %v beside %+v", name, m.Model, hours, h)
		}
	}
	return rows
}

// A refresh does not draw the lines anew. Another range does, also from hours
// to days.
func TestLinesAreDrawnOnceForARange(t *testing.T) {
	db := sampleIndex(t)
	hours := Selection{Page: "models", View: viewSpeed, timeRange: lastSeconds(secondsPerDay)}
	days := hours
	days.timeRange = lastDays(7)
	w := openPage(t, samplePageAt(t, db, hours, pictureTime.Add(-2*time.Hour)))
	drawn := func() bool { return pnMoves.at["lines"].from == pnMoves.at["lines"].to }
	if !drawn() {
		t.Fatal("the lines do not come to an end")
	}
	for _, c := range []struct {
		sel   Selection
		ago   time.Duration
		again bool
	}{{hours, 90 * time.Minute, false}, {hours, 0, false}, {days, 0, true}, {days, 0, false}, {hours, 0, true}} {
		w.view.Set(samplePageAt(t, db, c.sel, pictureTime.Add(-c.ago)))
		w.Frame()
		w.Frame()
		if drawn() == c.again {
			t.Error(c.sel.timeRange, c.ago, "ago: the lines are drawn anew is", !drawn())
		}
		settle(t, w.Tester)
	}
}

// An hour of yesterday leads there as well as one of today.
func TestTheModelsLeadIntoAnHour(t *testing.T) {
	stillLogo(t)
	db := sampleIndex(t)
	for _, view := range []string{"", viewSpeed} {
		newTime(t)
		sel := Selection{Page: "models", View: view}
		v := samplePage(t, db, sel)
		var went []Selection
		tt := ui.NewTesterWith(func() { panel(v, func(sel Selection) { went = append(went, sel) }, func(string) {}) }, WindowWidth, WindowHeight, ui.TesterOptions{Now: pictureTime})
		t.Cleanup(tt.Close)
		settle(t, tt)
		i := slices.IndexFunc(tt.Texts(), func(text string) bool { return strings.HasPrefix(text, "近 24 小时每小时") })
		if i < 0 {
			t.Fatal("no chart of hours", tt.Texts())
		}
		chart, _ := tt.Find(tt.Texts()[i])
		at := func(hour int) ui.Point {
			return ui.Point{X: scaleDays(chart, 24, pnModelPlot).x(float32(hour)), Y: chart.Y + 30}
		}
		lit := v.Line.litFrom
		tt.Drag(at(lit), at(23))
		tt.Drag(at(23), at(lit))
		if lit != 7 || len(went) > 0 {
			t.Fatal("all of today leads to", went)
		}
		tt.ClickAt(at(lit + 13))
		sel.timeRange = hourSpanOf(0, 13, 14)
		if len(went) != 1 || went[0] != sel {
			t.Fatal("13:00 leads to", went)
		}
		dim := slices.IndexFunc(v.ModelDays[:lit], func(d modelDay) bool { return d.Total > 0 })
		if view == viewSpeed {
			dim = lit
			for _, line := range speedLines(v, "") {
				dim = min(dim, line.points[0].day)
			}
		}
		if dim < 0 || dim >= lit {
			t.Fatal("the sample has nothing late on the day before")
		}
		tt.Advance(pnTurnPause)
		tt.ClickAt(at(dim))
		sel.timeRange = hourSpanOf(-1, 17+dim, 18+dim)
		if len(went) != 2 || went[1] != sel {
			t.Fatal("an hour of yesterday leads to", went)
		}
	}
}

// In Jordan the clock went back to midnight, so the day has that hour twice.
func TestADayWithTwoMidnights(t *testing.T) {
	inZone(t, "Asia/Amman")
	first := time.Date(2021, 10, 28, 21, 0, 0, 0, time.UTC)
	now := time.Date(2021, 10, 29, 10, 30, 0, 0, time.Local)
	at := timeRange{}.at(now)
	line := newTimeline(timelineSpec{at: at, hourly: true, running: true, todayChart: true, now: now})
	if !at.from.Equal(first) || len(line.starts) != 24 || line.open != 23 || line.litFrom != 12 || !line.starts[12].Equal(first) {
		t.Fatal(at, len(line.starts), line.litFrom, line.open)
	}
	for i := range 2 {
		cut, ok := line.cut(stretch{12 + i, 13 + i}, now)
		if got := cut.at(now); !ok || !got.from.Equal(first.Add(time.Duration(i)*time.Hour)) || got.until.Sub(got.from) != time.Hour {
			t.Error("hour", i, "leads to", got, ok)
		}
	}
	week := newTimeline(timelineSpec{at: lastDays(7).at(now), running: true, now: now})
	if len(week.starts) != 7 || week.find(first) != 6 || week.find(first.Add(-time.Nanosecond)) != 5 {
		t.Error(week.starts)
	}
}
