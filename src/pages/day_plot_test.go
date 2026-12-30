package pages

import (
	"image"
	"image/color"
	"slices"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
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
	// Six close shares that all round up still keep the column's height and the largest share.
	even := []int64{8, 7, 7, 7, 7, 7}
	got := splitRows(even, 9.46)
	sum := 0
	for _, n := range got {
		sum += n
	}
	if sum != 9 || got[0] != 2 {
		t.Fatalf("six close shares: got %v (sum %d), want sum 9 with largest share 2", got, sum)
	}
}

// blockTone is how a block of a tone looks on the page.
func blockTone(t *testing.T, tone s.Color, alpha float32) color.RGBA {
	t.Helper()
	tt := ui.NewTester(func() {
		ui.Box().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(pnBase)).Draw(func(p *ui.Painter, r ui.Rect) { p.Fill(r, tone.Alpha(alpha), 0) })
	}, 20, 20)
	defer tt.Close()
	return tt.Image().RGBAAt(10, 10)
}

// The blocks of the report stay behind its lines, and those of the usage lead.
func TestBlocksOfTheReportAreQuieter(t *testing.T) {
	report, usage := reportScreen(), charted(&Screen{Select: Selection{timeRange: lastDays(7)}, Now: overviewNow, From: lastDays(7).at(overviewNow).from, Until: overviewNow, Days: overviewDays()})
	for _, c := range []struct {
		name        string
		v           *Screen
		tone        s.Color
		alpha, none float32
	}{{"report", report, subscriptionTone("claude"), .5, .8}, {"usage", usage, pnTools[toolClaude], .8, .5}} {
		p := openOverview(t, c.v)
		p.Advance(3 * time.Second)
		img, want, wrong := p.Image(), blockTone(t, c.tone, c.alpha), blockTone(t, c.tone, c.none)
		found, others := 0, 0
		for y := 60; y < img.Bounds().Dy(); y++ {
			for x := 240; x < img.Bounds().Dx(); x++ {
				switch img.RGBAAt(x, y) {
				case want:
					found++
				case wrong:
					others++
				}
			}
		}
		if found < 100 || others > 0 {
			t.Errorf("%s: %d pixels at %.1f and %d at %.1f", c.name, found, c.alpha, others, c.none)
		}
	}
}

func renderDailyPlot(t *testing.T, days []point, open int, w, h float32) (*image.RGBA, dailyPlot) {
	t.Helper()
	m := &moves{at: map[string]*move{}}
	starts := make([]time.Time, len(days))
	base := time.Date(2026, 12, 28, 0, 0, 0, 0, time.Local)
	for i := range days {
		starts[i] = base.Add(time.Duration(i) * time.Hour)
		days[i].At = starts[i]
	}
	line := timeline{starts: starts, open: open, hourly: true}
	top, _ := pnTop(days)
	tones, parts := toolBands(days)
	plot := dailyPlot{
		days: days, height: pnPlotTall, ink: pnLine,
		tones: tones, split: func(i int) []int64 { return parts[i] },
		line: line, blockAlpha: pnUsageBlocks,
	}
	plot.top, plot.tick = pnCeil(top)
	plot.rise = m.columns(line.keys("use"), plot.heights())
	var drawn dailyPlot
	tt := ui.NewTesterWith(func() {
		pnInit()
		ui.Themed(pnTheme()).Style(s.Width(w), s.Height(h), s.Background(pnBase)).Children(func() {
			ui.Box().Style(s.Width(s.Fill), s.Height(plot.height+pnPlotFoot)).Draw(func(p *ui.Painter, r ui.Rect) {
				drawn = plot.in(r)
				drawn.draw(p)
			})
		})
	}, w, h, ui.TesterOptions{Now: base.Add(23*time.Hour + 30*time.Minute)})
	defer tt.Close()
	tt.Advance(3 * time.Second)
	return tt.Image(), drawn
}

