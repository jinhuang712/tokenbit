package pages

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/tokenbit/src/index"
)

// quarter is the usage of a quarter hour of a client. The input is only that
// which tells what came from the cache.
func quarter(at time.Time, client string, count, total, cached, input int64) index.Group {
	g := index.Group{Client: client, Last: at.UTC()}
	g.Count, g.Total, g.Output, g.Cached, g.Denominator = count, total, total/10, cached, input
	return g
}

// hoursScreen is a subscription over the last days up to now, with sums that
// are those of its groups.
func hoursScreen(days int, now time.Time, groups []index.Group) *Screen {
	v := &Screen{Select: Selection{Subscription: "claude"}, Now: now, From: index.MidnightAfter(now, 1-days), Until: now}
	if days > 1 {
		v.Select.timeRange = lastDays(days)
	}
	var rows []index.ModelRow
	for _, d := range planDays(v.covered(), groups) {
		rows = append(rows, index.ModelRow{Summary: d.sum})
	}
	v.Total = asStats(sumModels(rows))
	return v
}

// clockAt is a time of the day that lies so many days back.
func clockAt(back, hour, minute int) time.Time {
	return index.MidnightAfter(overviewNow, -back).Add(time.Duration(hour)*time.Hour + time.Duration(minute)*time.Minute)
}

// threeDays has a cache that hits 90% of a large hour and none of a small one.
func threeDays() []index.Group {
	return []index.Group{
		quarter(clockAt(2, 0, 0), "claude", 1, 1000, 0, 0),
		quarter(clockAt(1, 9, 0), "claude", 4, 6e6, 900, 1000), quarter(clockAt(1, 9, 45), "opencode", 3, 2e6, 0, 0),
		quarter(clockAt(1, 23, 45), "claude", 2, 5e5, 0, 200),
		quarter(clockAt(0, 0, 0), "claude", 1, 3e5, 50, 100), quarter(clockAt(0, 16, 0), "claude", 1, 0, 0, 0),
	}
}

func TestADayAddsUpItsHours(t *testing.T) {
	v := hoursScreen(3, overviewNow, threeDays())
	days := planDays(v.covered(), threeDays())
	if len(days) != 3 || !pnSameDay(days[0].at, overviewNow) || !days[2].at.Equal(v.From) {
		t.Fatal("the days do not go from today back to the first", len(days))
	}
	day := days[1]
	if nine := day.hours[9].sum; nine.Total != 8e6 || nine.Count != 7 || nine.Output != 8e5 || pnFrac(nine.CacheHit) != "90.0%" {
		t.Errorf("nine o'clock is %+v", nine)
	}
	// 900 of 1200, and not the middle of 90% and 0%.
	if day.sum.Total != 8.5e6 || day.sum.Count != 9 || pnFrac(day.sum.CacheHit) != "75.0%" {
		t.Errorf("the day is %+v", day.sum)
	}
	if none := day.hours[10]; none.at.IsZero() || none.sum.Count != 0 {
		t.Error("an hour without a record is not there to be read", none)
	}
	if first := days[2].sum; first.CacheHit != nil {
		t.Error("nothing comparable has a share of", *first.CacheHit)
	}
	today := days[0]
	if now, next := today.hours[16], today.hours[17]; now.at.IsZero() || now.sum.Count != 1 || !next.at.IsZero() {
		t.Error("today does not end with the hour that runs", now, next)
	}
}

// What the index reads of yesterday for the chart of today is not in the table.
func TestTheHoursKeepToTheRange(t *testing.T) {
	v := hoursScreen(1, overviewNow, threeDays())
	if days := planDays(v.covered(), threeDays()); len(days) != 1 || days[0].sum.Total != 3e5 || days[0].sum.Count != 2 {
		t.Error("today has", days[0].sum)
	}
	// A range may begin and end within a quarter hour, whose usage was cut there.
	part := span{clockAt(1, 9, 50), clockAt(1, 23, 50)}
	days := planDays(part, threeDays())
	if len(days) != 1 || days[0].sum.Total != 2.5e6 {
		t.Fatal("a part of a day has", days)
	}
	if hours := days[0].hours; !hours[8].at.IsZero() || hours[9].at.IsZero() || hours[23].at.IsZero() {
		t.Error("the range reaches", hours)
	}
	whole := planDays(span{clockAt(1, 0, 0), clockAt(0, 0, 0)}, threeDays())
	if len(whole) != 1 || whole[0].sum.Total != 8.5e6 {
		t.Error("yesterday has", whole)
	}
}

