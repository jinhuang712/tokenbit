package pages

import (
	"fmt"
	"strings"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// wayOut is what the button that leads back is called, empty without one.
func (w *gatedWindow) wayOut() string {
	for _, a := range w.AccessAll() {
		for _, lead := range []string{"返回：", "Back: "} {
			if name, ok := strings.CutPrefix(a.Name, lead); ok && a.Role == ui.RoleButton {
				return name
			}
		}
	}
	return ""
}

func (w *gatedWindow) backs(t *testing.T, to string, want timeRange) {
	t.Helper()
	if got := w.wayOut(); got != to {
		t.Fatalf("the way back leads to %q, not to %q", got, to)
	}
	w.Advance(pnTurnPause)
	if w.press(t, "返回："+to); w.picked() != want {
		t.Fatalf("%s is %v, not %v", to, w.picked(), want)
	}
}

func TestEachStepIntoAChartHasAWayBack(t *testing.T) {
	week, day := lastDays(7), daySpanOf(-4, -4)
	for _, page := range []string{"", "models"} {
		w := openRange(t, Selection{timeRange: week})
		if w.wayOut() != "" {
			t.Fatal("there is a way back to", w.wayOut())
		}
		w.clickOn(w.theChart(t, "近 7 天")(2))
		w.clickOn(w.theChart(t, "12/18 每小时用量")(9))
		w.load(Selection{Page: page, timeRange: w.picked()})
		w.backs(t, "12/18", day)
		w.backs(t, "近 7 天", week)
		if w.wayOut() != "" || w.last().Page != page {
			t.Fatal("the last step leads on to", w.wayOut(), w.last())
		}
	}
	// So has a stretch that was dragged, on top of a day.
	w := openRange(t, Selection{timeRange: week})
	w.dragOver(w.theChart(t, "近 7 天")(1), w.theChart(t, "近 7 天")(3))
	stretch := w.picked()
	w.clickOn(w.theChart(t, "12/17 至 12/19")(1))
	w.backs(t, "12/17 至 12/19", stretch)
	w.backs(t, "近 7 天", week)
}

// The chart of one hour leads back as before, and so does the button after it.
func TestTheChartAndTheButtonShareTheWayBack(t *testing.T) {
	w := openRange(t, Selection{timeRange: lastDays(7)})
	w.clickOn(w.theChart(t, "近 7 天")(2))
	w.clickOn(w.theChart(t, "12/18 每小时用量")(9))
	w.clickOn(w.theChart(t, "12/18 09:00–10:00")(0))
	if w.picked() != daySpanOf(-4, -4) {
		t.Fatal(w.picked())
	}
	w.backs(t, "近 7 天", lastDays(7))
}

func TestTheWayBackLivesThroughNewFiguresAndPages(t *testing.T) {
	w := openRange(t, Selection{timeRange: lastDays(7)})
	w.clickOn(w.theChart(t, "近 7 天")(2))
	day := w.last()
	for n := range int64(3) {
		w.MoveTo(away)
		w.arrive(day, 10+n)
		w.Advance(gateRest + time.Second)
		if w.shown() != 10+n || w.wayOut() != "近 7 天" {
			t.Fatalf("after refresh %d the way back leads to %q", n, w.wayOut())
		}
	}
	w.goes(t, "报告")
	if w.wayOut() != "" {
		t.Error("the report leads back to", w.wayOut())
	}
	w.goes(t, "配置", "Claude", "模型分析")
	w.backs(t, "近 7 天", lastDays(7))
}

// A range that was picked otherwise has no part in the way through a chart.
func TestAnotherRangeHasNoWayBack(t *testing.T) {
	for _, picks := range [][]string{{"账期"}, {"近 7 天"}, {"常用时间", "昨天"}, {"常用时间", "上一时段"}} {
		w := openRange(t, Selection{timeRange: lastDays(7)})
		w.clickOn(w.theChart(t, "近 7 天")(2))
		if w.goes(t, picks...); w.wayOut() != "" {
			t.Errorf("after %v there is a way back to %q", picks, w.wayOut())
		}
	}
	w := openRange(t, Selection{timeRange: lastDays(7)})
	w.clickOn(w.theChart(t, "近 7 天")(2))
	if w.load(Selection{timeRange: lastDays(30)}); w.wayOut() != "" {
		t.Error("a range from elsewhere leads back to", w.wayOut())
	}
}

// The range that a page opened with by itself is no choice after the way back
// either, but one that was chosen stays chosen.
func TestTheWayBackTellsAChoiceFromAnUsualRange(t *testing.T) {
	usual := Selection{Page: "models", timeRange: lastDays(7)}
	for _, c := range []struct {
		name   string
		picks  func()
		clicks []int // on days, each before the figures of the one before
		want   timeRange
	}{
		{"usual", func() {}, []int{-4}, timeRange{}},
		{"chosen", func() { pnTime.kept.pick(lastDays(7)) }, []int{-4}, lastDays(7)},
		{"usual, two clicks", func() {}, []int{-4, -3}, timeRange{}},
		{"chosen, two clicks", func() { pnTime.kept.pick(lastDays(7)) }, []int{-4, -3}, lastDays(7)},
	} {
		newTime(t)
		v := &Screen{Now: overviewNow, Select: usual}
		nav := func(sel Selection) {
			v.Going = &sel
			pnTime.kept.note(sel) // as the sidebar does
		}
		ui.NewTester(func() {
			pnTime.kept.note(usual)
			c.picks()
			for _, day := range c.clicks {
				pnTime.into(v, nav, daySpanOf(day, day))
			}
			pnTime.backOut(v, nav)
		}, 100, 100).Close()
		if v.Going.timeRange != lastDays(7) || pnTime.kept.rangeOf("") != c.want {
			t.Errorf("%s: back at %v, and the overview opens with %v", c.name, v.Going.timeRange, pnTime.kept.rangeOf(""))
		}
	}
}

func TestTheWayBackNamesItsRange(t *testing.T) {
	month := func(back int) timeRange { return timeRange{Period: periodMonth, Back: back} }
	for from, want := range map[timeRange][2]string{
		{}: {"今天", "Today"}, {Period: periodYesterday}: {"昨天", "Yesterday"}, lastDays(30): {"近 30 天", "Last 30 days"},
		month(0): {"本账期", "This cycle"}, month(1): {"上一账期", "Last cycle"}, month(2): {"更早的账期", "An earlier cycle"},
		lastSeconds(5 * secondsPerHour): {"最近 5小时", "Last 5 hours"}, hourSpanOf(-4, 9, 12): {"12/18 09:00–12:00", "Dec 18, 09:00–12:00"},
	} {
		for i, text := range want {
			inEnglish.Store(i == 1)
			if got := (way{from: from}).title(overviewNow); strings.ReplaceAll(got, " ", "") != strings.ReplaceAll(text, " ", "") {
				t.Errorf("%v is %q, not %q", from, got, text)
			}
		}
		inEnglish.Store(false)
	}
}

func TestADoubleClickOnTheButtonGoesBackOnce(t *testing.T) {
	w := openRange(t, Selection{timeRange: lastDays(7)})
	w.clickOn(w.theChart(t, "近 7 天")(2))
	w.clickOn(w.theChart(t, "12/18 每小时用量")(9))
	w.Advance(pnTurnPause)
	at, asked := w.middle(t, "返回：12/18"), len(w.went)
	w.ClickAt(at)
	w.Advance(150 * time.Millisecond)
	w.ClickAt(at) // the button to the week is there already
	if len(w.went) != asked+1 || w.picked() != daySpanOf(-4, -4) {
		t.Fatal("two clicks led to", w.went[asked:])
	}
	w.Advance(pnTurnPause)
	if w.ClickAt(at); w.picked() != lastDays(7) {
		t.Fatal("a click of its own led to", w.picked())
	}
}

// The way back need not wait for the figures of a click that was a mistake.
func TestTheWayBackIsThereBeforeTheFigures(t *testing.T) {
	w := openRange(t, Selection{timeRange: lastDays(7)})
	w.Advance(pnTurnPause)
	w.ClickAt(w.theChart(t, "近 7 天")(2))
	w.Advance(pnTurnPause)
	if w.gate.View.Peek().Going == nil {
		t.Fatal("the figures are there")
	}
	if w.ClickAt(w.middle(t, "返回：近 7 天")); w.picked() != lastDays(7) || w.wayOut() != "" {
		t.Fatal(w.picked(), w.wayOut())
	}
}

func TestTheKeyboardGoesBack(t *testing.T) {
	w := openRange(t, Selection{timeRange: lastDays(7)})
	w.press(t, "常用时间")
	w.Key(0, ui.KeyEscape)
	w.clickOn(w.theChart(t, "近 7 天")(2))
	w.clickOn(w.theChart(t, "12/18 每小时用量")(9))
	w.Advance(pnTurnPause)
	if err := w.Focus("返回：12/18"); err != nil {
		t.Fatal(err)
	}
	w.Key(ui.Shift, ui.KeyTab)
	w.Key(0, ui.KeyTab)
	for _, step := range []struct {
		want  timeRange
		focus string
	}{{daySpanOf(-4, -4), "返回：近 7 天"}, {lastDays(7), "常用时间"}} {
		w.Key(0, ui.KeyEnter)
		w.answer()
		w.Advance(pnTurnPause)
		if w.picked() != step.want || w.focused() != step.focus {
			t.Fatalf("Enter led to %v with the focus on %q", w.picked(), w.focused())
		}
	}
}

// The head has room for the way back beside the longest times, in the smallest
// window of each system.
func TestTheHeadHoldsTheWayBack(t *testing.T) {
	t.Cleanup(func() { inEnglish.Store(false) })
	hours := []timeRange{hourSpanOf(-4, 9, 10), hourSpanOf(-5, 20, 30), hourSpanOf(-400, 9, 10), hourSpanOf(-400, 20, 24), daySpanOf(-400, -390)}
	for _, english := range []bool{false, true} {
		inEnglish.Store(english)
		for system, buttons := range systemButtons {
			for _, page := range []string{"", "models"} {
				for _, r := range hours {
					w := openRange(t, Selection{Page: page})
					w.Resize(float32(Narrowest(system)), MinHeight)
					w.SetTitleBar(buttons)
					pnTime.ways = []way{{from: lastDays(7), to: r}}
					w.load(Selection{Page: page, timeRange: r})
					noted := *w.gate.View.Peek()
					noted.Notice = "gap"
					w.gate.View.Set(&noted)
					w.Frame()
					name := fmt.Sprintf("%q on %s in English %v at %v", page, system, english, r)
					if w.wayOut() == "" {
						t.Fatal("no way back", name)
					}
					checkTexts(t, name, w.Tester, buttons)
					period, _ := w.Find(pnPeriods[2].name.String())
					if end := float32(Narrowest(system)) - max(buttons.Right+pnButtonGap, pnPageSide); period.X+period.W > end {
						t.Errorf("%s: the switch ends at %v, beyond %v", name, period.X+period.W, end)
					}
				}
			}
		}
	}
}

// The end of a range leaves out the day that its start has, but not to a reader
// that does not see it.
func TestTheBarSaysADayOnce(t *testing.T) {
	for _, c := range []struct {
		r           timeRange
		shows, says string
	}{
		{hourSpanOf(-4, 9, 10), "10:00", "结束时间 12/18 10:00"},
		{hourSpanOf(-4, 20, 24), "24:00", "结束时间 12/18 24:00"},
		{hourSpanOf(-4, 20, 30), "12/19 06:00", "结束时间 12/19 06:00"},
		{hourSpanOf(-4, 0, 10), "12/18 10:00", "结束时间 12/18 10:00"},
		{hourSpanOf(-4, 9, 33), "12/19 09:00", "结束时间 12/19 09:00"},
		{hourSpanOf(-400, 20, 30), "11/18 06:00", "结束时间 2025/11/18 06:00"},
		{daySpanOf(-4, -4), "12/18", "结束时间 12/18"},
		{lastDays(7), "现在", "结束时间 现在"},
	} {
		w := openRange(t, Selection{timeRange: c.r})
		if !w.HasExactText(c.shows) || !w.HasExactText(c.says) {
			t.Errorf("%v shows %q", c.r, w.Texts())
		}
	}
}

// A time that is only told has no ground, unlike one that opens a panel.
func TestATimeThatIsOnlyToldLooksSo(t *testing.T) {
	ground := func(v *Screen, name string) s.Color {
		tt := openOverview(t, v).Tester
		settle(t, tt)
		at, ok := tt.Find(name)
		if !ok {
			t.Fatal("no", name, tt.Texts())
		}
		got := tt.Image().RGBAAt(int(at.X)-3, int(at.Center().Y))
		return s.RGBA(got.R, got.G, got.B, 1)
	}
	if got := ground(ledgerScreen(), "现在"); !near(plain(got), plain(pnBase)) {
		t.Error("the time of the ledger lies on", got)
	}
	if got := ground(reportScreen(), "现在"); !near(plain(got), plain(pnBase)) {
		t.Error("the time of the report lies on", got)
	}
	if got := ground(heatScreen(), "现在"); !near(plain(got), plain(pnTrack)) {
		t.Error("the time of the overview lies on", got)
	}
}
