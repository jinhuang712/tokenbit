package pages

import (
	"image"
	"image/color"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/tokenbit/src/index"
)

// The chart of today: the last 24 hours, with those of yesterday dim.

// earlyNow is early in a day, so most of its chart is of the day before.
var earlyNow = time.Date(2026, 12, 28, 2, 31, 0, 0, time.Local)

const litAtEarly = 21 // the first hour of today on the chart at earlyNow

// use is what a model used at a time.
type use struct {
	at    time.Time
	model string
	total int64
}

// earlyUse is a quiet night after a busy evening. The first of it is too old
// for the chart.
func earlyUse() []use {
	day := index.Midnight(earlyNow)
	at := func(hours int) time.Time { return day.Add(time.Duration(hours)*time.Hour + 15*time.Minute) }
	const gpt = "gpt-6.3-astra"
	return []use{
		{at(-22), gpt, 64e6}, {at(-14), "claude-opus-5-5", 2e6}, {at(-3), gpt, 8e6}, {at(-2), gpt, 8e6}, {at(-1), gpt, 8e6},
		{at(0), gpt, 3e6}, {at(1), gpt, 4e6}, {at(2), gpt, 1e6},
	}
}

// pageAt is a page as the index answers it: the figures are of the range, and
// the charts of today go back into yesterday.
func pageAt(sel Selection, now time.Time, used []use) *Screen {
	at := sel.at(now)
	r := index.Report{Filter: index.Filter{From: &at.from, Until: &at.until}, Hourly: inHours(at)}
	first := at.from
	if r.Hourly && sel.todayChart() {
		first = index.ChartStart(at.from, now)
	}
	for _, u := range used {
		if u.at.Before(first) || !u.at.Before(at.until) {
			continue
		}
		client := map[bool]string{false: "codex", true: "claude"}[strings.HasPrefix(u.model, "claude")]
		r.Usage = append(r.Usage, index.Group{Client: client, Last: u.at, Total: u.total})
		r.ModelDays = append(r.ModelDays, index.Group{Model: u.model, Last: u.at, Total: u.total})
		r.SpeedDays = append(r.SpeedDays, index.SpeedDay{Model: u.model, At: index.HourStart(u.at), Replies: 20, TPS: 90})
		if u.at.Before(at.from) {
			continue
		}
		r.Totals.Total, r.Totals.Count = r.Totals.Total+u.total, r.Totals.Count+1
		i := slices.IndexFunc(r.Models, func(m index.ModelRow) bool { return m.Model == u.model })
		if i < 0 {
			i = len(r.Models)
			r.Models = append(r.Models, index.ModelRow{Model: u.model, Output: 10_000, Writing: &index.WritingSpeed{Replies: 20, Tokens: 9000, Millis: 100_000, TPS: 90, Share: .9}})
		}
		r.Models[i].Total, r.Models[i].Count = r.Models[i].Total+u.total, r.Models[i].Count+1
	}
	return NewScreen(sel, r, now)
}

// dayPage is a window whose pages answer from the same use.
type dayPage struct {
	*ui.Tester
	view *ui.Signal[*Screen]
	went []Selection
}

func openDay(t *testing.T, sel Selection, now time.Time, used []use) *dayPage {
	t.Helper()
	return openDayOver(t, WindowWidth, sel, now, used)
}

func openDayOver(t *testing.T, width float32, sel Selection, now time.Time, used []use) *dayPage {
	t.Helper()
	stillLogo(t)
	newTime(t)
	pnModelState.picked.Set(nil)
	pnModelState.open.Set(false)
	w := &dayPage{view: ui.NewSignal(pageAt(sel, now, used))}
	nav := func(sel Selection) {
		w.went = append(w.went, sel)
		w.view.Set(pageAt(sel, now, used))
	}
	w.Tester = ui.NewTesterWith(func() {
		ui.Dynamic(func() { panel(w.view.Get(), nav, func(string) {}) })
	}, width, WindowHeight, ui.TesterOptions{Now: now})
	t.Cleanup(w.Close)
	settle(t, w.Tester)
	return w
}

// chart is the chart of hours in the window, with its scale and its name.
func (w *dayPage) chart(t *testing.T) (dayScale, string) {
	t.Helper()
	v := w.view.Peek()
	height, kind := float32(pnPlotTall), "每小时用量"
	switch {
	case v.Select.View == viewSpeed:
		height, kind = pnModelPlot, "每小时速度"
	case v.Select.Page == "models":
		height = pnModelPlot
	case v.Select.Subscription != "":
		height = pnPlotHeight
	}
	for _, a := range w.AccessAll() {
		if a.Name != kind && strings.Contains(a.Name, kind) {
			box, _ := w.Find(a.Name)
			return scaleDays(box, len(v.Line.starts), height), a.Name
		}
	}
	t.Fatal("no chart", w.Texts())
	return dayScale{}, ""
}