func TestTheHoursFollowTheClock(t *testing.T) {
	for _, c := range []struct {
		name, zone   string
		year         int
		month        time.Month
		day, skipped int
		hours        int // that the day lasts
		most         int // the hour that comes twice, or -1
	}{
		{"a day of 23 hours", "America/New_York", 2026, 3, 8, 2, 23, -1},
		{"a day of 25 hours", "America/New_York", 2026, 11, 1, -1, 25, 1},
		{"a day that begins at one", "America/Santiago", 2026, 9, 6, 0, 23, -1},
		{"a day with two midnights", "Asia/Amman", 2021, 10, 29, -1, 25, 0},
		{"half an hour off", "Asia/Kolkata", 2026, 12, 21, -1, 24, -1},
	} {
		t.Run(c.name, func(t *testing.T) {
			inZone(t, c.zone)
			start := index.Midnight(time.Date(c.year, c.month, c.day, 12, 0, 0, 0, time.Local))
			at := span{start, index.MidnightAfter(start, 1)}
			var groups []index.Group
			for i := range 4 * c.hours {
				groups = append(groups, quarter(start.Add(time.Duration(i)*usageBucket), "claude", 1, 100, 0, 0))
			}
			days := planDays(at, groups)
			if len(days) != 1 || days[0].sum.Count != int64(4*c.hours) {
				t.Fatal("the day lost usage", days)
			}
			for i, h := range days[0].hours {
				want := int64(4)
				switch i {
				case c.skipped:
					want = 0
				case c.most:
					want = 8
				}
				if h.sum.Count != want || h.at.IsZero() != (i == c.skipped) {
					t.Errorf("%d o'clock has %d at %v, want %d", i, h.sum.Count, h.at, want)
				}
			}
		})
	}
}

func TestTheShadeOfAnHour(t *testing.T) {
	p := newPlanHours(hoursScreen(3, overviewNow, threeDays()), threeDays())
	today, yesterday := p.days[0], p.days[1]
	if got := p.shade(yesterday.hours[9]); got != subscriptionTone("claude") {
		t.Error("the hour with the most use is", got)
	}
	if got := p.shade(yesterday.hours[10]); got != pnOff {
		t.Error("an hour without a record is", got)
	}
	if got := p.shade(today.hours[16]); got != p.level(0) || got == pnOff {
		t.Error("requests without tokens look like no record:", got)
	}
	if got := p.shade(today.hours[17]); got == pnOff || got == p.level(0) {
		t.Error("an hour ahead looks like one that is over:", got)
	}
}

type hoursPage struct {
	*ui.Tester
	view   *ui.Signal[*Screen]
	groups []index.Group
}

// openHours has the table alone on the page of a subscription.
func openHours(t *testing.T, v *Screen, groups []index.Group) *hoursPage {
	t.Helper()
	stillLogo(t)
	w := &hoursPage{view: ui.NewSignal(v), groups: groups}
	w.Tester = ui.NewTesterWith(func() {
		ui.Dynamic(func() {
			v := w.view.Get()
			pnInit()
			pnScroll.page = v.Select
			pnReader.show(v.Select)
			pnMoves.turn("hours")
			pnStanding.next(ui.Themed(pnTheme())).Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
				ui.Row().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(pnBase)).Children(func() {
					ui.Box().Style(s.Width(pnSideWidth), s.Shrink(0))
					pnPage("overview", func() {}, func() {
						pnPlanHours(v, w.groups)
						ui.Box().Style(s.Height(1)).Focusable() // where the keyboard goes on to
					})
				})
			})
		})
	}, leastWidth, MinHeight, ui.TesterOptions{Now: v.Now})
	t.Cleanup(func() {
		w.Close()
		heatDay.Set(time.Time{})
	})
	settle(t, w.Tester)
	return w
}

