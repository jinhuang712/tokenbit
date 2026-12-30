package pages

import (
	"bytes"
	"slices"
	"strings"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/tokenbit/src/index"
)

// theChart is the chart of usage in the window, whose name begins as given.
func (w *gatedWindow) theChart(t *testing.T, name string) (at func(i int) ui.Point) {
	t.Helper()
	near := w.zoomedChart(t, name, 1)
	return func(i int) ui.Point { return near(float32(i)) }
}

// zoomedChart is that chart in a window at a zoom, with places between its
// hours or days as well.
func (w *gatedWindow) zoomedChart(t *testing.T, name string, zoom float32) (at func(i float32) ui.Point) {
	t.Helper()
	for _, a := range w.AccessAll() {
		if strings.HasPrefix(a.Name, name) && a.Bounds.H >= pnPlotHeight*zoom {
			box, _ := w.Find(a.Name)
			box = ui.Rect{X: box.X / zoom, Y: box.Y / zoom, W: box.W / zoom, H: box.H / zoom}
			scale := scaleDays(box, len(w.gate.View.Peek().Line.starts), pnPlotTall)
			return func(i float32) ui.Point { return ui.Point{X: zoom * scale.x(i), Y: zoom * (box.Y + 20)} }
		}
	}
	t.Fatal("no chart", name, w.Texts())
	return nil
}

// clickOn is a click of its own, not the second one of two.
func (w *gatedWindow) clickOn(at ui.Point) {
	w.Advance(pnTurnPause)
	asked := len(w.went)
	w.ClickAt(at)
	if len(w.went) > asked {
		w.answer()
	}
}

func (w *gatedWindow) dragOver(from, to ui.Point) {
	w.Advance(pnTurnPause)
	asked := len(w.went)
	w.Drag(from, to)
	if len(w.went) > asked {
		w.answer()
	}
}

// onlyRanges fails if a page was asked for that ends before it begins, or
// after now. The index has no answer to that.
func (w *gatedWindow) onlyRanges(t *testing.T) {
	t.Helper()
	for _, sel := range w.went {
		if at := sel.at(overviewNow); !at.from.Before(at.until) || at.until.After(overviewNow) {
			t.Error("asked for", sel, at)
		}
	}
}

func hourSpanOf(day, from, until int) timeRange {
	at := index.Midnight(overviewNow).AddDate(0, 0, day)
	return span{at.Add(time.Duration(from) * time.Hour), at.Add(time.Duration(until) * time.Hour)}.custom(overviewNow)
}

func TestTheChartLeadsIntoADayAndAnHourAndBack(t *testing.T) {
	week := Selection{timeRange: lastDays(7)}
	w := openRange(t, week)
	at := w.theChart(t, "近 7 天每日用量，最高 12/18 400.0M")
	day := daySpanOf(-4, -4)
	w.clickOn(at(2))
	if w.picked() != day {
		t.Fatal(w.picked(), day)
	}
	at = w.theChart(t, "12/18 每小时用量，最高 09:00 200.0M")
	if n := len(w.gate.View.Peek().Line.starts); n != 24 {
		t.Fatal("the day has", n, "hours")
	}
	hour := hourSpanOf(-4, 9, 10)
	w.clickOn(at(9))
	if w.picked() != hour {
		t.Fatal(w.picked(), hour)
	}
	at = w.theChart(t, "12/18 09:00–10:00 每小时用量，最高 09:00 200.0M")
	w.clickOn(at(0))
	if w.picked() != day {
		t.Fatal("the hour leads back to", w.picked())
	}
	w.clickOn(w.theChart(t, "12/18 每小时用量")(14))
	if want := hourSpanOf(-4, 14, 15); w.picked() != want {
		t.Fatal(w.picked(), want)
	}
	w.clickOn(w.theChart(t, "12/18 14:00–15:00 每小时用量")(0))
	if w.picked() != day {
		t.Fatal("the second hour leads back to", w.picked())
	}
	if len(pnTime.ways) != 1 || pnTime.ways[0] != (way{from: lastDays(7), to: day}) {
		t.Fatal("the way from the week is lost", pnTime.ways)
	}
	w.onlyRanges(t)
}

