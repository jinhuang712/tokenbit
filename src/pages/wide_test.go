package pages

import (
	"fmt"
	"maps"
	"math"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/tokenbit/src/index"
)

var systemButtons = map[string]ui.TitleBar{"darwin": macButtons.room(), "windows": windowsButtons}

func nearPt(a, b float32) bool { return math.Abs(float64(a-b)) < .1 }

// probe is a page with nothing in it but the boxes of its head and its body.
type probe struct{ head, body ui.Element }

func openProbe(limit, width, height float32) (*ui.Tester, *probe) {
	p := &probe{}
	return ui.NewTester(func() {
		pnMoves.turn("probe")
		ui.Row().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
			ui.Box().Style(s.Width(pnSideWidth), s.Shrink(0))
			pnPageLimit("probe", limit, func() {
				p.head = ui.Box().Style(s.Width(s.Fill), s.Height(pnBarHeight))
			}, func() {
				p.body = ui.Box().Style(s.Width(s.Fill), s.Height(3000))
			})
		})
	}, width, height), p
}

// A page takes the middle of a wide window, its head in line with its body. The
// boxes are in points of the page, of which a zoomed window has fewer.
func TestTheHeadIsInLineWithTheBody(t *testing.T) {
	const high = 900
	type sides struct{ left, right float32 }
	for _, c := range []struct {
		system        string
		window, limit float32
		zoom          float32
		head, body    sides
	}{
		{"darwin", 980, pnPageMax, 1, sides{240, 952}, sides{240, 952}},
		{"darwin", 1130, pnPageMax, 1, sides{240, 1102}, sides{240, 1102}},
		{"darwin", 1130, pnConfigMax, 1, sides{240, 1102}, sides{240, 1102}}, // as wide as ever
		{"darwin", 1308, pnPageMax, 1, sides{240, 1280}, sides{240, 1280}},
		{"darwin", 1746, pnPageMax, 1, sides{459, 1499}, sides{459, 1499}},
		{"darwin", 1746, pnConfigMax, 1, sides{548, 1410}, sides{548, 1410}},
		{"darwin", 2560, pnPageMax, 1, sides{866, 1906}, sides{866, 1906}},
		{"darwin", 2560, pnConfigMax, 1, sides{955, 1817}, sides{955, 1817}},
		{"windows", 1106, pnPageMax, 1, sides{240, 952}, sides{240, 1078}}, // the head ends before the buttons
		{"windows", 1500, pnPageMax, 1, sides{336, 1346}, sides{336, 1376}},
		{"windows", 1746, pnPageMax, 1, sides{459, 1499}, sides{459, 1499}},
		{"windows", 2560, pnPageMax, 1, sides{866, 1906}, sides{866, 1906}},
		{"darwin", 784, pnPageMax, .8, sides{240, 952}, sides{240, 952}},
		{"darwin", 1746, pnPageMax, 1.25, sides{284.4, 1324.4}, sides{284.4, 1324.4}},
		{"darwin", 2560, pnPageMax, 1.25, sides{610, 1650}, sides{610, 1650}},
		{"windows", 913, pnPageMax, .8, sides{240, 952.75}, sides{240, 1113.25}},
		{"windows", 1590, pnPageMax, 1.5, sides{240, 952}, sides{240, 1032}},
		{"windows", 2560, pnPageMax, 1.25, sides{610, 1650}, sides{610, 1650}},
	} {
		tt, page := openProbe(c.limit, c.window, high)
		tt.SetTitleBar(systemButtons[c.system])
		tt.SetZoom(c.zoom)
		name := fmt.Sprintf("%s, %v wide, at most %v, zoomed by %v", c.system, c.window, c.limit, c.zoom)
		for part, at := range map[string]struct {
			box  ui.Rect
			want sides
		}{"head": {page.head.LayoutBounds(), c.head}, "body": {page.body.LayoutBounds(), c.body}} {
			if got := (sides{at.box.X, at.box.X + at.box.W}); !nearPt(got.left, at.want.left) || !nearPt(got.right, at.want.right) {
				t.Errorf("%s: the %s is at %v, not %v", name, part, got, at.want)
			}
		}
		// The line is as high as the buttons, which are no smaller at a small zoom.
		line := max(Band, Band/c.zoom)
		if top := page.body.LayoutBounds().Y; !nearPt(top, line+pnTopPad(high/c.zoom, c.zoom)) || !nearPt(page.head.LayoutBounds().Center().Y, line/2) {
			t.Errorf("%s: the head is at %v and the body at %v", name, page.head.LayoutBounds(), top)
		}
		tt.Close()
	}
}

