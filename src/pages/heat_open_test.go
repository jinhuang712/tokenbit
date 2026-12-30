package pages

import (
	"slices"
	"strings"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// activityWindow is a window with the time and the activity alone, whose days
// lead to their figures.
type activityWindow struct {
	*gatedWindow
	t *testing.T
}

func openActivity(t *testing.T, sel Selection) activityWindow {
	t.Helper()
	newTime(t)
	stillLogo(t)
	forgetFocus(t)
	heatDay.Set(time.Time{})
	t.Cleanup(func() { heatDay.Set(time.Time{}) })
	w := &gatedWindow{}
	w.gate = NewGate(func(v Selection) { w.went = append(w.went, v) })
	w.Tester = ui.NewTesterWith(func() {
		w.gate.Mount(func() {
			ui.Dynamic(func() {
				if v := w.gate.View.Get(); v != nil {
					drawActivity(v, w.gate.Open)
				}
			})
		})
	}, 980, 665, ui.TesterOptions{Now: overviewNow})
	t.Cleanup(w.Close)
	w.load(sel)
	settle(t, w.Tester)
	return activityWindow{w, t}
}

func drawActivity(v *Screen, nav func(Selection)) {
	pnInit()
	pnScroll.page = v.Select
	pnMoves.turn(v.Select.moving())
	pnSide.turn(v)
	pnFocus.next = 0
	pnStanding.next(ui.Row()).Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(pnBase)).Children(func() {
		pnSidebar(v, nav)
		pnPage("overview", func() { pnRangeHeader(v, nav) }, func() { pnActivityNav(v, nav) })
	})
}

const yearOfActivity = "近一年活跃度，67 天有用量"

// day is where the square of a day is, counted back from today.
func (w activityWindow) day(back int) ui.Point {
	w.t.Helper()
	chart, ok := w.Find(yearOfActivity)
	if !ok {
		w.t.Fatal("no activity", w.Texts())
	}
	h := heat{days: pnWholeWeeks(overviewDays())}
	i, sc := len(h.days)-1-back, h.scale(chart.W)
	return ui.Point{X: chart.X + pnAxisRoom + (float32(i/pnDaysInWeek-sc.skip)+.4)*sc.pitch, Y: chart.Y + (float32(i%pnDaysInWeek)+.4)*sc.row}
}

func (w activityWindow) reads(want string) {
	w.t.Helper()
	w.Frame()
	if text := strings.Join(w.Texts(), " "); !strings.Contains(text, want) {
		w.t.Errorf("the activity does not say %q: %s", want, text)
	}
}

func TestADayOfTheActivityOpens(t *testing.T) {
	for _, from := range []timeRange{{}, lastDays(7), {Period: periodMonth}, hourSpanOf(-9, 3, 7)} {
		w := openActivity(t, Selection{Subscription: "claude", timeRange: from})
		w.clickOn(w.day(16)) // long before the range
		if want := (Selection{Subscription: "claude", timeRange: daySpanOf(-16, -16)}); w.last() != want {
			t.Fatalf("a day leads to %+v, not to %+v", w.last(), want)
		}
		w.clickOn(w.day(25)) // and on to another one
		if w.picked() != daySpanOf(-25, -25) {
			t.Fatal(w.picked())
		}
		w.backs(t, "12/06", daySpanOf(-16, -16))
		if w.backs(t, from.title(from.at(overviewNow), overviewNow), from); w.wayOut() != "" {
			t.Error("there is a way on to", w.wayOut())
		}
		w.onlyRanges(t)
	}
}

func TestTodayInTheActivityIsWhatTheHeaderCallsToday(t *testing.T) {
	w := openActivity(t, Selection{timeRange: lastDays(7)})
	w.clickOn(w.day(0))
	if w.picked() != (timeRange{}) {
		t.Fatal(w.picked())
	}
}

// A day without use and the one that shows lead nowhere, and the pointer says so.
func TestThePointerTellsWhichDaysOpen(t *testing.T) {
	yesterday := timeRange{Period: periodYesterday}
	for _, c := range []struct {
		on    timeRange
		back  int
		opens bool
	}{
		{timeRange{}, 1, true}, {timeRange{}, 3, false}, {timeRange{}, 0, false}, {timeRange{}, 200, false},
		{yesterday, 1, false}, {daySpanOf(-1, -1), 1, false}, {yesterday, 0, true}, {lastDays(7), 0, true}, {hourSpanOf(-1, 9, 10), 1, true},
	} {
		w := openActivity(t, Selection{timeRange: c.on})
		at, asked := w.day(c.back), len(w.went)
		w.MoveTo(at)
		w.Frame()
		if got := w.Cursor() == s.CursorPointer; got != c.opens {
			t.Errorf("%v: %d days back the pointer promises a click: %v", c.on, c.back, got)
		}
		if w.clickOn(at); (len(w.went) > asked) != c.opens {
			t.Errorf("%v: %d days back a click leads to %v", c.on, c.back, w.went[asked:])
		}
	}
}