func TestAnHourWithoutAWayBackLeadsToTheUsualRange(t *testing.T) {
	hour := hourSpanOf(-4, 9, 10)
	w := openRange(t, Selection{timeRange: hour})
	w.clickOn(w.theChart(t, "12/18 09:00–10:00 每小时用量")(0))
	if w.picked() != (timeRange{}) {
		t.Fatal(w.picked())
	}
	// A range from the header ends the way that led there through the chart.
	w = openRange(t, Selection{timeRange: lastDays(7)})
	w.clickOn(w.theChart(t, "近 7 天每日用量")(2))
	w.press(t, "账期")
	if pnTime.ways != nil {
		t.Fatal(pnTime.ways)
	}
	// So does one that was reached in another way.
	pnTime.ways = []way{{from: lastDays(7), to: daySpanOf(-4, -4)}}
	w.load(Selection{timeRange: hour})
	w.clickOn(w.theChart(t, "12/18 09:00–10:00 每小时用量")(0))
	if w.picked() != (timeRange{}) || len(pnTime.ways) != 0 {
		t.Fatal(w.picked(), pnTime.ways)
	}
}

// A second click can come before the figures of the first.
func TestTwoClicksOnAnHourGoBackOnce(t *testing.T) {
	w := openRange(t, Selection{timeRange: lastDays(7)})
	w.clickOn(w.theChart(t, "近 7 天每日用量")(2))
	w.clickOn(w.theChart(t, "12/18 每小时用量")(9))
	at := w.theChart(t, "12/18 09:00–10:00 每小时用量")(0)
	delete(w.gate.seen, Selection{timeRange: daySpanOf(-4, -4)}) // its figures take a while
	w.Advance(pnTurnPause)
	asked := len(w.went)
	for range 3 {
		w.ClickAt(at)
		w.Advance(pnTurnPause)
	}
	if len(w.went) != asked+1 || w.picked() != daySpanOf(-4, -4) {
		t.Fatal(w.went[asked:])
	}
}

// The chart that a double click leads to can be there before its second press,
// which is not meant for it.
func TestADoubleClickLeadsOnce(t *testing.T) {
	week, day, hour := lastDays(7), daySpanOf(-4, -4), hourSpanOf(-4, 9, 10)
	w := openRange(t, Selection{timeRange: week})
	w.clickOn(w.theChart(t, "近 7 天每日用量")(2))
	w.clickOn(w.theChart(t, "12/18 每小时用量")(9))
	// All three have been open now, so each shows at once.
	double := func(at ui.Point, want timeRange) {
		t.Helper()
		w.Advance(pnTurnPause)
		asked := len(w.went)
		w.ClickAt(at)
		if v := w.gate.View.Peek(); v.Select.timeRange != want || v.Going != nil {
			t.Fatal("the chart was not kept", v.Select)
		}
		w.Advance(150 * time.Millisecond)
		w.ClickAt(at)
		w.Drag(at, ui.Point{X: at.X + 60, Y: at.Y})
		if len(w.went) != asked+1 || w.picked() != want {
			t.Fatal("two clicks led to", w.went[asked:])
		}
	}
	double(w.theChart(t, "12/18 09:00–10:00 每小时用量")(0), day)
	w.load(Selection{timeRange: week})
	double(w.theChart(t, "近 7 天每日用量")(2), day)
	// A click after that is a new one.
	w.clickOn(w.theChart(t, "12/18 每小时用量")(9))
	if w.picked() != hour {
		t.Fatal(w.picked())
	}
}

// A range without a figure has no chart, and so no way back through it.
func TestPartsWithoutUsageLeadNowhere(t *testing.T) {
	for _, sel := range []Selection{{}, {Subscription: "claude"}} {
		w := openRange(t, sel)
		chart := w.theChart(t, "近 24 小时每小时用量")
		at := func(hour int) ui.Point { return chart(litAt1615 + hour) }
		asked := len(w.went)
		w.clickOn(at(3))
		w.dragOver(at(0), at(8))
		w.dragOver(at(13), at(11))
		if len(w.went) != asked {
			t.Fatal("empty hours lead to", w.went[asked:])
		}
		w.dragOver(at(5), at(9))
		if want := hourSpanOf(0, 5, 10); w.picked() != want {
			t.Fatal("hours of which one is used lead to", w.picked())
		}
		sel.timeRange = lastDays(7)
		w.load(sel)
		asked = len(w.went)
		w.clickOn(w.theChart(t, "近 7 天每日用量")(3))
		if len(w.went) != asked {
			t.Fatal("an empty day leads to", w.picked())
		}
	}
}

