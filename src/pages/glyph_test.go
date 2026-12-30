package pages

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/tokenbit/src/index"
)

// An icon that is missing leaves its room empty without a word, so the window
// is looked at.
func TestEveryPlotTitleStandsBehindItsIcon(t *testing.T) {
	overview := charted(&Screen{
		Now: overviewNow, From: index.Midnight(overviewNow), Until: overviewNow, Days: overviewDays(),
		Windows: []Allowance{left("claude", "claude", "one", 300, 40)},
	})
	for _, page := range []struct {
		view   *Screen
		titles []string
	}{
		{overview, []string{"每小时用量", "活跃度", "当前额度"}},
		{charted(subscriptionScreen()), []string{"当前额度", "每小时用量"}},
		{modelsScreen(t), []string{"每日用量"}},
		{speedScreen(t), []string{"每日速度"}},
		{ledgerScreen(), []string{"本期额度"}},
		{reportScreen(), []string{"每日估值"}},
	} {
		forgetScroll(t)
		w := openPage(t, page.view)
		for _, title := range page.titles {
			at := visiblePlotTitle(t, w, title)
			img := w.Image()
			left := float32(pnSideWidth + pnPageSide)
			if !nearPt(at.X, left+pnTitleIcon+pnTitleGap) {
				t.Errorf("%s starts at %v", title, at.X)
			}
			drawn, middle := 0, int(at.Center().Y)
			for y := middle - pnTitleIcon/2; y <= middle+pnTitleIcon/2; y++ {
				for x := int(left); x < int(left)+pnTitleIcon; x++ {
					if !near(img.RGBAAt(x, y), plain(pnBase)) {
						drawn++
					}
				}
			}
			if drawn == 0 {
				t.Error("no icon before", title)
			}
		}
	}
}

func visiblePlotTitle(t *testing.T, w refreshed, title string) ui.Rect {
	t.Helper()
	at, ok := w.Find(title)
	if !ok {
		t.Fatal("no", title)
	}
	if below := at.Y + at.H + pnTitleIcon - WindowHeight; below > 0 { // the quotas stand last
		w.Scroll(ui.Point{X: WindowWidth - 8, Y: 300}, 0, below)
		settle(t, w.Tester)
		at, _ = w.Find(title)
	}
	if at.Y < 0 || at.Y+at.H > WindowHeight {
		t.Fatal(title, "is not in sight", at)
	}
	return at
}
