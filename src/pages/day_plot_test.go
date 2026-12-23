package pages

import (
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestColumnKeepsItsHeight(t *testing.T) {
	day := point{Total: 100, Tools: [toolKinds]int64{70, 27, 3, 0}}
	for _, rows := range []float32{0, .6, 1, 3.4, 9.9, 14} {
		sum := 0
		for _, n := range splitRows(day.Tools[:], rows) {
			sum += n
		}
		if sum != int(rows) {
			t.Errorf("%.1f rows hold %d blocks", rows, sum)
		}
	}
	if got := splitRows(day.Tools[:], 10); !slices.Equal(got, []int{7, 3, 0, 0}) {
		t.Fatal(got)
	}
}

func TestDatesReachTheLastWeekThatFits(t *testing.T) {
	for _, c := range []struct {
		width float32
		days  int
		want  []int
	}{
		{620, 30, []int{0, 7, 14, 21, 28}}, // the last date ends a day before the edge
		{620, 29, []int{0, 7, 14, 21}},     // it would run over the edge
		{620, 1, []int{0}},
		{300, 90, []int{0, 28, 56, 84}},
	} {
		if got := scaleDays(ui.Rect{W: c.width}, c.days, 100).dates(c.days); !slices.Equal(got, c.want) {
			t.Errorf("%d days over %.0f: %v, want %v", c.days, c.width, got, c.want)
		}
	}
}