func TestTheChartLeavesTheUsedRangesAlone(t *testing.T) {
	w := openRange(t, Selection{timeRange: lastDays(7)})
	used := []timeRange{daySpanOf(-20, -10), lastSeconds(36 * secondsPerHour), daySpanOf(-3, -3)}
	pnTime.used = slices.Clone(used)
	w.clickOn(w.theChart(t, "近 7 天每日用量")(2))
	w.clickOn(w.theChart(t, "12/18 每小时用量")(9))
	w.clickOn(w.theChart(t, "12/18 09:00–10:00 每小时用量")(0))
	w.dragOver(w.theChart(t, "12/18 每小时用量")(8), w.theChart(t, "12/18 每小时用量")(12))
	if want := hourSpanOf(-4, 8, 13); w.picked() != want || !slices.Equal(pnTime.used, used) {
		t.Fatal(w.picked(), pnTime.used)
	}
	// A range picked in the panel still goes in front.
	w.press(t, "常用时间")
	w.press(t, "上一时段")
	if len(pnTime.used) != pnUsedShown || pnTime.used[0] != w.picked() || pnTime.used[1] != used[0] {
		t.Fatal(pnTime.used)
	}
}

func TestADragPicksAStretch(t *testing.T) {
	w := openRange(t, Selection{timeRange: lastDays(7)})
	at := w.theChart(t, "近 7 天每日用量")
	asked := len(w.went)
	w.dragOver(at(0), at(6))
	w.dragOver(at(6), at(0))
	if len(w.went) != asked {
		t.Fatal("a drag over all days went to", w.picked())
	}
	w.dragOver(at(3), at(1))
	if want := daySpanOf(-5, -3); w.picked() != want || pnTime.ways[0] != (way{from: lastDays(7), to: want}) {
		t.Fatal(w.picked(), want, pnTime.ways)
	}
	// Up to today it goes on with now.
	w.load(Selection{timeRange: lastDays(7)})
	w.dragOver(at(4), at(6))
	if want := daySpanOf(-2, 0); w.picked() != want || want.Until != 0 {
		t.Fatal(w.picked(), want)
	}
	// And today alone is what the header calls today.
	w.load(Selection{timeRange: lastDays(7)})
	w.clickOn(at(6))
	if w.picked() != (timeRange{}) {
		t.Fatal(w.picked())
	}
	w.onlyRanges(t)
}

func TestTheBandShowsOnlyDuringADrag(t *testing.T) {
	w := openRange(t, Selection{timeRange: lastDays(7)})
	at := w.theChart(t, "近 7 天每日用量")
	settle(t, w.Tester)
	rests := w.Image()
	w.Press(at(1), 0)
	w.MoveTo(at(3))
	w.Frame()
	x, y := int((at(1).X+at(2).X)/2), int(at(0).Y)+4
	if rests.RGBAAt(x, y) == w.Image().RGBAAt(x, y) {
		t.Error("a drag shows no band")
	}
	w.MoveTo(at(1))
	w.Release(at(1))
	w.answer()
	w.load(Selection{timeRange: lastDays(7)})
	w.MoveTo(ui.Point{X: 700, Y: 740})
	settle(t, w.Tester)
	if !bytes.Equal(rests.Pix, w.Image().Pix) {
		t.Error("the chart is not as it was before the drag")
	}
}

