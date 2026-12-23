package pages

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestDaysArePickedOnTheChart(t *testing.T) {
	w := openRange(t, Selection{})
	chart, ok := w.Find("近 30 天每日用量，最高 " + highestDay(overviewDays()))
	if !ok {
		t.Fatal(w.Texts())
	}
	scale := scaleDays(chart, 30, pnPlotHeight)
	at := func(day int) ui.Point { return ui.Point{X: scale.x(float32(day)), Y: chart.Y + 20} }
	drag := func(from, to ui.Point) {
		w.Drag(from, to)
		w.answer()
	}
	drag(at(14), at(20))
	if want := daySpanOf(-15, -9); w.picked() != want {
		t.Fatal(w.picked(), want)
	}
	// A handle moves its side of the band.
	left, right := scale.edges(litDays{from: 14, to: 21})
	drag(ui.Point{X: right, Y: at(0).Y}, at(24))
	if want := daySpanOf(-15, -5); w.picked() != want {
		t.Fatal(w.picked(), want)
	}
	asked := len(w.went)
	w.ClickAt(ui.Point{X: left, Y: at(0).Y})
	if len(w.went) != asked {
		t.Fatal("a click on a handle went to", w.picked())
	}
	// A click takes one day, and a second one lifts it.
	w.ClickAt(at(10))
	w.answer()
	if want := daySpanOf(-19, -19); w.picked() != want {
		t.Fatal(w.picked(), want)
	}
	w.ClickAt(at(10))
	w.answer()
	if w.picked() != (timeRange{}) {
		t.Fatal(w.picked())
	}
}

func highestDay(days []point) string {
	days = days[len(days)-30:]
	top, i := pnTop(days)
	return days[i].At.Format("01/02") + " " + pnTotal(top)
}

func TestPickedRangeGoesAlongToTheModels(t *testing.T) {
	picked := daySpanOf(-15, -9)
	for _, c := range []struct {
		from timeRange
		want timeRange
	}{{timeRange{}, lastDays(7)}, {lastDays(7), lastDays(7)}, {picked, picked}} {
		if got := (Selection{timeRange: c.from}).carried("models"); got != c.want {
			t.Error(c.from, got)
		}
	}
	if got := (Selection{Page: "models", timeRange: lastDays(7)}).carried(""); got != (timeRange{}) {
		t.Error(got)
	}
	if got := (Selection{Page: "report"}).carried("models"); got != lastDays(7) {
		t.Error(got)
	}
}
