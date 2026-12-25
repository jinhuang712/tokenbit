package pages

import (
	"slices"
	"testing"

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