// row has the texts of a day from left to right.
func (w *hoursPage) row(t *testing.T, name string) string {
	t.Helper()
	box, ok := w.Find(name)
	if !ok {
		t.Fatal("no day", name, w.Texts())
	}
	var texts []ui.AccessInfo
	for _, a := range w.AccessAll() {
		if mid := a.Bounds.Y + a.Bounds.H/2; a.Role == ui.RoleText && mid > box.Y && mid < box.Y+box.H {
			texts = append(texts, a)
		}
	}
	slices.SortFunc(texts, func(a, b ui.AccessInfo) int { return int(a.Bounds.X - b.Bounds.X) })
	var said []string
	for _, a := range texts {
		said = append(said, a.Name)
	}
	return strings.Join(said, " ")
}

func (w *hoursPage) over(t *testing.T, name string, hour int) {
	t.Helper()
	box, ok := w.Find(name)
	if !ok {
		t.Fatal("no day", name)
	}
	left := box.X + pnRowBleed + pnHoursDate
	pitch := hourPitch(box.W - 2*pnRowBleed - pnHoursDate - float32(len(planHourColumns))*pnHoursColumn)
	w.MoveTo(ui.Point{X: left + (float32(hour)+.4)*pitch, Y: box.Y + box.H/2})
	w.Advance(time.Second)
}

func (w *hoursPage) shows(t *testing.T, name, want string) {
	t.Helper()
	if got := w.row(t, name); got != want {
		t.Errorf("%s shows %q, want %q", name, got, want)
	}
}

const (
	hoursToday     = "今天"
	hoursYesterday = "12/21  周一"
	hoursFirst     = "12/20  周日"

	sumsToday     = "今天 300.0K 2 30.0K 50.0%"
	sumsYesterday = "12/21 周一 8.5M 9 850.0K 75.0%"
)

func TestThePointerReadsAnHour(t *testing.T) {
	w := openHours(t, hoursScreen(3, overviewNow, threeDays()), threeDays())
	for _, text := range []string{"日期", "Token", "请求数", "输出", "缓存命中", "8.8M", "12", "880.1K", "73.1%", "少", "多", "没有记录"} {
		if !w.HasExactText(text) {
			t.Errorf("no %q in %q", text, w.Texts())
		}
	}
	w.shows(t, hoursToday, sumsToday)
	w.shows(t, hoursYesterday, sumsYesterday)
	w.shows(t, hoursFirst, "12/20 周日 1,000 1 100 —")
	texts := len(w.Texts())
	w.over(t, hoursYesterday, 9)
	w.shows(t, hoursYesterday, "12/21 09:00 8.0M 7 800.0K 90.0%")
	w.shows(t, hoursToday, sumsToday)
	if n := len(w.Texts()); n != texts {
		t.Error("something floats over the table", w.Texts())
	}
	w.over(t, hoursYesterday, 10)
	w.shows(t, hoursYesterday, "12/21 10:00 — — — —")
	w.over(t, hoursToday, 0)
	w.shows(t, hoursToday, "今天 00:00 300.0K 1 30.0K 50.0%")
	w.shows(t, hoursYesterday, sumsYesterday)
	w.over(t, hoursToday, 20) // which is still ahead
	w.shows(t, hoursToday, sumsToday)
	w.over(t, hoursYesterday, 23)
	w.shows(t, hoursYesterday, "12/21 23:00 500.0K 2 50.0K 0.0%")
	w.MoveTo(ui.Point{X: 400, Y: MinHeight - 20})
	w.Advance(time.Second)
	w.shows(t, hoursYesterday, sumsYesterday)
	stands(t, w.Tester)
}