func TestLoneDayCentresItsBlockAndSkipsDotIntoOpen(t *testing.T) {
	days := make([]point, 24)
	days[1].add("codex", 350e6) // sets scale so 15:00 & 22:00 have 1–2 blocks
	days[15].add("codex", 45e6)
	days[22].add("claude", 45e6)
	days[23].add("antigravity", 140e6)

	img, d := renderDailyPlot(t, days, 23, 780, 200)
	// Isolated 15:00 block must be centred on d.x(15), with its lone dot above.
	codexSolid := blockTone(t, pnTools[toolChatGPT], pnUsageBlocks)
	x15 := d.x(15)
	band15 := ui.Rect{X: x15 - pnBlockPitch, Y: d.box.Y, W: 2 * pnBlockPitch, H: d.box.H}
	n, first, last := inks(img, band15, codexSolid)
	if n == 0 {
		t.Fatal("missing block at isolated 15:00")
	}
	mid := float32(first+last) / 2
	if mid < x15-1 || mid > x15+1 {
		t.Errorf("15:00 block spans [%d, %d] (mid %.1f), want centred on %.1f", first, last, mid, x15)
	}
	dot15 := ui.Rect{X: x15 - 2, Y: d.y(days[15].Total) - 2, W: 4, H: 4}
	if n, _, _ := inks(img, dot15, blockTone(t, pnLine, 1)); n == 0 {
		t.Error("isolated 15:00 is missing its lone dot")
	}

	// 22:00 leads into active open 23:00: centred solid block, no lone dot at 22:00.
	x22, x23 := d.x(22), d.x(23)
	claudeSolid := blockTone(t, pnTools[toolClaude], pnUsageBlocks)
	band22 := ui.Rect{X: x22 - pnBlockPitch, Y: d.box.Y, W: 2 * pnBlockPitch, H: d.box.H}
	n, first, last = inks(img, band22, claudeSolid)
	if n == 0 {
		t.Fatal("missing solid block at 22:00")
	}
	if mid22 := float32(first+last) / 2; mid22 < x22-1 || mid22 > x22+1 {
		t.Errorf("22:00 block spans [%d, %d] (mid %.1f), want centred on %.1f", first, last, mid22, x22)
	}
	dot22 := ui.Rect{X: x22 - 2, Y: d.y(days[22].Total) - 2, W: 4, H: 4}
	if n, _, _ := inks(img, dot22, blockTone(t, pnLine, 1)); n > 0 {
		t.Errorf("22:00 leading into open 23:00 still drew %d full-strength lone dot pixels", n)
	}

	// Faded blocks fill along the dashed span between 22:00 and 23:00.
	openBlue := blockTone(t, pnTools[toolGoogle], pnUsageBlocks*pnOpenBlocks)
	spanBox := ui.Rect{X: x22 + pnBlock/2, Y: d.box.Y, W: x23 - x22 + pnBlock, H: d.box.H}
	if n, _, _ := inks(img, spanBox, openBlue); n < 30 {
		t.Errorf("expected faded blocks along open span, got %d pixels", n)
	}
}

func TestOpenHourAloneDrawsCenteredFadedColumn(t *testing.T) {
	days := make([]point, 24)
	days[1].add("codex", 300e6)
	days[23].add("antigravity", 140e6)

	img, d := renderDailyPlot(t, days, 23, 780, 200)
	x23 := d.x(23)
	openBlue := blockTone(t, pnTools[toolGoogle], pnUsageBlocks*pnOpenBlocks)
	band23 := ui.Rect{X: x23 - pnBlockPitch, Y: d.box.Y, W: 2 * pnBlockPitch, H: d.box.H}
	n, first, last := inks(img, band23, openBlue)
	if n == 0 {
		t.Fatal("missing faded column under standalone open hour")
	}
	if mid := float32(first+last) / 2; mid < x23-1 || mid > x23+1 {
		t.Errorf("standalone open column spans [%d, %d] (mid %.1f), want centred on %.1f", first, last, mid, x23)
	}
}

func TestMultiHourRunLeadsCleanlyIntoOpenBlocks(t *testing.T) {
	days := make([]point, 24)
	days[20].add("claude", 200e6)
	days[21].add("claude", 240e6)
	days[22].add("claude", 180e6)
	days[23].add("antigravity", 160e6)

	img, d := renderDailyPlot(t, days, 23, 780, 200)
	x22, x23 := d.x(22), d.x(23)
	claudeSolid := blockTone(t, pnTools[toolClaude], pnUsageBlocks)
	openBlue := blockTone(t, pnTools[toolGoogle], pnUsageBlocks*pnOpenBlocks)

	// Solid finished blocks must stay at or before 22:00, and faded open blocks start after them.
	allBox := ui.Rect{X: d.x(20) - pnBlock, Y: d.box.Y, W: x23 - d.x(20) + 2*pnBlock, H: d.box.H}
	nSolid, _, lastSolid := inks(img, allBox, claudeSolid)
	nOpen, firstOpen, _ := inks(img, allBox, openBlue)
	if nSolid == 0 || nOpen < 30 {
		t.Fatalf("expected both finished (%d) and open (%d) block pixels", nSolid, nOpen)
	}
	if float32(lastSolid) > x22+pnBlock/2+1 {
		t.Errorf("finished blocks extend to %d, past 22:00 at %.1f", lastSolid, x22)
	}
	if firstOpen <= lastSolid {
		t.Errorf("open blocks start at %d, overlapping finished blocks ending at %d", firstOpen, lastSolid)
	}
}