func (w *dayPage) at(t *testing.T, hour int) ui.Point {
	t.Helper()
	scale, _ := w.chart(t)
	return ui.Point{X: scale.x(float32(hour)), Y: scale.box.Y + 20}
}

func (w *dayPage) picks(t *testing.T, from, to int) timeRange {
	t.Helper()
	w.Advance(pnTurnPause)
	if from == to {
		w.ClickAt(w.at(t, from))
	} else {
		w.Drag(w.at(t, from), w.at(t, to))
	}
	settle(t, w.Tester)
	return w.view.Peek().Select.timeRange
}

func TestTodayEndsNowInEveryZone(t *testing.T) {
	for _, c := range []struct {
		name, zone       string
		year             int
		month            time.Month
		day, hour        int
		hours, lit       int
		firstDay, firstH int
	}{
		{"early", "America/New_York", 2026, 12, 28, 2, 24, 21, 27, 3},
		{"just after midnight", "America/New_York", 2026, 12, 28, 0, 24, 23, 27, 1},
		{"late", "America/New_York", 2026, 12, 28, 23, 24, 0, 28, 0},
		{"late on a day of 23 hours", "America/New_York", 2026, 3, 8, 23, 24, 1, 7, 23},
		{"late on a day of 25 hours", "America/New_York", 2026, 11, 1, 23, 25, 0, 1, 0},
		{"an hour before that", "America/New_York", 2026, 11, 1, 22, 24, 0, 1, 0},
		{"a day that begins at one", "America/Santiago", 2026, 9, 6, 2, 24, 22, 5, 2},
		{"a day with two midnights", "Asia/Amman", 2021, 10, 29, 2, 24, 20, 28, 4},
		{"half an hour off", "Asia/Kolkata", 2026, 12, 28, 2, 24, 21, 27, 3},
	} {
		t.Run(c.name, func(t *testing.T) {
			inZone(t, c.zone)
			for _, minute := range []int{0, 31} {
				now := time.Date(c.year, c.month, c.day, c.hour, minute, 0, 0, time.Local)
				line := newTimeline(timelineSpec{at: timeRange{}.at(now), hourly: true, running: true, todayChart: true, now: now})
				last := len(line.starts) - 1
				if len(line.starts) != c.hours || line.litFrom != c.lit || line.open != last {
					t.Fatalf("%v: %d hours, lit from %d, open %d", now, len(line.starts), line.litFrom, line.open)
				}
				if first := line.starts[0]; first.Day() != c.firstDay || first.Hour() != c.firstH || !line.at.from.Equal(first) {
					t.Error("the first hour is", first, line.at)
				}
				if !line.starts[line.litFrom].Equal(index.Midnight(now)) || !line.starts[last].Equal(index.HourStart(now)) {
					t.Error("today goes from", line.starts[line.litFrom], "to", line.starts[last])
				}
				checkDateOfToday(t, line, now)
				checkCutsOfToday(t, line, now)
			}
		})
	}
}

// checkDateOfToday finds the date of today under the chart, at its first hour.
func checkDateOfToday(t *testing.T, line timeline, now time.Time) {
	t.Helper()
	if line.litFrom == 0 {
		return
	}
	defer inEnglish.Store(inEnglish.Load())
	for _, english := range []bool{false, true} {
		inEnglish.Store(english)
		if !line.beginsDay(line.litFrom) || line.mark(line.litFrom) != now.Format(dayLayout()) {
			t.Error("today begins with", line.mark(line.litFrom))
		}
	}
	for _, width := range []float32{leastWidth - 268, 712, 1800} {
		if ticks := scaleDays(ui.Rect{W: width}, len(line.starts), 100).ticks(line); !slices.Contains(ticks, line.litFrom) {
			t.Errorf("over %.0f today has no date: %v", width, ticks)
		}
	}
}

// checkCutsOfToday goes into every hour of the chart, over midnight, and out to
// all of it.
func checkCutsOfToday(t *testing.T, line timeline, now time.Time) {
	t.Helper()
	all := len(line.starts)
	if r, ok := line.cut(stretch{line.litFrom, all}, now); ok {
		t.Error("today leads to", r)
	}
	for i := range all - 1 {
		r, ok := line.cut(stretch{i, i + 1}, now)
		if at := r.at(now); !ok || !at.from.Equal(line.starts[i]) || !at.until.Equal(line.starts[i+1]) {
			t.Error("hour", i, "leads to", at, ok)
		}
	}
	if line.litFrom == 0 {
		return
	}
	r, ok := line.cut(stretch{line.litFrom - 1, line.litFrom + 1}, now)
	if at := r.at(now); !ok || !at.from.Equal(line.starts[line.litFrom-1]) {
		t.Error("the hours around midnight lead to", at, ok)
	}
	r, ok = line.cut(stretch{0, all}, now)
	if at := r.at(now); !ok || !at.from.Equal(line.starts[0]) || !at.until.Equal(now) || !r.running() {
		t.Error("the whole chart leads to", at, ok)
	}
	wide := newTimeline(timelineSpec{at: r.at(now), hourly: true, running: true, now: now})
	if wide.litFrom != 0 || !wide.starts[0].Equal(line.starts[0]) {
		t.Error("the whole chart is dim up to", wide.litFrom, "from", wide.starts[0])
	}
}

