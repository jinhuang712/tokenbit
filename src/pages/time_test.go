package pages

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/tokenbit/src/index"
)

// newTime forgets what was picked in another test.
func newTime(t *testing.T) {
	t.Helper()
	was := pnTime
	pnTime = newTimePicker()
	t.Cleanup(func() { pnTime = was })
}

// openRange shows a page with the time bar behind a gate that gets its
// figures at once.
func openRange(t *testing.T, sel Selection) *gatedWindow {
	t.Helper()
	newTime(t)
	w := openWindow(t)
	w.load(sel)
	return w
}

func (w *gatedWindow) load(sel Selection) {
	w.gate.Open(sel)
	w.answer()
}

// answer brings the figures of the page that was asked for last.
func (w *gatedWindow) answer() {
	w.Frame()
	sel := w.went[len(w.went)-1]
	at := sel.at(overviewNow)
	v := &Screen{Select: sel, Found: found("chatgpt", "claude"), Now: overviewNow, From: at.from, Until: at.until, Days: overviewDays(), Total: stats{Requests: 1, Token: 1}}
	w.gate.Arrive(charted(v))
	w.Frame()
}

func (w *gatedWindow) press(t *testing.T, name string) {
	t.Helper()
	w.Frame()
	asked := len(w.went)
	if strings.HasSuffix(name, " ") { // the day of a label with its figure
		if i := slices.IndexFunc(w.Texts(), func(s string) bool { return strings.HasPrefix(s, name) }); i >= 0 {
			name = w.Texts()[i]
		}
	}
	if err := w.Click(name); err != nil {
		t.Fatal(err)
	}
	w.Frame()
	if len(w.went) > asked {
		w.answer()
	}
}

func (w *gatedWindow) picked() timeRange { return w.went[len(w.went)-1].timeRange }

func TestUsualRangesOpenFromTheBar(t *testing.T) {
	w := openRange(t, Selection{})
	w.press(t, "常用时间")
	if !w.HasText("快速选择") || w.HasText("最近使用") {
		t.Fatal(w.Texts())
	}
	w.press(t, "昨天")
	if w.picked() != (timeRange{Period: periodYesterday}) || w.HasText("快速选择") {
		t.Fatal(w.picked(), w.Texts())
	}
	if !w.HasText("开始时间 12/21") || !w.HasText("结束时间 12/21") {
		t.Fatal(w.Texts())
	}
	w.press(t, "常用时间")
	w.press(t, "上一时段")
	w.press(t, "上一时段")
	if want := daySpanOf(-3, -3); w.picked() != want || !w.HasText("快速选择") {
		t.Fatal(w.picked(), want)
	}
	if len(pnTime.used) != 1 {
		t.Fatal("the ranges on the way are kept", pnTime.used)
	}
	w.press(t, "上一账期")
	if w.picked() != (timeRange{Period: periodMonth, Back: 1}) {
		t.Fatal(w.picked())
	}
}

func TestUsualRangesSayPeriodInEnglish(t *testing.T) {
	english(t)
	w := openRange(t, Selection{})
	for name, want := range map[string]timeRange{"This period": {Period: periodMonth}, "Last period": {Period: periodMonth, Back: 1}} {
		w.press(t, "Common ranges")
		w.press(t, name)
		if w.picked() != want {
			t.Error(name, w.picked())
		}
	}
}

// daySpanOf is a range of whole days, counted from today.
func daySpanOf(from, last int) timeRange {
	day := index.Midnight(overviewNow)
	return span{day.AddDate(0, 0, from), day.AddDate(0, 0, last+1)}.custom(overviewNow)
}

func TestTypedCountsNameARange(t *testing.T) {
	w := openRange(t, Selection{})
	w.press(t, "常用时间")
	pnTime.quick.count.Set("0")
	w.press(t, "应用")
	if len(w.went) != 1 {
		t.Fatal("a count of zero went to", w.picked())
	}
	pnTime.quick.count.Set("")
	if err := w.Focus("数量"); err != nil {
		t.Fatal(err)
	}
	w.Type("36")
	w.press(t, "小时")
	w.press(t, "应用")
	if w.picked() != lastSeconds(36*secondsPerHour) || !w.HasText("开始时间 36 小时前") {
		t.Fatal(w.picked(), w.Texts())
	}
	w.press(t, "开始时间 36 小时前")
	if !w.HasText("相对时间") || pnTime.back.count.Peek() != "36" || pnTime.back.unit.Peek() != "h" {
		t.Fatal(w.Texts())
	}
	w.press(t, "周")
	pnTime.back.count.Set("2")
	w.press(t, "应用")
	if w.picked().From != -2*secondsPerWeek || !w.HasText("相对时间") {
		t.Fatal(w.picked())
	}
}

func TestOpenPanelHoldsNewFigures(t *testing.T) {
	w := openRange(t, Selection{})
	w.press(t, "常用时间")
	w.arrive(Selection{}, 7)
	w.Advance(gateLongest + gateRest)
	if w.shown() == 7 {
		t.Fatal("figures replaced the open panel")
	}
	w.Key(0, ui.KeyEscape)
	w.Advance(gateRest + time.Second)
	if w.shown() != 7 {
		t.Fatal("figures did not show after the panel closed")
	}
}

// The panel grows with its words, which are longer in English.
func TestCountFitsThePanelInEnglish(t *testing.T) {
	inEnglish.Store(true)
	t.Cleanup(func() { inEnglish.Store(false) })
	w := openRange(t, Selection{})
	fits := func() {
		t.Helper()
		panel, _ := w.Find("Time range")
		button, ok := w.Find("Apply")
		if !ok || button.X+button.W > panel.X+panel.W-pnPanelPad+1 {
			t.Errorf("the button ends at %.0f, the panel at %.0f", button.X+button.W, panel.X+panel.W)
		}
	}
	w.press(t, "Common ranges")
	fits()
	w.press(t, "From Dec 22")
	w.press(t, "Time ago")
	fits()
}