// Only a window that is tall at its zoom leaves more room above a page.
func TestATallWindowLeavesRoomAboveThePage(t *testing.T) {
	tt, page := openProbe(pnPageMax, WindowWidth, WindowHeight)
	defer tt.Close()
	for _, c := range []struct{ width, height, zoom, want float32 }{
		{WindowWidth, WindowHeight, 1, pnPageTop}, {WindowWidth, WindowHeight, .8, pnPageTop}, {leastWidth, MinHeight, 1, pnPageTop},
		{1746, 1129, 1.25, pnPageTop}, {1746, 1129, 1, 22.45}, {1746, 1129, .8, 22.45},
		{2560, 1440, 1, 24}, {2560, 1440, 1.25, 23.6}, {2560, 1440, 1.5, 14}, {2560, 2880, 1, 24},
	} {
		tt.SetZoom(c.zoom)
		tt.Resize(c.width, c.height)
		if got := pnTopPad(c.height/c.zoom, c.zoom); !nearPt(got, c.want) {
			t.Errorf("%v high at %v: %v, not %v", c.height, c.zoom, got, c.want)
		}
		if got := page.body.LayoutBounds().Y - Band; !nearPt(got, c.want) {
			t.Errorf("%v high at %v: the page starts %v below its head, not %v", c.height, c.zoom, got, c.want)
		}
	}
	for _, zoom := range []float32{0, -1} {
		if got := pnTopPad(1440, zoom); got != pnPageTop+pnTopExtra {
			t.Errorf("at %v: %v", zoom, got)
		}
	}
}

// The margins of a wide window are part of the page.
func TestTheMarginsScrollThePageAndMoveTheWindow(t *testing.T) {
	const wide, high = 2560, 300 // less than the page needs
	p := openOverview(t, charted(&Screen{Now: overviewNow, From: index.Midnight(overviewNow), Until: overviewNow, Days: overviewDays()}))
	p.Resize(wide, high)
	settle(t, p.Tester)
	const chart = "近一年活跃度，67 天有用量"
	left := pnGutter(wide, pnPageMax)
	if box, ok := p.Find(chart); !ok || box.X != pnSideWidth+left || box.W != pnPageMax {
		t.Fatal("the chart is at", box)
	}
	for _, x := range []float32{pnSideWidth + 10, pnSideWidth + left - 10, wide - left + 10, wide - 10} {
		before, _ := p.Find(chart)
		p.Scroll(ui.Point{X: x, Y: high / 2}, 0, 20)
		p.Advance(time.Second)
		if now, _ := p.Find(chart); now.Y != before.Y-20 {
			t.Errorf("the page went from %v to %v for a pointer at %v", before.Y, now.Y, x)
		}
	}
	for i, x := range []float32{pnSideWidth + 10, wide - 10} {
		at := ui.Point{X: x, Y: Band / 2}
		p.Press(at, 0)
		p.Release(at)
		if got := p.WindowDrags(); got != i+1 {
			t.Errorf("a press at %v moved the window %d times", x, got)
		}
	}
}

// The buttons of a Mac keep their size and place at any zoom, and so does the
// room above the logo.
func TestTheRoomForTheButtonsDoesNotZoom(t *testing.T) {
	const room = Band - pnLogoLift
	w := openWindow(t)
	for _, zoom := range []float32{.8, .9, 1, 1.25, 1.5, 2} {
		w.SetTitleBar(macButtons.room())
		w.SetZoom(zoom)
		if got := w.middle(t, "Tokenbit").Y; !nearPt(got, room+zoom*Band/2) {
			t.Errorf("at %v the logo is at %v", zoom, got)
		}
		if box, _ := w.Find("Tokenbit"); box.Y < macButtons.room().Bottom {
			t.Errorf("at %v the logo lies under the buttons: %v", zoom, box)
		}
		checkZoomedTexts(t, fmt.Sprint("the window at ", zoom), w.Tester, macButtons.room(), zoom)
		w.SetTitleBar(ui.TitleBar{}) // full screen
		if got := w.middle(t, "Tokenbit").Y; !nearPt(got, zoom*Band/2) {
			t.Errorf("at %v in full screen the logo is at %v", zoom, got)
		}
	}
}