// Where the clock changes by half an hour, today still begins with an hour, on
// that day and on the next one, whose chart reaches back over the change.
func TestTodayBeginsWithAnHourOnLordHoweIsland(t *testing.T) {
	inZone(t, "Australia/Lord_Howe")
	for _, day := range []time.Time{
		time.Date(2026, 10, 4, 0, 0, 0, 0, time.Local), time.Date(2026, 10, 5, 0, 0, 0, 0, time.Local),
		time.Date(2026, 4, 5, 0, 0, 0, 0, time.Local), time.Date(2026, 4, 6, 0, 0, 0, 0, time.Local),
	} {
		var used []use
		for at := day.Add(-26 * time.Hour); at.Before(day.Add(26 * time.Hour)); at = at.Add(15 * time.Minute) {
			used = append(used, use{at, "gpt-6.3-astra", int64(1 + len(used))})
		}
		for hour := range 24 {
			for _, minute := range []int{5, 40} {
				now := time.Date(day.Year(), day.Month(), day.Day(), hour, minute, 0, 0, time.Local)
				checkLitHours(t, pageAt(Selection{}, now, used), day)
			}
		}
	}
}

// checkLitHours has the lit hours begin at midnight and add up to the figures.
func checkLitHours(t *testing.T, v *Screen, midnight time.Time) {
	t.Helper()
	line := v.Line
	if !line.starts[line.litFrom].Equal(midnight) || line.open != len(line.starts)-1 || len(line.starts) < 23 || len(line.starts) > 25 {
		t.Errorf("%v: %d hours, lit from %v, open %d", v.Now, len(line.starts), line.starts[line.litFrom], line.open)
	}
	if first := index.ChartStart(midnight, v.Now); !line.starts[0].Equal(first) || !line.at.from.Equal(first) {
		t.Errorf("%v: the chart begins at %v, and the index reads from %v", v.Now, line.starts[0], first)
	}
	var lit int64
	for _, hour := range v.Usage[line.litFrom:] {
		lit += hour.Total
	}
	if lit != v.Total.Token || lit == 0 {
		t.Errorf("%v: the lit hours have %d of %d", v.Now, lit, v.Total.Token)
	}
}

// fixedRange and lastFive are ranges with ends of their own, at a time when they
// begin at midnight and end now, as today does.
func fixedRange(day time.Time) (r timeRange, now time.Time) {
	end := day.Add(16 * time.Hour)
	return timeRange{Period: periodCustom, From: day.Unix(), Until: end.Unix()}, end.Add(300 * time.Nanosecond)
}

func lastFive(day time.Time) (r timeRange, now time.Time) {
	return lastSeconds(5 * secondsPerHour), day.Add(5*time.Hour + 500*time.Millisecond)
}

// Only today goes back, and the first day of a billing cycle, which is the same.
func TestOnlyTodayGoesBack(t *testing.T) {
	first := time.Date(2026, 12, 1, 2, 31, 0, 0, time.Local)
	fixed, fixedNow := fixedRange(index.Midnight(earlyNow))
	five, fiveNow := lastFive(index.Midnight(earlyNow))
	for _, c := range []struct {
		r   timeRange
		now time.Time
		lit int
	}{
		{timeRange{}, earlyNow, litAtEarly}, {timeRange{Period: periodMonth}, first, litAtEarly},
		{timeRange{Period: periodYesterday}, earlyNow, 0}, {lastSeconds(5 * secondsPerHour), earlyNow, 0},
		{lastSeconds(secondsPerDay), earlyNow, 0}, {lastDays(7), earlyNow, 0}, {timeRange{Period: periodMonth}, earlyNow, 0},
		{fixed, fixedNow, 0}, {five, fiveNow, 0}, {timeRange{Period: periodCustom, From: index.Midnight(earlyNow).Unix()}, earlyNow, 0},
	} {
		v := pageAt(Selection{timeRange: c.r}, c.now, earlyUse())
		if v.Line.litFrom != c.lit || (v.plotName() == "近 24 小时") != (c.lit > 0) || v.chartName() == "近 24 小时" {
			t.Error(c.r, "is lit from", v.Line.litFrom, "and named", v.plotName(), v.chartName())
		}
	}
}

