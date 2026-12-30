package pages

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestCalendarMovesAnEnd(t *testing.T) {
	w := openRange(t, Selection{timeRange: lastDays(7)})
	w.press(t, "开始时间 12/16")
	w.press(t, "12/07 ")
	if want := daySpanOf(-15, 0); w.picked() != want || !w.HasText("开始时间") {
		t.Fatal(w.picked(), want)
	}
	w.press(t, "结束时间 现在")
	w.press(t, "12/13 ")
	if want := daySpanOf(-15, -9); w.picked() != want {
		t.Fatal(w.picked(), want)
	}
	if !w.HasText("12/13 24:00") {
		t.Fatal(w.Texts())
	}
	if w.HasText("12/23 没有记录") {
		t.Fatal("a day ahead can be picked")
	}
	w.press(t, "上个月")
	if !w.HasText("11 月") {
		t.Fatal(w.Texts())
	}
	w.Key(0, ui.KeyEscape)
	w.Frame()
	if w.HasText("具体时间") {
		t.Fatal("Escape did not close the panel")
	}
	if !slices.Equal(pnTime.used, []timeRange{daySpanOf(-15, -9)}) {
		t.Fatal(pnTime.used)
	}
	w.press(t, "结束时间 12/13")
	w.press(t, "现在")
	if w.picked().Until != 0 || w.HasText("具体时间") {
		t.Fatal(w.picked())
	}
}

// opensBelow opens a panel of the time bar and checks that it lies below the
// bar, whole and as large as the pages are.
func (w *gatedWindow) opensBelow(t *testing.T, part string, width, height, zoom float32) {
	t.Helper()
	w.press(t, part)
	w.Advance(time.Second) // it has come in
	bar := w.middle(t, part)
	panel, ok := w.Find("时间范围")
	if !ok || panel.X < 0 || panel.X+panel.W > width || panel.Y+panel.H > height {
		t.Fatalf("%s: the panel is at %v in %v by %v", part, panel, width, height)
	}
	const offset = 6
	if below := panel.Y - bar.Y; !nearPt(below, zoom*(pnBarHeight/2.+offset)) {
		t.Errorf("%s: the panel starts %v below the middle of the bar", part, below)
	}
	if part == "常用时间" && !nearPt(panel.W, zoom*pnQuickWidth()) {
		t.Errorf("%s: the panel is %v wide", part, panel.W)
	}
}

func TestTheTimePanelsWorkAtAnyZoom(t *testing.T) {
	zoomedWindows(func(zoom, width, height float32) {
		t.Run(fmt.Sprintf("%v in %v by %v", zoom, width, height), func(t *testing.T) {
			w := openRange(t, Selection{timeRange: lastDays(7)})
			w.SetZoom(zoom)
			w.Resize(width, height)
			w.opensBelow(t, "常用时间", width, height, zoom)
			w.press(t, "昨天")
			if w.picked() != (timeRange{Period: periodYesterday}) || w.HasText("快速选择") {
				t.Fatal("yesterday leads to", w.picked())
			}
			w.opensBelow(t, "开始时间 12/21", width, height, zoom)
			w.press(t, "12/07 ")
			if want := daySpanOf(-15, -1); w.picked() != want {
				t.Fatal("the first day leads to", w.picked(), want)
			}
			w.opensBelow(t, "结束时间 12/21", width, height, zoom)
			w.press(t, "12/13 ")
			if want := daySpanOf(-15, -9); w.picked() != want {
				t.Fatal("the last day leads to", w.picked(), want)
			}
			w.press(t, "现在")
			if w.picked().Until != 0 || w.HasText("具体时间") {
				t.Fatal("now leads to", w.picked())
			}
		})
	})
}
