package pages

import (
	"context"
	"errors"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/tokenbit/src/index"
	"github.com/jinhuang712/tokenbit/src/sample"
)

// The pictures of the README and of the site show the logs of a developer who
// does not exist, read and drawn as any others. To make them:
//
//	env TOKENBIT_PICTURES=FOLDER go test -tags mygo_nowebview -run TestPictures ./src/pages

// glanceSample is the height of the panel with every quota of the sample.
const glanceSample = 676

var pictureTime = time.Date(2026, 12, 22, 16, 40, 0, 0, time.Local)

// sampleIndex reads the sample logs, as the app does when it starts.
func sampleIndex(t *testing.T) *index.Store {
	t.Helper()
	for _, name := range []string{"CLAUDE_CONFIG_DIR", "CODEX_HOME", "XDG_DATA_HOME", "XDG_CONFIG_HOME", "APPDATA"} {
		t.Setenv(name, "")
	}
	home := t.TempDir()
	if err := sample.Write(t.Context(), home, pictureTime); err != nil {
		t.Fatal(err)
	}
	db, err := index.Open(filepath.Join(home, "tokenbit"), true)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := db.Close(); err != nil {
			t.Error(err)
		}
	})
	ctx, stop := context.WithTimeout(t.Context(), 2*time.Minute)
	defer stop()
	started := time.Now()
	if err := db.Observe(ctx, index.Roots(home), nil, nil, func() { stopWhenRead(ctx, db, stop) }); !errors.Is(err, context.Canceled) {
		r, queryErr := db.Query(t.Context(), index.Request{Command: "status", Now: pictureTime})
		t.Fatalf("the logs were not read: %v, %v\n%+v", err, queryErr, r.Sources)
	}
	t.Log("read the logs in", time.Since(started).Round(time.Millisecond))
	return db
}

func stopWhenRead(ctx context.Context, db *index.Store, stop func()) {
	r, err := db.Query(ctx, index.Request{Command: "status", Now: pictureTime})
	waits := func(s index.Source) bool { return s.Files > 0 && (s.Pending > 0 || s.LastSuccess.IsZero()) }
	if err == nil && len(r.Sources) > 0 && !slices.ContainsFunc(r.Sources, waits) {
		stop()
	}
}

func samplePage(t *testing.T, db *index.Store, sel Selection) *Screen {
	t.Helper()
	q := Request(sel, pictureTime)
	r, err := db.Query(t.Context(), q)
	if err != nil {
		t.Fatal(err)
	}
	r.Stale = false // the pictures show another time than the one of the reading
	v := NewScreen(sel, r, q.Now)
	v.Settings, v.AtLogin, v.SetAtLogin = r.Settings, true, func(bool) {}
	return v
}

func TestPictures(t *testing.T) {
	stillLogo(t)
	db, at := sampleIndex(t), ui.TesterOptions{Now: pictureTime}
	accounts := samplePage(t, db, Selection{}).accountNames("claude")
	if accounts.common != 1 {
		t.Fatalf("sample has %d Claude accounts", accounts.common)
	}
	pages := map[string]Selection{
		"overview": {}, "month": {Period: periodMonth}, "claude": {Period: "7d", Subscription: "claude", Account: accounts.ids[0]},
		"models": {Page: "models", Period: "7d"}, "speed": {Page: "models", Period: "7d", View: viewSpeed},
		"plan-value": {Page: "economics"}, "report": {Page: "report"}, "settings": {Page: "config"},
	}
	for _, language := range []string{"en", "zh"} {
		inEnglish.Store(language == "en")
		for name, sel := range pages {
			v := samplePage(t, db, sel)
			if sel.ranged() && v.Total.Token == 0 {
				t.Errorf("%s shows no usage", name)
			}
			if v.Notice != "" {
				t.Errorf("%s warns: %s", name, v.Notice)
			}
			draw := func() {
				panel(v, func(Selection) {}, func(string) {})
				macButtons.draw()
			}
			full := ui.NewTesterWith(draw, WindowWidth, WindowHeight, at)
			full.SetTitleBar(macButtons.room())
			picture(t, name+"-"+language, full, macButtons.room())
			checkSmallest(t, name+", "+language, v)
			checkWide(t, name+", "+language, v)
		}
		// The fullest line at the top: a range of its own, two notes and two switches.
		full := samplePage(t, db, Selection{Page: "models", Subscription: "claude", Period: periodCustom, From: -40 * secondsPerHour, Until: -3 * secondsPerHour})
		full.Notice, full.Total.Unbound = "a gap", 1
		checkSmallest(t, "a full line at the top, "+language, full)
		v := samplePage(t, db, Selection{})
		if end := panelEnd(t, openGlance(t, v, 2*glanceSample)); !nearPt(end, glanceSample) {
			t.Errorf("the panel of the sample is %v high, not %v", end, glanceSample)
		}
		picture(t, "menu-bar-"+language, ui.NewTesterWith(func() {
			Glance(v, "", func() {})
		}, GlanceWidth, glanceSample, at), ui.TitleBar{})
	}
	inEnglish.Store(false)
}