// The page says whether it shows today, so that neither the index nor the chart
// has to guess it from the times.
func TestARequestSaysThatItIsOfToday(t *testing.T) {
	fixed, _ := fixedRange(index.Midnight(earlyNow))
	for _, c := range []struct {
		r    timeRange
		want bool
	}{
		{timeRange{}, true}, {timeRange{Period: periodMonth}, true}, {lastDays(7), true},
		{timeRange{Period: periodMonth, Back: 1}, false}, {timeRange{Period: periodYesterday}, false},
		{fixed, false}, {lastSeconds(5 * secondsPerHour), false}, {timeRange{Period: periodCustom, From: index.Midnight(earlyNow).Unix()}, false},
	} {
		for _, page := range []string{"", "models"} {
			if q := Request(Selection{Page: page, timeRange: c.r}, earlyNow); q.TodayChart != c.want {
				t.Errorf("%q, %+v: the request says %v", page, c.r, q.TodayChart)
			}
		}
	}
}

// todayAddsUpAtAnyHour compares the lit hours with the figures beside them, for
// the logs of the sample.
func todayAddsUpAtAnyHour(t *testing.T, db *index.Store) {
	t.Helper()
	day := index.Midnight(pictureTime)
	var bright, dim int64
	for _, now := range []time.Time{day.Add(5 * time.Minute), day.Add(2*time.Hour + 31*time.Minute), day.Add(-29 * time.Minute), day.Add(11*time.Hour + 7*time.Minute), pictureTime} {
		for _, sub := range []Subs{"", "claude"} {
			v := samplePageAt(t, db, Selection{Subscription: sub}, now)
			var sum int64
			for i, hour := range v.Usage {
				if i < v.Line.litFrom {
					dim += hour.Total
				} else {
					sum += hour.Total
				}
			}
			if bright += sum; sum != v.Total.Token || !v.From.Equal(index.Midnight(now)) {
				t.Errorf("%v, %q: the lit hours have %d of %d", now, sub, sum, v.Total.Token)
			}
		}
		v, used := samplePageAt(t, db, Selection{Page: "models"}, now), map[string]int64{}
		for _, hour := range v.ModelDays[v.Line.litFrom:] {
			for model, n := range hour.By {
				used[model] += n
			}
		}
		for _, m := range v.Models {
			if used[m.Model] != m.Total {
				t.Errorf("%v: %s has %d in the lit hours, and %d in its row", now, m.Model, used[m.Model], m.Total)
			}
			delete(used, m.Model)
		}
		if len(used) > 0 {
			t.Error(now, "the table lacks", used)
		}
	}
	if bright == 0 || dim == 0 {
		t.Error("nothing was compared", bright, dim)
	}
}

// givenEndsStayAsTheyAre asks for ranges that end now and begin at midnight, but
// are not today. Neither the index nor the chart may add yesterday to them.
func givenEndsStayAsTheyAre(t *testing.T, db *index.Store) {
	t.Helper()
	day := index.Midnight(pictureTime)
	fixed, fixedNow := fixedRange(day)
	five, fiveNow := lastFive(day)
	for _, c := range []struct {
		r     timeRange
		now   time.Time
		hours int
	}{{fixed, fixedNow, 16}, {five, fiveNow, 6}} {
		for _, page := range []string{"", "models"} {
			v := samplePageAt(t, db, Selection{Page: page, timeRange: c.r}, c.now)
			var sum int64
			for _, hour := range v.Usage {
				sum += hour.Total
			}
			for _, hour := range v.ModelDays {
				sum += hour.Total
			}
			if !v.From.Equal(day) || !v.Line.starts[0].Equal(day) || len(v.Line.starts) != c.hours || v.Line.litFrom != 0 || sum != v.Total.Token {
				t.Errorf("%q, %v: %d hours from %v on, lit from %d, with %d of %d", page, c.r, len(v.Line.starts), v.Line.starts[0], v.Line.litFrom, sum, v.Total.Token)
			}
			today := samplePageAt(t, db, Selection{Page: page, timeRange: timeRange{}}, c.now)
			if today.Line.litFrom == 0 || !today.Line.starts[0].Before(day) {
				t.Errorf("%q at %v: today does not go back", page, c.now)
			}
		}
	}
}

func TestTheChartOfTodayLeadsIntoYesterdayAndBack(t *testing.T) {
	hour := func(from, until int) timeRange {
		day := index.Midnight(earlyNow)
		return span{day.Add(time.Duration(from-litAtEarly) * time.Hour), day.Add(time.Duration(until-litAtEarly) * time.Hour)}.custom(earlyNow)
	}
	for _, sel := range []Selection{{}, {Subscription: "chatgpt"}, {Page: "models"}, {Page: "models", View: viewSpeed}} {
		w := openDay(t, sel, earlyNow, earlyUse())
		if n := len(w.view.Peek().Line.starts); n != 24 {
			t.Fatal(sel, "has", n, "hours")
		}
		w.picks(t, litAtEarly, 23)
		w.picks(t, 23, litAtEarly)
		if len(w.went) != 0 {
			t.Fatal(sel, "today leads to", w.went)
		}
		for _, i := range []int{19, 22, 23} { // an hour of yesterday, one of today, and the open one
			want := hour(i, i+1)
			if got := w.picks(t, i, i); got != want {
				t.Fatal(sel, "hour", i, "leads to", got, want)
			}
			if i == 23 && want.Until != 0 {
				t.Fatal("the open hour does not go on", want)
			}
			if got := w.picks(t, 0, 0); i != 19 && sel.Page == "" && got != (timeRange{}) || w.view.Peek().Select != sel {
				t.Fatal(sel, "hour", i, "leads back to", got)
			}
		}
		if got := w.picks(t, 20, 21); got != hour(20, 22) {
			t.Fatal(sel, "the hours around midnight lead to", got)
		}
		w.view.Set(pageAt(sel, earlyNow, earlyUse()))
		settle(t, w.Tester)
		if got := w.picks(t, 0, 23); got.From != index.Midnight(earlyNow).Add(-litAtEarly*time.Hour).Unix() || got.Until != 0 || w.view.Peek().Line.litFrom != 0 {
			t.Fatal(sel, "the whole chart leads to", got)
		}
	}
}

