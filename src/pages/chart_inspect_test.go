package pages

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// Chart strips share one Tab stop. Looking through them need not change the range.
func TestChartKeyboardAndPin(t *testing.T) {
	w := openRange(t, Selection{timeRange: lastDays(7)})
	settle(t, w.Tester)
	v := w.gate.View.Peek()
	first, second := "查看 "+v.Line.head(0), "查看 "+v.Line.head(1)
	for range 40 {
		w.Key(0, ui.KeyTab)
		if w.focused() == first {
			break
		}
	}
	if w.focused() != first {
		t.Fatalf("focus %q, want %q", w.focused(), first)
	}
	w.Key(0, ui.KeyRight)
	if w.focused() != second {
		t.Errorf("next reading: %q", w.focused())
	}
	w.Key(0, ui.KeySpace)
	w.MoveTo(away)
	w.Advance(time.Second)
	if !w.HasExactText("Esc 收起") {
		t.Errorf("missing details: %v", w.Texts())
	}
	fresh := *v
	fresh.Now = fresh.Now.Add(time.Minute)
	w.gate.Arrive(&fresh)
	w.Advance(gateRest + time.Second)
	if !w.HasExactText("Esc 收起") || w.focused() != second {
		t.Errorf("refresh lost pin or focus %q", w.focused())
	}
	w.Key(0, ui.KeyEscape)
	w.Advance(time.Second)
	if w.HasExactText("Esc 收起") {
		t.Error("still pinned after Escape")
	}
	w.Key(0, ui.KeyRight)
	w.Key(0, ui.KeyEnter)
	if got := w.picked(); got != daySpanOf(-4, -4) {
		t.Errorf("Enter led to %+v", got)
	}
}

func TestChartPinDoesNotActivateDay(t *testing.T) {
	w := openRange(t, Selection{timeRange: lastDays(7)})
	settle(t, w.Tester)
	count := len(w.went)
	at := w.theChart(t, "近 7 天每日用量")(2)
	w.RightClickAt(at)
	w.MoveTo(away)
	w.Advance(time.Second)
	if !w.HasExactText("Esc 收起") || len(w.went) != count {
		t.Errorf("pin: %v %d", w.Texts(), len(w.went))
	}
	w.ClickAt(away)
	w.Advance(time.Second)
	if w.HasExactText("Esc 收起") {
		t.Error("still pinned outside")
	}
}