// New figures come every few seconds, and make every row anew.
func TestAnHourStaysReadWhenNewFiguresCome(t *testing.T) {
	w := openHours(t, hoursScreen(3, overviewNow, threeDays()), threeDays())
	come := func() {
		w.groups = append(w.groups, quarter(clockAt(1, 9, 15), "claude", 1, 1e6, 0, 0))
		w.view.Set(hoursScreen(3, overviewNow, w.groups))
		w.Advance(time.Second)
	}
	w.over(t, hoursYesterday, 9)
	come()
	w.shows(t, hoursYesterday, "12/21 09:00 9.0M 8 900.0K 90.0%")
	w.MoveTo(ui.Point{X: 400, Y: MinHeight - 20})
	for _, key := range append([]ui.Key{ui.KeyTab, ui.KeyDown}, slices.Repeat([]ui.Key{ui.KeyLeft}, 16-9)...) {
		w.Key(0, key)
	}
	come()
	w.shows(t, hoursYesterday, "12/21 09:00 10.0M 9 1.0M 90.0%")
	w.Key(0, ui.KeyRight)
	w.shows(t, hoursYesterday, "12/21 10:00 — — — —")
}

func TestTheKeyboardReadsAnHour(t *testing.T) {
	w := openHours(t, hoursScreen(3, overviewNow, threeDays()), threeDays())
	press := func(name, want string, keys ...ui.Key) {
		t.Helper()
		for _, key := range keys {
			w.Key(0, key)
		}
		w.Frame()
		w.shows(t, name, want)
	}
	press(hoursToday, "今天 16:00 0 1 0 —", ui.KeyTab)
	press(hoursToday, "今天 16:00 0 1 0 —", ui.KeyRight) // nothing is read ahead of now
	press(hoursToday, "今天 15:00 — — — —", ui.KeyLeft)
	press(hoursYesterday, "12/21 15:00 — — — —", ui.KeyDown)
	w.shows(t, hoursToday, sumsToday)
	press(hoursYesterday, "12/21 23:00 500.0K 2 50.0K 0.0%", slices.Repeat([]ui.Key{ui.KeyRight}, 12)...)
	if a, ok := w.AccessNamed(hoursYesterday); !ok || a.Value != "23:00  Token 500.0K  请求数 2  输出 50.0K  缓存命中 0.0%" {
		t.Errorf("a reader hears %q", a.Value)
	}
	press(hoursToday, "今天 16:00 0 1 0 —", ui.KeyUp)
	w.shows(t, hoursYesterday, sumsYesterday)
	press(hoursToday, sumsToday, ui.KeyTab) // the table is one stop
}

// The longest range at the least width, in both languages.
func TestAMonthOfHoursFits(t *testing.T) {
	var groups []index.Group
	for back := range 31 {
		for hour := range hoursPerDay {
			if at := clockAt(back, hour, 30); at.Before(overviewNow) && (back+hour)%5 > 0 {
				groups = append(groups, quarter(at, "claude", 12_345, int64(hour+1)*98_765_432, 998, 999))
			}
		}
	}
	defer inEnglish.Store(inEnglish.Load())
	for _, en := range []bool{false, true} {
		inEnglish.Store(en)
		w := openHours(t, hoursScreen(31, overviewNow, groups), groups)
		checkTexts(t, fmt.Sprint("a month of hours, in English ", en), w.Tester, ui.TitleBar{})
		rows := 0
		for _, a := range w.AccessAll() {
			if en && (chinese(a.Name) || chinese(a.Value) || chinese(a.Description)) {
				t.Errorf("shows %q %q %q", a.Name, a.Value, a.Description)
			}
			if strings.HasPrefix(a.Value, "Token") {
				rows++
			}
		}
		if rows != 31 {
			t.Error("the table has", rows, "days")
		}
		w.Key(0, ui.KeyTab)
		w.Key(0, ui.KeyUp) // round to the first day
		w.Advance(time.Second)
		last := joinWords("11/22", "周日")
		if en {
			last = joinWords("Nov 22", "Sun")
		}
		if box, ok := w.Find(last); !ok || box.Y+box.H > MinHeight {
			t.Error("the page does not follow the keyboard to", last, box)
		}
	}
}