// ---- how it looks ----

// inks counts the pixels of a colour in a part of a picture, give or take
// what a gradient rounds, and says where the first and the last column are.
func inks(img *image.RGBA, box ui.Rect, want color.RGBA) (n, first, last int) {
	const off = 2
	near := func(a, b uint8) bool { return max(a, b)-min(a, b) <= off }
	first = -1
	for x := int(box.X); x < int(box.X+box.W); x++ {
		for y := int(box.Y); y < int(box.Y+box.H); y++ {
			if c := img.RGBAAt(x, y); near(c.R, want.R) && near(c.G, want.G) && near(c.B, want.B) {
				if n++; first < 0 {
					first = x
				}
				last = x
			}
		}
	}
	return n, first, last
}

// solid counts the pixels of a colour that have it on every side. The soft edge
// of a block, one pixel wide, is of no colour that a system has to keep.
func solid(img *image.RGBA, box ui.Rect, want color.RGBA) (n int) {
	for x := int(box.X); x < int(box.X+box.W); x++ {
		for y := int(box.Y); y < int(box.Y+box.H); y++ {
			if all, _, _ := inks(img, ui.Rect{X: float32(x - 1), Y: float32(y - 1), W: 3, H: 3}, want); all == 9 {
				n++
			}
		}
	}
	return n
}

// strayInk is how many points in the colour of a block are one that should not
// be there. Windows draws the edges of letters in colours, and a few of those
// are the colour of a block, so there it takes a whole one.
func strayInk() int {
	if runtime.GOOS == "windows" {
		return pnBlock * pnBlock
	}
	return 1
}

// plotted is the part of the window where a chart is drawn, up to the legend.
func plotted(d dayScale) ui.Rect {
	const above = 12
	return ui.Rect{X: d.box.X, Y: d.box.Y - above, W: d.box.W + pnPlotRight, H: d.box.H + above}
}

func TestTheBlocksOfYesterdayAreDim(t *testing.T) {
	jade := pnTools[toolChatGPT]
	for _, sel := range []Selection{{}, {Subscription: "chatgpt"}, {Page: "models"}} {
		w := openDay(t, sel, earlyNow, earlyUse())
		scale, _ := w.chart(t)
		img, box, dawn := w.Image(), plotted(scale), int(scale.dawn(w.view.Peek().Line))
		for _, c := range []struct {
			name     string
			tone     s.Color
			dim, lit float32
			least    int
			aside    int // a block can reach over the line by half of itself
		}{{"blocks", jade, pnDimBlocks, pnUsageBlocks, 200, pnBlock/2 + 1}, {"line", pnLine, pnDimLine, 1, 10, 1}} {
			before := box
			if c.name == "line" { // the soft edge of a lit line can look like a dim one
				before.W = float32(dawn) - box.X
			}
			n, _, last := inks(img, before, blockTone(t, c.tone, c.dim))
			today := before
			today.X = float32(dawn + c.aside + 1)
			today.W = before.X + before.W - today.X
			if late := solid(img, today, blockTone(t, c.tone, c.dim)); n < c.least || late > 0 {
				t.Errorf("%+v: %d pixels of dim %s up to %d, and %d inside of blocks after today begins at %d", sel, n, c.name, last, late, dawn)
			}
			n, first, _ := inks(img, box, blockTone(t, c.tone, c.lit))
			if n < c.least || first < dawn-c.aside {
				t.Errorf("%+v: %d pixels of lit %s from %d on, today begins at %d", sel, n, c.name, first, dawn)
			}
		}
	}
}

// The highest hour of the chart is of yesterday, and the figure stands over the
// highest one of today.
func TestThePeakIsOfToday(t *testing.T) {
	w := openDay(t, Selection{}, earlyNow, earlyUse())
	scale, name := w.chart(t)
	if name != "近 24 小时每小时用量，今天最高 12/28 01:00 4.0M" {
		t.Error(name)
	}
	n, first, last := inks(w.Image(), plotted(scale), blockTone(t, pnInk, 1))
	if want := int(scale.x(22)); n == 0 || first > want || last < want || first < int(scale.x(20)) {
		t.Errorf("%d pixels of the figure from %d to %d, and 01:00 is at %d", n, first, last, want)
	}
}

