package pages

import (
	"math"
	"testing"
)

func TestZoomSteps(t *testing.T) {
	for pct, want := range map[int]int{
		-10: 100, 0: 100, 1: 80, 79: 80, 80: 80, 84: 80, 85: 80, 86: 90, 100: 100, 104: 100, 117: 110, 118: 125,
		137: 125, 138: 150, 160: 150, 190: 200, 200: 200, 201: 200, math.MaxInt: 200, math.MinInt: 100,
	} {
		if got := NormalizeZoomPercent(pct); got != want {
			t.Errorf("%d%% is %d%%, not %d%%", pct, got, want)
		}
	}
	at := 80
	for _, want := range []int{90, 100, 110, 125, 150, 175, 200, 200} {
		if at = StepZoomPercent(at, 1); at != want {
			t.Fatalf("up to %d%%, not %d%%", at, want)
		}
	}
	for _, want := range []int{175, 150, 125, 110, 100, 90, 80, 80} {
		if at = StepZoomPercent(at, -1); at != want {
			t.Fatalf("down to %d%%, not %d%%", at, want)
		}
	}
	if got := StepZoomPercent(0, 1); got != 110 {
		t.Error("from no zoom up to", got)
	}
	if got := StepZoomPercent(125, 0); got != 125 {
		t.Error("no step leads to", got)
	}
	if got := ZoomFactor(125); got != 1.25 {
		t.Error("125% is", got)
	}
}

func TestTheSmallestWindowZooms(t *testing.T) {
	nan := float32(math.NaN())
	for _, c := range []struct {
		system        string
		zoom          float32
		width, height int
	}{
		{"darwin", 1, 980, 665}, {"darwin", .8, 784, 532}, {"darwin", .9, 882, 599}, {"darwin", 1.1, 1078, 732},
		{"darwin", 1.25, 1225, 832}, {"darwin", 1.5, 1470, 998}, {"darwin", 2, 1960, 1330},
		{"darwin", 0, 980, 665}, {"darwin", -1, 980, 665}, {"darwin", nan, 980, 665}, {"linux", 1.25, 1225, 832},
		{"windows", 1, 1106, 665}, {"windows", .8, 913, 532}, {"windows", 1.25, 1348, 832}, {"windows", 1.5, 1590, 998}, {"windows", 0, 1106, 665},
	} {
		if width, height := MinWindowSize(c.system, c.zoom); width != c.width || height != c.height {
			t.Errorf("%s at %v: %d by %d, not %d by %d", c.system, c.zoom, width, height, c.width, c.height)
		}
	}
	for _, system := range []string{"darwin", "windows", "linux"} {
		if width, _ := MinWindowSize(system, 1); width != Narrowest(system) {
			t.Errorf("%s: %d at 100%%, but %d", system, width, Narrowest(system))
		}
	}
}