// windowsButtons is the room of the three buttons at the right.
var windowsButtons = ui.TitleBar{Height: Band, Right: buttonsWide, Bottom: Band}

// lights are the buttons of a window on a Mac, which the system draws there.
type lights struct{ side, step float32 }

var macButtons = lights{side: 14, step: 20}

func (l lights) room() ui.TitleBar {
	return ui.TitleBar{Height: Band, Left: LightsLeft + 2*l.step + l.side, Bottom: LightsTop + l.side, ControlsLeft: LightsLeft}
}

func (l lights) draw() {
	for i, ink := range []s.Color{s.Hex("#ff5f57"), s.Hex("#febc2e"), s.Hex("#28c840")} {
		ui.Box().Style(s.Position(s.Absolute), s.Left(LightsLeft+float32(i)*l.step+1), s.Top(LightsTop+2),
			s.Width(l.side-2), s.Height(l.side-2), s.Radius(l.side/2), s.Background(ink))
	}
}

// checkSmallest checks a page in the smallest window of each system.
func checkSmallest(t *testing.T, page string, v *Screen) {
	t.Helper()
	for system, buttons := range map[string]ui.TitleBar{"darwin": macButtons.room(), "windows": windowsButtons} {
		tt := ui.NewTesterWith(func() { panel(v, func(Selection) {}, func(string) {}) }, float32(Narrowest(system)), MinHeight, ui.TesterOptions{Now: pictureTime})
		tt.SetTitleBar(buttons)
		settle(t, tt)
		checkTexts(t, page+" at its smallest on "+system, tt, buttons)
		tt.Close()
	}
}

// checkTexts finds texts that lie on each other or under the buttons of the
// window, that run into its edge, and lines at the top that broke in two.
func checkTexts(t *testing.T, page string, tt *ui.Tester, buttons ui.TitleBar) {
	t.Helper()
	checkZoomedTexts(t, page, tt, buttons, 1)
}

// checkZoomedTexts does it for pages at a zoom, whose texts are as much larger
// in the window, unlike its buttons.
func checkZoomedTexts(t *testing.T, page string, tt *ui.Tester, buttons ui.TitleBar, zoom float32) {
	t.Helper()
	edge, wide := 20*zoom, float32(tt.Image().Bounds().Dx())
	if wide == GlanceWidth {
		edge = glancePad
	}
	taken := []spot{
		{"the buttons at the left", ui.Rect{W: buttons.Left, H: buttons.Bottom}},
		{"the buttons at the right", ui.Rect{X: wide - buttons.Right, W: buttons.Right, H: buttons.Bottom}},
	}
	for _, a := range tt.AccessAll() {
		if a.Role != ui.RoleText && a.Role != ui.RoleButton || a.Name == "" || a.Offscreen {
			continue
		}
		text := spot{a.Name, a.Bounds}
		// The sum of a text that ends at the edge may round up by one step.
		if a.Role == ui.RoleText && (text.X < 0 || text.X+text.W > math.Nextafter32(wide-edge, wide)) {
			t.Errorf("%s: %q runs into the edge", page, text.name)
		}
		if text.Y < min(buttons.Height, Band*zoom) && text.H > pnBarHeight*zoom {
			t.Errorf("%s: %q breaks in two", page, text.name)
		}
		for _, other := range taken {
			if across := text.over(other.Rect); across > 0 {
				t.Errorf("%s: %q lies on %q by %.0f", page, text.name, other.name, across)
			}
		}
		taken = append(taken, text)
	}
}

type spot struct {
	name string
	ui.Rect
}

// over is how far a text lies on another, beyond what the boxes of neighbours
// may share: a point across, and a third of a line down, since a font keeps
// room above and below its letters.
func (a spot) over(b ui.Rect) float32 {
	const touch, line = 1, 3
	across := min(a.X+a.W, b.X+b.W) - max(a.X, b.X)
	down := min(a.Y+a.H, b.Y+b.H) - max(a.Y, b.Y)
	if across <= touch || down <= min(a.H, b.H)/line {
		return 0
	}
	return across
}

// picture draws one at twice the size, for the screens of today.
func picture(t *testing.T, name string, tt *ui.Tester, buttons ui.TitleBar) {
	t.Helper()
	defer tt.Close()
	settle(t, tt)
	checkTexts(t, name, tt, buttons)
	tt.SetScale(2)
	settle(t, tt)
	folder := os.Getenv("TOKENBIT_PICTURES")
	if folder == "" {
		return
	}
	root, err := os.OpenRoot(folder)
	if err != nil {
		t.Fatal(err)
	}
	f, err := root.Create(name + ".png")
	if err != nil {
		t.Fatal(err)
	}
	if err := errors.Join(png.Encode(f, tt.Image()), f.Close(), root.Close()); err != nil {
		t.Fatal(err)
	}
}