// The chart in words tells of the hour that is marked, in both languages.
func TestThePeakInWordsIsTheOneThatIsMarked(t *testing.T) {
	defer inEnglish.Store(inEnglish.Load())
	inEnglish.Store(true)
	for _, c := range []struct {
		r    timeRange
		used []use
		want string
	}{
		{timeRange{}, earlyUse(), "Last 24 hours: hourly usage, highest today at Dec 28, 01:00 with 4.0M"},
		{timeRange{}, earlyUse()[:5], "Last 24 hours: hourly usage"},
		{lastSeconds(secondsPerDay), earlyUse(), "Last 24 hours: hourly usage, highest at Dec 27, 21:00 with 8.0M"},
	} {
		v := pageAt(Selection{timeRange: c.r}, earlyNow, c.used)
		if got := v.aboutPlot(dailyPlot{days: v.Usage, line: v.Line}.about()); got != c.want {
			t.Errorf("%q, want %q", got, c.want)
		}
	}
}

// The figure of today does not lie on a higher hour of yesterday beside it.
func TestThePeakKeepsOffAHigherHour(t *testing.T) {
	const width = 30
	left := func(at int, totals ...int64) (left float32, d dailyPlot) {
		for _, total := range totals {
			d.days = append(d.days, point{Total: total})
		}
		d.height = 100
		d = d.in(ui.Rect{W: 400})
		return d.peakLeft(at, width), d
	}
	if got, d := left(2, 1, 5, 7, 6, 1); got != d.x(2)-width/2 {
		t.Error("the highest has its figure at", got, "and not over its middle", d.x(2))
	}
	if got, d := left(2, 1, 9, 7, 6, 1); got != d.x(2)+pnPeakGap {
		t.Error("with a higher one before it the figure begins at", got, "beside", d.x(2))
	}
	if got, d := left(2, 1, 5, 7, 9, 1); got+width != d.x(2)-pnPeakGap {
		t.Error("with a higher one after it the figure ends at", got+width, "beside", d.x(2))
	}
	if got, d := left(4, 1, 5, 7, 9, 1); got+width != d.box.X+d.box.W+pnBlock {
		t.Error("the figure of the last one ends at", got+width, "of", d.box)
	}
}

// In the first hour of a day there is less room aside than a long figure needs,
// so that one ends at the edge of the chart, and hides the blocks of yesterday
// that it reaches over. It never stands over the middle of its hour.
func TestTheFigureBesideAHigherHourIsClear(t *testing.T) {
	const gpt, part, rows = "gpt-6.3-astra", .5324, 12 // of a million, and the height of the digits
	stem := pnBlock / 2
	if runtime.GOOS == "windows" {
		stem = 2 * pnBlock // the last letter is a K, and it draws the arms of that paler
	}
	day := index.Midnight(earlyNow)
	used := []use{{day.Add(-2 * time.Hour), gpt, 8e5}, {day.Add(-time.Hour), gpt, 8e5}, {day, gpt, part * 1e6}}
	for i := range 4 {
		now, width := day.Add([]time.Duration{40 * time.Minute, 100 * time.Minute}[i%2]), []float32{leastWidth, WindowWidth}[i/2]
		w := openDayOver(t, width, Selection{}, now, used)
		scale, _ := w.chart(t)
		line, img := w.view.Peek().Line, w.Image()
		hour, edge := scale.x(float32(line.litFrom)), scale.box.X+scale.box.W+pnBlock
		figure := ui.Rect{X: scale.box.X, Y: scale.box.Y + scale.box.H*(1-part) - pnPeakGap - rows, H: rows}
		figure.W = edge - figure.X
		n, first, last := inks(img, figure, blockTone(t, pnInk, 1))
		if n == 0 || last > int(edge) {
			t.Fatalf("%v over %.0f: %d pixels of the figure from %d to %d, and the chart ends at %.0f", now, width, n, first, last, edge)
		}
		if first <= int(hour) && last < int(edge)-stem {
			t.Errorf("%v over %.0f: the figure is from %d to %d, and its hour at %.0f", now, width, first, last, hour)
		}
		figure.X, figure.W = float32(first), float32(last-first)
		for _, alpha := range []float32{pnDimBlocks, pnUsageBlocks} {
			if n, at, _ := inks(img, figure, blockTone(t, pnTools[toolChatGPT], alpha)); n >= strayInk() {
				t.Errorf("%v over %.0f: %d pixels of blocks behind the figure from %d on", now, width, n, at)
			}
		}
	}
}

