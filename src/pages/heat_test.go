package pages

import (
	"bytes"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/tokenbit/src/index"
)

func heatScreen() *Screen {
	return &Screen{Now: overviewNow, From: index.Midnight(overviewNow), Until: overviewNow, Days: overviewDays()}
}

func TestTheYearCountsItsDays(t *testing.T) {
	use := func(totals ...int64) (days []point) {
		for _, n := range totals {
			days = append(days, point{Total: n})
		}
		return days
	}
	for _, tc := range []struct {
		days         []point
		used, streak int
	}{
		{use(0, 0), 0, 0}, {use(1, 0, 1, 1), 3, 2}, {use(1, 1, 0), 2, 2}, {use(1, 0, 0), 1, 0},
	} {
		if used, streak := heatFacts(tc.days); used != tc.used || streak != tc.streak {
			t.Errorf("%v: %d used, %d in a row", tc.days, used, streak)
		}
	}
}

// A place in the chart is the day that is drawn there, in windows of any
// width, and the last week always shows.
func TestAPlaceInTheYearIsItsDay(t *testing.T) {
	h := heat{days: pnWholeWeeks(overviewDays())}
	last := len(h.days) - 1
	for _, width := range []float32{400, 712, 862, 1400, 2300} {
		sc := h.scale(width)
		if sc.pitch < pnHeatPitch || sc.weeks+sc.skip != pnHeatWeeks || sc.row != min(sc.pitch, pnHeatTall) {
			t.Fatal(width, sc)
		}
		for _, i := range []int{sc.skip * pnDaysInWeek, last - 9, last} {
			x := pnAxisRoom + (float32(i/pnDaysInWeek-sc.skip)+.4)*sc.pitch
			y := (float32(i%pnDaysInWeek) + .4) * sc.row
			if got := h.at(width, x, y); !got.Equal(h.days[i].At) {
				t.Errorf("%v wide: %v is not %v", width, got, h.days[i].At)
			}
		}
		for _, at := range [][2]float32{{10, 20}, {pnAxisRoom + 5, sc.height() + 12}, {width - 4, 6.4 * sc.row}} {
			if got := h.at(width, at[0], at[1]); !got.IsZero() {
				t.Errorf("%v wide: there is no day at %v, but %v", width, at, got)
			}
		}
	}
}

func TestThePointerReadsADay(t *testing.T) {
	v := heatScreen()
	v.Days[len(v.Days)-2].Tools[toolGoogle] = 5e6
	v.Days[len(v.Days)-2].Total += 5e6
	p := openOverview(t, v)
	chart, ok := p.Find("近一年活跃度，67 天有用量")
	if !ok {
		t.Fatal(p.Texts())
	}
	h := heat{days: pnWholeWeeks(v.Days)}
	over := func(back int) {
		i, sc := len(h.days)-1-back, h.scale(chart.W)
		p.MoveTo(ui.Point{X: chart.X + pnAxisRoom + (float32(i/pnDaysInWeek-sc.skip)+.4)*sc.pitch, Y: chart.Y + (float32(i%pnDaysInWeek)+.4)*sc.row})
		p.Advance(time.Second)
	}
	has := func(want ...string) {
		t.Helper()
		for _, text := range want {
			if !p.HasText(text) {
				t.Errorf("no %q in %q", text, p.Texts())
			}
		}
	}
	has("活跃", "67", "连续", "3")
	over(1)
	has("12/21 周一", "205.0M", "200.0M", "5.0M")
	if p.HasText("连续") {
		t.Error("the day does not take the place of the year")
	}
	over(2)
	has("12/20 周日", "100.0M", "Claude")
	over(3)
	has("12/19 周六", "没有记录")
	p.MoveTo(ui.Point{X: 600, Y: 20})
	p.Advance(time.Second)
	has("连续")
	stands(t, p.Tester)
}

// stands fails if anything in the window still moves.
func stands(t *testing.T, tt *ui.Tester) {
	t.Helper()
	before := bytes.Clone(tt.Image().Pix)
	drawn := tt.Stats().Frames
	tt.Advance(time.Second)
	if n := tt.Stats().Frames - drawn; n > 1 || !bytes.Equal(before, tt.Image().Pix) {
		t.Error("the window goes on drawing at rest:", n, "frames")
	}
}

// The squares grow out of their dots when the page opens. After that only
// today moves, each time that it has more.
func TestTheYearGrowsOnceAndTodayBeats(t *testing.T) {
	stillLogo(t)
	first := heatScreen()
	more := *first
	more.Days = slices.Clone(first.Days)
	more.Days[len(more.Days)-1].Total += 7
	view := ui.NewSignal(first)
	p := ui.NewTesterWith(func() {
		ui.Dynamic(func() { panel(view.Get(), func(Selection) {}, func(string) {}) })
	}, 980, 665, ui.TesterOptions{Now: overviewNow})
	defer p.Close()
	name := func(back int) string {
		return "grown " + index.Midnight(overviewNow).AddDate(0, 0, -back).Format(time.DateOnly)
	}
	old, today := name(81), name(0)
	p.Advance(200 * time.Millisecond)
	if a, b := pnMoves.at[old].shown, pnMoves.at[today].shown; a <= b || b != 0 {
		t.Fatal("the squares do not grow from the first to the last", a, b)
	}
	p.Advance(3 * time.Second)
	if pnMoves.at[today].shown != 1 || pnMoves.at["today"].shown != 1 {
		t.Fatal("the chart has not come to rest")
	}
	same := *first
	view.Set(&same)
	p.Frame()
	stands(t, p)
	view.Set(&more)
	p.Advance(300 * time.Millisecond)
	if beat := pnMoves.at["today"].shown; beat <= 0 || beat >= 1 || pnMoves.at[today].shown != 1 || pnMoves.at[old].shown != 1 {
		t.Fatal("today does not beat, or the others grow again", beat)
	}
}