func TestEveryPageStaysInItsColumn(t *testing.T) {
	pnModelState.picked.Set(nil)
	pnModelState.open.Set(false)
	for name, v := range map[string]*Screen{
		"overview":     charted(&Screen{Found: found("claude", "chatgpt"), Now: overviewNow, From: index.Midnight(overviewNow), Until: overviewNow, Days: overviewDays(), Windows: []Allowance{left("claude", "claude", "one", 300, 40)}}),
		"subscription": subscriptionScreen(), "models": modelsScreen(t), "speed": speedScreen(t),
		"ledger": ledgerScreen(), "report": reportScreen(), "settings": configScreen(),
	} {
		checkWide(t, name, v)
	}
}

// checkWide checks a page in the large windows of each system, and at each zoom
// in a large window and in the smallest one it has.
func checkWide(t *testing.T, page string, v *Screen) {
	t.Helper()
	sidebar := sidebarTexts(v)
	for system, buttons := range systemButtons {
		tt := ui.NewTesterWith(func() { panel(v, func(Selection) {}, func(string) {}) }, 1746, 1129, ui.TesterOptions{Now: pnNow(v)})
		tt.SetTitleBar(buttons)
		look := func(width, height, zoom float32) {
			t.Helper()
			tt.SetZoom(zoom)
			tt.Resize(width, height)
			settle(t, tt)
			name := fmt.Sprintf("%s on %s, %v by %v at %v", page, system, width, height, zoom)
			checkZoomedTexts(t, name, tt, buttons, zoom)
			checkColumn(t, name, tt, v, sidebar, width, zoom)
		}
		look(1746, 1129, 1)
		look(2560, 1440, 1)
		for _, zoom := range []float32{.8, 1.25, 1.5} {
			width, height := MinWindowSize(system, zoom)
			look(float32(width), float32(height), zoom)
			look(1746, 1129, zoom)
		}
		tt.Close()
	}
}

// sidebarTexts counts the texts of the sidebar, drawn without a page.
func sidebarTexts(v *Screen) map[string]int {
	tt := ui.NewTesterWith(func() {
		pnMoves.turn("sidebar")
		pnSide.turn(v)
		pnFocus.next = 0
		pnSidebar(v, func(Selection) {})
	}, pnSideWidth, 1129, ui.TesterOptions{Now: pnNow(v)})
	defer tt.Close()
	texts := map[string]int{}
	for _, a := range tt.AccessAll() {
		if a.Role == ui.RoleText && a.Name != "" {
			texts[a.Name]++
		}
	}
	return texts
}

// checkColumn finds texts of a page beside its column, on the sidebar too, and
// a column that is not filled from its start to its end.
func checkColumn(t *testing.T, name string, tt *ui.Tester, v *Screen, sidebar map[string]int, width, zoom float32) {
	t.Helper()
	limit := float32(pnPageMax)
	if v.Select.Page == "config" {
		limit = pnConfigMax
	}
	const slack, inset = 1, 40 // the first and the last text may stand in a frame
	gutter := pnGutter(width/zoom, limit)
	start, end := pnSideWidth+gutter, width/zoom-gutter
	first, last := end, start
	left := maps.Clone(sidebar)
	for _, a := range tt.AccessAll() {
		box := ui.Rect{X: a.Bounds.X / zoom, W: a.Bounds.W / zoom}
		if a.Role != ui.RoleText || a.Name == "" || a.Offscreen {
			continue
		}
		if box.X+box.W <= pnSideWidth && left[a.Name] > 0 {
			left[a.Name]--
			continue
		}
		if box.X < start-slack || box.X+box.W > end+slack {
			t.Errorf("%s: %q is at %.0f to %.0f, beside the page at %.0f to %.0f", name, a.Name, box.X, box.X+box.W, start, end)
		}
		first, last = min(first, box.X), max(last, box.X+box.W)
	}
	if first > start+inset || last < end-inset {
		t.Errorf("%s: the texts go from %.0f to %.0f in a page at %.0f to %.0f", name, first, last, start, end)
	}
}

// zoomedWindows are windows at a zoom: a large one and the smallest.
func zoomedWindows(each func(zoom, width, height float32)) {
	for _, zoom := range []float32{.8, 1, 1.5} {
		width, height := MinWindowSize("darwin", zoom)
		each(zoom, float32(width), float32(height))
		each(zoom, 1746, 1129)
	}
}