func TestYesterdayAloneIsAChartWithoutAPeak(t *testing.T) {
	now := index.Midnight(earlyNow).Add(5 * time.Minute)
	yesterday := earlyUse()[1:5]
	for _, sel := range []Selection{{}, {Page: "models"}} {
		w := openDay(t, sel, now, yesterday)
		if v := w.view.Peek(); v.Line.litFrom != 23 || v.Total.Token != 0 {
			t.Fatal(v.Line.litFrom, v.Total)
		}
		if sel.Page == "" && !w.HasText("—") {
			t.Error("the figures of today are not empty", w.Texts())
		}
		scale, name := w.chart(t)
		if name != "近 24 小时每小时用量" { // today has no highest hour to tell of
			t.Error(name)
		}
		img, box := w.Image(), plotted(scale)
		if n, _, _ := inks(img, box, blockTone(t, pnTools[toolChatGPT], pnDimBlocks)); n < 200 {
			t.Error(sel.Page, "yesterday is not there,", n)
		}
		for what, tone := range map[string]color.RGBA{"figure": blockTone(t, pnInk, 1), "dot": blockTone(t, pnBright, 1), "lit line": blockTone(t, pnLine, 1), "lit block": blockTone(t, pnTools[toolChatGPT], pnUsageBlocks)} {
			if n, first, _ := inks(img, box, tone); n > 0 {
				t.Errorf("%q has a %s at %d", sel.Page, what, first)
			}
		}
	}
	w := openDay(t, Selection{}, now, nil)
	known := *w.view.Peek()
	known.Found = found("claude") // or it would be a computer without any records
	w.view.Set(&known)
	settle(t, w.Tester)
	if !w.HasText("今天没有用量记录") {
		t.Error("a chart without any use says", w.Texts())
	}
}

func TestTheSpeedsOfYesterdayAreDim(t *testing.T) {
	day := index.Midnight(earlyNow)
	used := append(earlyUse(), use{day.Add(75 * time.Minute), "gemini-4-neon", 1e6}) // alone, as the hour of Claude is
	w := openDay(t, Selection{Page: "models", View: viewSpeed}, earlyNow, used)
	scale, name := w.chart(t)
	if name != "近 24 小时每小时速度" {
		t.Error(name)
	}
	line := w.view.Peek().Line
	img, box, dawn := w.Image(), plotted(scale), int(scale.dawn(line))
	jade := pnBuckets[bucketJade].base()
	before := ui.Rect{X: box.X, Y: box.Y, W: float32(dawn) - box.X, H: box.H}
	if n, _, _ := inks(img, before, blockTone(t, jade, pnDimLine)); n < 10 {
		t.Errorf("%d dim pixels up to %d, where today begins", n, dawn)
	}
	if n, first, _ := inks(img, box, blockTone(t, jade, 1)); n < 10 || first < dawn-1 {
		t.Errorf("%d lit pixels from %d on, today begins at %d", n, first, dawn)
	}
	for _, c := range []struct {
		name  string
		hour  int
		tone  s.Color
		alpha float32
	}{{"claude", 7, pnBuckets[bucketTerracotta].base(), pnDimLine}, {"gemini", 22, pnBuckets[bucketCobalt].base(), 1}} {
		around := ui.Rect{X: scale.x(float32(c.hour)) - 3, Y: box.Y, W: 6, H: box.H}
		if n, _, _ := inks(img, around, blockTone(t, c.tone, c.alpha)); n == 0 {
			t.Error("the lone hour of", c.name, "is not there")
		}
	}
	foot := ui.Rect{X: scale.box.X + pnBlock, Y: scale.box.Y + scale.box.H - 2, W: scale.box.W - 2*pnBlock, H: 4}
	if n, _, last := inks(img, foot, blockTone(t, pnRule, 1)); n < 100 || last > dawn+1 {
		t.Errorf("%d dim pixels at the foot up to %d", n, last)
	}
	if n, first, _ := inks(img, foot, blockTone(t, pnIcon, 1)); n < 20 || first < dawn-1 || first > dawn+1 {
		t.Errorf("%d lit pixels at the foot from %d on, today begins at %d", n, first, dawn)
	}
}

// Claude has speeds of yesterday, and one reply today that has no time. It is in
// the figures of today, but has no row to let go of it.
func TestAModelWithoutARowOfSpeedsIsNotPicked(t *testing.T) {
	const claude = "claude-opus-5-5"
	day := index.Midnight(earlyNow)
	v := pageAt(Selection{Page: "models", View: viewSpeed}, earlyNow, append(earlyUse(), use{day.Add(time.Hour), claude, 1e6}))
	v.SpeedDays = slices.DeleteFunc(v.SpeedDays, func(d index.SpeedDay) bool { return d.Model == claude && !d.At.Before(day) })
	i := slices.IndexFunc(v.Models, func(m index.ModelRow) bool { return m.Model == claude })
	v.Models[i].Writing = nil
	if lines := speedLines(v, claude); !pnUsed(v, claude) || lines[len(lines)-1].name != claude {
		t.Fatal("the model has no use today or no line of yesterday")
	}
	tt := modelTester(t, v)
	pnModelState.picked.Set([]string{claude})
	defer pnModelState.picked.Set(nil)
	tt.Advance(100 * time.Millisecond)
	if text := tt.Texts(); slices.Contains(text, claude) || !slices.Contains(text, "opus-5-5") || !slices.Contains(text, "6.3-astra") {
		t.Error("it stays picked:", text)
	}
	press(t, tt, "gpt-6.3-astra")
	if text := tt.Texts(); slices.Contains(text, "opus-5-5") {
		t.Error("a model with a row is not picked:", text)
	}
}