func TestOnlyAClickOnOneDayOpensIt(t *testing.T) {
	w := openActivity(t, Selection{timeRange: lastDays(7)})
	asked := len(w.went)
	w.dragOver(w.day(16), w.day(15))
	w.dragOver(w.day(16), ui.Point{X: w.day(16).X, Y: 600})
	w.RightClickAt(w.day(16))
	if len(w.went) != asked {
		t.Fatal("a drag or another button led to", w.went[asked:])
	}
	// Both days have been open, so each shows at once under the second press.
	w.clickOn(w.day(16))
	w.clickOn(w.day(1))
	w.Advance(pnTurnPause)
	asked = len(w.went)
	w.ClickAt(w.day(16))
	w.Advance(150 * time.Millisecond)
	w.ClickAt(w.day(15))
	if len(w.went) != asked+1 || w.picked() != daySpanOf(-16, -16) {
		t.Fatal("a double click led to", w.went[asked:])
	}
}

func TestADayIsReadAsItOpensAndAsFiguresCome(t *testing.T) {
	w := openActivity(t, Selection{})
	w.MoveTo(w.day(16))
	w.reads("12/06 周日 200.0M")
	w.clickOn(w.day(16))
	w.reads("12/06 周日 200.0M")
	w.arrive(w.last(), 9)
	w.Advance(gateRest + time.Second)
	if w.shown() != 9 {
		t.Fatal("the figures did not come")
	}
	w.reads("12/06 周日 200.0M")
	w.MoveTo(away)
	w.reads("连续")
}

// tabTo brings the keyboard to the activity.
func (w activityWindow) tabTo() {
	w.t.Helper()
	for range 40 {
		if w.focused() == yearOfActivity {
			return
		}
		w.Key(0, ui.KeyTab)
		w.Frame()
	}
	w.t.Fatal("the keyboard does not come to the activity")
}

// steps goes on by keys, and has the day read out where they end.
func (w activityWindow) steps(want string, keys ...ui.Key) {
	w.t.Helper()
	for _, key := range keys {
		w.Key(0, key)
	}
	w.reads(want)
	if a, _ := w.AccessNamed(yearOfActivity); a.Role != ui.RoleButton || a.Description == "" || !strings.HasPrefix(a.Value, want) {
		w.t.Errorf("a screen reader hears %+v", a)
	}
}

func TestTheKeyboardReadsTheDays(t *testing.T) {
	w := openActivity(t, Selection{})
	w.tabTo()
	w.steps("12/22 周二")
	w.steps("12/22 周二", ui.KeyRight, ui.KeyDown) // there is nothing after today
	w.steps("12/21 周一", ui.KeyUp)
	w.steps("12/14 周一", ui.KeyLeft)
	w.steps("12/21 周一", ui.KeyRight)
	for range pnHeatWeeks {
		w.Key(0, ui.KeyLeft)
	}
	h := heat{days: pnWholeWeeks(overviewDays())}
	chart, _ := w.Find(yearOfActivity)
	if first := h.days[h.scale(chart.W).skip*pnDaysInWeek].At; !heatDay.Peek().Equal(first) {
		t.Errorf("the keyboard ends at %v, not at %v", heatDay.Peek(), first)
	}
	w.Key(ui.Shift, ui.KeyTab)
	w.reads("连续")
}

func TestTheKeyboardOpensADay(t *testing.T) {
	w := openActivity(t, Selection{})
	w.tabTo()
	w.steps("12/19 周六", ui.KeyUp, ui.KeyUp, ui.KeyUp)
	asked := len(w.went)
	if w.Key(0, ui.KeyEnter); len(w.went) != asked {
		t.Fatal("a day without use leads to", w.picked())
	}
	w.steps("12/20 周日", ui.KeyDown)
	if w.Key(0, ui.KeyEnter); w.picked() != daySpanOf(-2, -2) {
		t.Fatal(w.picked())
	}
	w.answer()
	w.Advance(pnTurnPause)
	if w.focused() != yearOfActivity {
		t.Errorf("the keyboard went on to %q", w.focused())
	}
	w.steps("12/13 周日", ui.KeyLeft) // and goes on from there
}

// Without a place to go to, the activity only tells.
func TestTheActivityAloneTakesNoClick(t *testing.T) {
	v := heatScreen()
	stillLogo(t)
	tt := ui.NewTesterWith(func() {
		pnMoves.turn("activity")
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() { pnActivity(v) })
	}, 712, 300, ui.TesterOptions{Now: overviewNow})
	defer tt.Close()
	settle(t, tt)
	if slices.ContainsFunc(tt.AccessAll(), func(a ui.AccessInfo) bool { return a.Role == ui.RoleButton || a.Focusable }) {
		t.Error("it takes a click or the keyboard")
	}
}

func TestADayEndsWhereTheNextOneBegins(t *testing.T) {
	today := overviewDays()[overviewSpan-1].At
	if got := dayRange(today, overviewNow); got != (timeRange{}) {
		t.Error("today is", got)
	}
	for _, back := range []int{1, 30, 80} {
		day := overviewDays()[overviewSpan-1-back].At
		if at := dayRange(day, overviewNow).at(overviewNow); !at.from.Equal(day) || !at.until.Equal(day.AddDate(0, 0, 1)) {
			t.Errorf("%v is %v", day, at)
		}
	}
}