// The pointer is in points of the window and the chart in those of the page.
func TestThePointerReadsItsDayAtAnyZoom(t *testing.T) {
	v := heatScreen()
	h := heat{days: pnWholeWeeks(v.Days)}
	last := len(h.days) - 1
	zoomedWindows(func(zoom, width, height float32) {
		p := openOverview(t, v)
		p.SetZoom(zoom)
		p.Resize(width, height)
		p.Advance(3 * time.Second)
		chart, ok := p.Find("近一年活跃度，67 天有用量")
		wide := min(width/zoom-pnSideWidth-2*pnPageSide, pnPageMax)
		if !ok || !nearPt(chart.W, zoom*wide) {
			t.Fatalf("at %v the chart is %v, not %v wide", zoom, chart, zoom*wide)
		}
		sc := h.scale(wide)
		for _, i := range []int{sc.skip * pnDaysInWeek, (sc.skip+sc.weeks/2)*pnDaysInWeek + 3, last - 10, last - 1, last} {
			for _, in := range []float32{.05, .4, .75} { // the square ends before the next one
				x := pnAxisRoom + (float32(i/pnDaysInWeek-sc.skip)+in)*sc.pitch
				y := (float32(i%pnDaysInWeek) + in) * sc.row
				p.MoveTo(ui.Point{X: chart.X + zoom*x, Y: chart.Y + zoom*y})
				if got := heatDay.Peek(); !got.Equal(h.days[i].At) {
					t.Errorf("at %v in %v by %v: %v is not %v", zoom, width, height, got, h.days[i].At)
				}
			}
		}
		p.Advance(time.Second)
		if head := h.days[last].At.Format(dayLayout()) + " " + pnWeekdayName(h.days[last].At); !p.HasText(head) {
			t.Errorf("at %v no text says %q", zoom, head)
		}
		p.MoveTo(ui.Point{X: chart.X + zoom*10, Y: chart.Y + zoom*20}) // on the names of the days
		if got := heatDay.Peek(); !got.IsZero() {
			t.Errorf("at %v beside the days it reads %v", zoom, got)
		}
	})
}

func TestThePointerPicksItsHourAtAnyZoom(t *testing.T) {
	week := Selection{timeRange: lastDays(7)}
	yesterday := Selection{timeRange: daySpanOf(-1, -1)}
	aside := []float32{-.4, 0, .4} // of the way to the next one
	zoomedWindows(func(zoom, width, height float32) {
		w := openRange(t, week)
		w.SetZoom(zoom)
		w.Resize(width, height)
		name := fmt.Sprintf("at %v in %v by %v", zoom, width, height)
		pick := func(sel Selection, act func(at func(float32) ui.Point), chart string, want timeRange) {
			t.Helper()
			w.load(sel)
			settle(t, w.Tester)
			act(w.zoomedChart(t, chart, zoom))
			if got := w.picked(); got != want {
				t.Errorf("%s: picked %v, not %v", name, got, want)
			}
		}
		for _, off := range aside {
			for _, day := range []int{2, 4, 5} { // those with usage
				pick(week, func(at func(float32) ui.Point) { w.clickOn(at(float32(day) + off)) }, "近 7 天每日用量", daySpanOf(day-6, day-6))
			}
			pick(week, func(at func(float32) ui.Point) { w.dragOver(at(3+off), at(1-off)) }, "近 7 天每日用量", daySpanOf(-5, -3))
			for _, hour := range []int{9, 10, 14, 16} {
				pick(yesterday, func(at func(float32) ui.Point) { w.clickOn(at(float32(hour) + off)) }, "12/21 每小时用量", hourSpanOf(-1, hour, hour+1))
			}
			pick(yesterday, func(at func(float32) ui.Point) { w.dragOver(at(8+off), at(15-off)) }, "12/21 每小时用量", hourSpanOf(-1, 8, 16))
		}
		// The tip under the pointer is the one of its hour.
		w.load(yesterday)
		settle(t, w.Tester)
		at := w.zoomedChart(t, "12/21 每小时用量", zoom)
		for _, hour := range []int{9, 14} {
			for _, off := range aside {
				w.MoveTo(at(float32(hour) + off))
				w.Advance(time.Second)
				if head := fmt.Sprintf("%02d:00–%02d:00", hour, hour+1); !w.HasExactText(head) {
					t.Errorf("%s: no tip says %s: %v", name, head, w.Texts())
				}
			}
		}
		w.onlyRanges(t)
	})
}