// The smaller models of a maker share its last colour and one line. Today a
// model that is timed today has it, also beside a larger one of yesterday.
func TestTheLineOfAColourIsOfToday(t *testing.T) {
	day := index.Midnight(earlyNow)
	late, today := day.Add(-2*time.Hour), day.Add(time.Hour)
	used := []use{{late, "claude-a", 90e6}, {today, "claude-a", 1e6}, {late, "claude-b", 80e6}, {today, "claude-b", 1e6}, {late, "claude-c", 70e6}}
	for _, c := range []struct {
		name string
		r    timeRange
		last use
		want string
	}{
		{"timed today", timeRange{}, use{today, "claude-d", 1e6}, "claude-d"},
		{"of yesterday as well", timeRange{}, use{late, "claude-d", 1e6}, "claude-c"},
		{"not the chart of today", lastSeconds(secondsPerDay), use{today, "claude-d", 1e6}, "claude-c"},
	} {
		v := pageAt(Selection{Page: "models", View: viewSpeed, timeRange: c.r}, earlyNow, append(slices.Clone(used), c.last))
		shades, lines := modelShades(v.ModelDays), speedLines(v, "")
		if got := lineNames(lines); !slices.Equal(got, []string{"claude-a", "claude-b", c.want}) {
			t.Errorf("%s: the lines are %v", c.name, got)
			continue
		}
		if tone := toneOf(shades, "claude-c"); lines[2].tone != tone || toneOf(shades, "claude-d") != tone {
			t.Errorf("%s: the colour is not the shared one", c.name)
		}
	}
}

// ---- what it says ----

func TestLegendsNameWhatTheyCount(t *testing.T) {
	late := index.Midnight(earlyNow).Add(23*time.Hour + 31*time.Minute)
	defer inEnglish.Store(inEnglish.Load())
	for _, c := range []struct {
		english bool
		now     time.Time
		codex   string
	}{
		{false, earlyNow, "Codex  近 24 小时 32.0M"}, {true, earlyNow, "Codex  Last 24 hours 32.0M"},
		{false, late, "Codex  今天 8,000,000"}, {true, late, "Codex  Today 8,000,000"},
	} {
		inEnglish.Store(c.english)
		v := pageAt(Selection{}, c.now, earlyUse())
		want := strings.Replace(c.codex, "8,000,000", pnTotal(8e6), 1)
		tt := ui.NewTesterWith(func() { panel(v, func(Selection) {}, func(string) {}) }, WindowWidth, WindowHeight, ui.TesterOptions{Now: c.now})
		if _, ok := tt.AccessNamed(want); !ok {
			t.Errorf("%q is missing from %v", want, tt.Texts())
		}
		tt.Close()
	}
}

func TestAPickedModelCountsToday(t *testing.T) {
	w := openDay(t, Selection{Page: "models"}, earlyNow, earlyUse())
	if err := w.Hover("6.3-astra"); err != nil {
		t.Fatal(err)
	}
	w.Advance(2 * time.Second)
	if text := strings.Join(w.Texts(), "|"); !strings.Contains(text, "近 24 小时\ngpt-6.3-astra  32.0M") && !strings.Contains(text, "近 24 小时|") {
		t.Error("the colour says nothing of 24 hours:", text)
	}
	press(t, w.Tester, "gpt-6.3-astra")
	texts := w.Texts()
	i := slices.Index(texts, "最高")
	if i < 2 || !slices.Equal(texts[i-2:i+3], []string{"今天", "8.0M", "最高", "4.0M", "12/28 01:00"}) {
		t.Fatal("the picked model says", texts)
	}
	if row := w.view.Peek().Models[0]; row.Model != "gpt-6.3-astra" || pnTotal(row.Total) != "8.0M" {
		t.Error("its row has", row.Model, row.Total)
	}
	// A model of yesterday alone has no row, so it cannot stay picked.
	for _, view := range []string{"", viewSpeed} {
		w = openDay(t, Selection{Page: "models", View: view}, earlyNow, earlyUse())
		pnModelState.picked.Set([]string{"claude-opus-5-5"})
		settle(t, w.Tester)
		if text := w.Texts(); slices.Contains(text, "最高") && view == "" || !slices.Contains(text, "6.3-astra") {
			t.Error(view, "keeps a model without a row", text)
		}
	}
	pnModelState.picked.Set(nil)
}