// The pointer promises a click only where one leads somewhere.
func TestThePointerTellsWhereAClickInTheChartLeads(t *testing.T) {
	for _, sel := range []Selection{{timeRange: lastDays(7)}, {Subscription: "claude", timeRange: lastDays(7)}} {
		w := openRange(t, sel)
		for day, want := range map[int]s.CursorShape{2: s.CursorPointer, 3: s.CursorDefault, 6: s.CursorPointer} {
			w.load(sel)
			at, asked := w.theChart(t, "近 7 天每日用量")(day), len(w.went)
			w.MoveTo(at)
			got := w.Cursor()
			if w.clickOn(at); got != want || (len(w.went) > asked) != (want == s.CursorPointer) {
				t.Errorf("%q: day %d shows %v and leads to %v", sel.Subscription, day, got, w.went[asked:])
			}
		}
	}
	w := openRange(t, Selection{timeRange: hourSpanOf(-4, 9, 10)})
	if w.MoveTo(w.theChart(t, "12/18 09:00–10:00 每小时用量")(0)); w.Cursor() != s.CursorPointer {
		t.Error("the hour that leads back shows", w.Cursor())
	}
	// Just after midnight the only hour of today is the range already.
	now := time.Date(2026, 12, 28, 0, 40, 0, 0, time.Local)
	d := openDay(t, Selection{}, now, []use{{now.Add(-10 * time.Minute), "gpt-6.3-astra", 5e6}})
	last := d.view.Peek().Line.last()
	if d.MoveTo(d.at(t, last)); d.Cursor() != s.CursorDefault {
		t.Error("the range itself shows", d.Cursor())
	}
	if d.ClickAt(d.at(t, last)); len(d.went) != 0 {
		t.Error("the range itself leads to", d.went)
	}
}

// The days ahead of now have a place on the chart, and take no pointer.
func TestDaysAheadOfNowTakeNoPointer(t *testing.T) {
	newTime(t)
	today := index.Midnight(overviewNow)
	line := timeline{at: span{today.AddDate(0, 0, -1), overviewNow}, end: today.AddDate(0, 0, 3), open: 1}
	for day := -1; day < 3; day++ {
		line.starts = append(line.starts, today.AddDate(0, 0, day))
	}
	var went []Selection
	tt := ui.NewTesterWith(func() {
		brush := newDayBrush(&Screen{Now: overviewNow, Line: line}, func(int) bool { return true }, func(sel Selection) { went = append(went, sel) })
		pnDayStrips(len(line.starts), pnPlotTall, func(day int, strip ui.Element) { brush.on(strip, day) })
	}, 600, 200, ui.TesterOptions{Now: overviewNow})
	t.Cleanup(tt.Close)
	scale := scaleDays(ui.Rect{W: 600, H: 200}, len(line.starts), pnPlotTall)
	for day, want := range []s.CursorShape{s.CursorPointer, s.CursorPointer, s.CursorDefault, s.CursorDefault} {
		if tt.MoveTo(ui.Point{X: scale.x(float32(day)), Y: 20}); tt.Cursor() != want {
			t.Errorf("day %d shows %v", day, tt.Cursor())
		}
	}
	if tt.ClickAt(ui.Point{X: scale.x(3), Y: 20}); len(went) != 0 {
		t.Error("a day ahead leads to", went)
	}
}

func TestThePointerTellsADragOverTheChart(t *testing.T) {
	w := openRange(t, Selection{timeRange: lastDays(7)})
	at := w.theChart(t, "近 7 天每日用量")
	asked := len(w.went)
	moves := func(where string, to ui.Point, want s.CursorShape) {
		t.Helper()
		if w.MoveTo(to); w.Cursor() != want {
			t.Errorf("%s the pointer is %v, not %v", where, w.Cursor(), want)
		}
	}
	w.Press(at(1), 0)
	moves("within the day pressed", ui.Point{X: at(1).X + 4, Y: at(1).Y}, s.CursorPointer)
	moves("over an empty day", at(3), s.CursorCrosshair)
	moves("above the chart", ui.Point{X: at(3).X, Y: at(3).Y - 60}, s.CursorCrosshair)
	moves("back on the first day", at(1), s.CursorCrosshair)
	if w.CancelPress(); w.Cursor() != s.CursorPointer {
		t.Error("a drag that was given up leaves", w.Cursor())
	}
	w.Press(at(0), 0)
	moves("over all days", at(6), s.CursorCrosshair)
	if w.Release(at(6)); w.Cursor() != s.CursorPointer || len(w.went) != asked {
		t.Error("a drag over all days leaves", w.Cursor(), w.went[asked:])
	}
	// One can begin and end on a day that no click leads into.
	w.Press(at(3), 0)
	moves("back from an empty day", at(2), s.CursorCrosshair)
	moves("on the empty day again", at(3), s.CursorCrosshair)
	if w.Release(at(3)); w.Cursor() != s.CursorDefault || len(w.went) != asked {
		t.Error("a drag over an empty day leaves", w.Cursor(), w.went[asked:])
	}
}

// litAt1615 is the first hour of today on its chart at overviewNow.
const litAt1615 = 7

