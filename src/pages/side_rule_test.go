package pages

import (
	"image"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/tokenbit/src/index"
)

func TestALinePartsTheSidebarFromAFarPage(t *testing.T) {
	for _, c := range []struct{ width, zoom, want float32 }{
		{leastWidth, 1, 0}, {WindowWidth, 1, 0}, {1746, 1.25, 0}, {1444, 1, 0},
		{1572, 1, pnRuleAlpha / 2}, {1700, 1, pnRuleAlpha}, {1746, 1, pnRuleAlpha}, {2560, 1, pnRuleAlpha},
	} {
		if got := pnRuleStrength(c.width / c.zoom); !nearFraction(got, c.want) {
			t.Errorf("%v wide at %v: %v, not %v", c.width, c.zoom, got, c.want)
		}
	}
}

func nearFraction(a, b float32) bool { return max(a, b)-min(a, b) < 1e-3 }

// ruleScreens are a page with the widest column and one with a narrower.
func ruleScreens() map[string]*Screen {
	return map[string]*Screen{
		"overview": charted(&Screen{Found: found("claude", "chatgpt"), Now: overviewNow, From: index.Midnight(overviewNow), Until: overviewNow, Days: overviewDays()}),
		"settings": configScreen(),
	}
}

func openRuled(t *testing.T, v *Screen, width, height, zoom float32) *ui.Tester {
	t.Helper()
	stillLogo(t)
	forgetFocus(t)
	tt := ui.NewTesterWith(func() { panel(v, func(Selection) {}, func(string) {}) }, width, height, ui.TesterOptions{Now: pnNow(v)})
	t.Cleanup(tt.Close)
	tt.SetZoom(zoom)
	settle(t, tt)
	return tt
}

// The line runs from the top of the window to its foot, a point wide, and is as
// strong beside the settings, whose column is narrower.
func TestTheLineOfTheSidebarIsTheSameOnEveryPage(t *testing.T) {
	const high = 1129
	lit := plain(pnRule.Mix(pnBase, 1-pnRuleAlpha))
	for name, v := range ruleScreens() {
		for _, c := range []struct {
			width, zoom float32
			shows       bool
		}{{WindowWidth, 1, false}, {1746, 1.25, false}, {1746, 1, true}, {2560, 1, true}} {
			img := openRuled(t, v, c.width, high, c.zoom).Image()
			end := int(pnSideWidth * c.zoom)
			for _, y := range []int{0, high / 2, high - 1} {
				want := plain(pnBase)
				if c.shows {
					want = lit
				}
				if got := img.RGBAAt(end-1, y); !near(got, want) {
					t.Errorf("%s, %v wide at %v: the line is %v at %d, not %v", name, c.width, c.zoom, got, y, want)
				}
				if before, after := img.RGBAAt(end-3, y), img.RGBAAt(end+1, y); !near(before, plain(pnBase)) || !near(after, plain(pnBase)) {
					t.Errorf("%s, %v wide at %v: %v and %v beside the line", name, c.width, c.zoom, before, after)
				}
			}
		}
	}
}

// The rows are as they are without the line, and it moves the window as the
// rest of the sidebar does.
func TestTheLineLeavesTheSidebarAlone(t *testing.T) {
	const high = WindowHeight
	v := sidebarScreen(Selection{Subscription: "claude"})
	narrow, wide := openRuled(t, v, WindowWidth, high, 1), openRuled(t, v, 1746, high, 1)
	a, b := narrow.Image(), wide.Image()
	for y := range high {
		for x := range pnSideWidth - 1 {
			if a.RGBAAt(x, y) != b.RGBAAt(x, y) {
				t.Fatalf("the sidebar differs at %v", image.Pt(x, y))
			}
		}
	}
	at := ui.Point{X: pnSideWidth - .5, Y: high - 150}
	wide.Press(at, 0)
	wide.Release(at)
	if wide.WindowDrags() != 1 {
		t.Error("a press on the line does not move the window")
	}
}