// The chart of today ends with the hour that still fills, and a drag over all
// of today leads nowhere.
func TestTheChartOfTodayEndsNow(t *testing.T) {
	for _, sel := range []Selection{{}, {Subscription: "claude"}} {
		w := openRange(t, sel)
		chart := w.theChart(t, "近 24 小时每小时用量，今天最高 12/22 09:00 150.0M")
		at := func(hour int) ui.Point { return chart(litAt1615 + hour) }
		if line := w.gate.View.Peek().Line; line.litFrom != litAt1615 || len(line.starts) != litAt1615+17 {
			t.Fatal("the chart has", len(line.starts), "hours, lit from", line.litFrom)
		}
		settle(t, w.Tester)
		asked := len(w.went)
		w.dragOver(at(0), at(16))
		w.dragOver(at(16), at(0))
		if len(w.went) != asked {
			t.Fatal("all of today leads to", w.went[asked:])
		}
		w.MoveTo(at(16))
		w.Advance(time.Second)
		if text := strings.Join(w.Texts(), " "); !strings.Contains(text, "12/22 16:00–16:15") {
			t.Error("the hour that still fills says nothing:", text)
		}
		w.dragOver(at(14), at(16))
		if want := hourSpanOf(0, 14, 24); w.picked() != want || want.Until != 0 {
			t.Fatal(w.picked(), want)
		}
		w.load(sel)
		w.clickOn(at(16))
		if want := hourSpanOf(0, 16, 24); w.picked() != want {
			t.Fatal(w.picked(), want)
		}
		w.onlyRanges(t)
	}
}

// The band ends with the hour that is open, also while the pointer is past it.
func TestTheBandOfADragEndsAtNow(t *testing.T) {
	w := openRange(t, Selection{})
	chart := w.theChart(t, "近 24 小时每小时用量")
	at := func(hour int) ui.Point { return chart(litAt1615 + hour) }
	settle(t, w.Tester)
	rests := w.Image()
	above := int(at(0).Y) - 20 - pnBandAbove/2 // where the band stands alone
	lit := func() (first, last int) {
		first, img := -1, w.Image()
		for x := int(at(0).X) - 20; x < int(at(16).X)+20 && x < img.Bounds().Dx(); x++ {
			if img.RGBAAt(x, above) != rests.RGBAAt(x, above) {
				if last = x; first < 0 {
					first = x
				}
			}
		}
		return first, last
	}
	half := (at(1).X - at(0).X) / 2
	near := func(x int, want float32) bool { return float32(x) >= want-2 && float32(x) <= want+2 }
	w.Press(at(14), 0)
	edge := at(16).X + pnBlock/2 + pnPlotRight // the last hour has no other half
	for hour, end := range map[int]float32{15: at(15).X + half, 16: edge} {
		w.MoveTo(at(hour))
		w.Frame()
		if first, last := lit(); !near(first, at(14).X-half) || !near(last, end) {
			t.Errorf("up to %d:00 the band goes from %d to %d, not from %.0f to %.0f", hour, first, last, at(14).X-half, end)
		}
	}
	w.MoveTo(at(12))
	w.Frame()
	if first, last := lit(); !near(first, at(12).X-half) || !near(last, at(14).X+half) {
		t.Error("back at 12:00 the band goes from", first, "to", last)
	}
	w.Release(at(12))
	w.answer()
	if want := hourSpanOf(0, 12, 15); w.picked() != want {
		t.Fatal(w.picked())
	}
}

func TestPickedRangeGoesAlongToTheModels(t *testing.T) {
	picked := daySpanOf(-15, -9)
	opens := func(from Selection, page string) timeRange {
		k := &keeper{}
		k.note(from)
		return k.page(from, page).timeRange
	}
	for _, c := range []struct {
		from timeRange
		want timeRange
	}{{timeRange{}, lastDays(7)}, {lastDays(7), lastDays(7)}, {picked, picked}} {
		if got := opens(Selection{timeRange: c.from}, "models"); got != c.want {
			t.Error(c.from, got)
		}
	}
	if got := opens(Selection{Page: "models", timeRange: lastDays(7)}, ""); got != (timeRange{}) {
		t.Error(got)
	}
	if got := opens(Selection{Page: "report"}, "models"); got != lastDays(7) {
		t.Error(got)
	}
}
