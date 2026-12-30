package desktop

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/tokenbit/src/pages"
)

func TestTheZoomIsKept(t *testing.T) {
	dir := t.TempDir()
	if got := readZoom(dir); got != pages.DefaultZoomPercent {
		t.Fatal("without a file the zoom is", got)
	}
	for _, percent := range []int{125, 80, 200, 100} {
		if err := saveZoom(dir, percent); err != nil {
			t.Fatal(err)
		}
		if got := readZoom(dir); got != percent {
			t.Errorf("%d came back as %d", percent, got)
		}
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = root.Close() }()
	if data, err := root.ReadFile(zoomFile); err != nil || string(data) != "{\"zoom_percent\":100}\n" {
		t.Errorf("the file holds %q, %v", data, err)
	}
	onlyTheZoomFile(t, dir)
}

// onlyTheZoomFile finds what a save left behind.
func onlyTheZoomFile(t *testing.T, dir string) {
	t.Helper()
	files, err := os.ReadDir(dir)
	if err != nil || len(files) != 1 || files[0].Name() != zoomFile {
		t.Error("the folder holds", files, err)
	}
}

func TestADamagedZoomIsTheUsualOne(t *testing.T) {
	for _, text := range []string{
		"", "{", "null", "[]", "125", `{}`, `{"zoom_percent":"125"}`, `{"zoom_percent":125.5}`, `{"zoom_percent":null}`,
		`{"zoom_percent":0}`, `{"zoom_percent":-125}`, `{"zoom_percent":79}`, `{"zoom_percent":130}`, `{"zoom_percent":500}`,
		`{"zoom_percent":99999999999999999999}`, `{"zoom_percent":125}` + strings.Repeat(" ", zoomFileLimit),
	} {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, zoomFile), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		if got := readZoom(dir); got != pages.DefaultZoomPercent {
			t.Errorf("%.40q gives %d", text, got)
		}
		if err := saveZoom(dir, 125); err != nil || readZoom(dir) != 125 {
			t.Errorf("%.40q is not replaced: %v", text, err)
		}
	}
	if got := readZoom(filepath.Join(t.TempDir(), "missing")); got != pages.DefaultZoomPercent {
		t.Error("without a folder the zoom is", got)
	}
}

func TestAZoomThatCannotBeSavedLeavesNothing(t *testing.T) {
	if saveZoom(filepath.Join(t.TempDir(), "missing"), 125) == nil {
		t.Error("saved into a folder that is not there")
	}
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, zoomFile, "in the way"), 0o700); err != nil {
		t.Fatal(err)
	}
	if saveZoom(dir, 125) == nil {
		t.Error("saved over a folder")
	}
	onlyTheZoomFile(t, dir)
	if got := readZoom(dir); got != pages.DefaultZoomPercent {
		t.Error("a folder gives", got)
	}
}

// standIn is a window that grows to its smallest size, as the real ones do and
// the fake one of MyGo does not, and tells of each resize at once.
type standIn struct {
	bounds                        mygo.Rectangle
	frame, least                  mygo.Size
	maximized, full, minimized    bool
	most                          int // the width the system allows, where it is not 0
	resized                       func()
	moves, limits, answeredResize int
}

func (w *standIn) Bounds() mygo.Rectangle { return w.bounds }
func (w *standIn) ContentSize() (width, height int) {
	return w.bounds.Width - w.frame.Width, w.bounds.Height - w.frame.Height
}
func (w *standIn) IsMaximized() bool  { return w.maximized }
func (w *standIn) IsFullScreen() bool { return w.full }
func (w *standIn) IsMinimized() bool  { return w.minimized }
func (w *standIn) SetBounds(r mygo.Rectangle) {
	w.moves++
	w.bounds = r
	if w.most > 0 {
		w.bounds.Width = min(r.Width, w.most)
	}
	w.tell()
}

func (w *standIn) SetMinimumSize(width, height int) {
	w.limits++
	w.least = mygo.Size{Width: width, Height: height}
	if !w.maximized && !w.full && !w.minimized && (w.bounds.Width < width || w.bounds.Height < height) {
		w.bounds.Width, w.bounds.Height = max(w.bounds.Width, width), max(w.bounds.Height, height)
		if w.most > 0 {
			w.bounds.Width = min(w.bounds.Width, w.most)
		}
		w.tell()
	}
}

func (w *standIn) tell() {
	if w.resized != nil && w.answeredResize < 100 { // a window that never rests has failed already
		w.answeredResize++
		w.resized()
	}
}

// zoomOn is the zoom of a window on a display with that work area.
func zoomOn(t *testing.T, system string, room mygo.Rectangle, w *standIn, requested int) (*windowZoom, *[]float32) {
	t.Helper()
	var drawn []float32
	z := &windowZoom{
		dir: t.TempDir(), system: system, workArea: func(mygo.Rectangle) mygo.Rectangle { return room },
		requested: requested, effective: pages.DefaultZoomPercent, window: w,
		draw:  func(zoom float32) { drawn = append(drawn, zoom) },
		later: func(func()) {},
	}
	w.resized = func() { z.settle(keepSize) }
	return z, &drawn
}

var (
	macBook = mygo.Rectangle{Y: 33, Width: 1746, Height: 1096}
	usual   = mygo.Rectangle{X: 300, Y: 150, Width: pages.WindowWidth, Height: pages.WindowHeight}
)

func TestTheZoomFitsTheDisplayAndTheWindow(t *testing.T) {
	for name, c := range map[string]struct {
		system    string
		room      mygo.Rectangle
		window    standIn
		requested int
		zoom      int
		least     mygo.Size
	}{
		"room for it":           {"darwin", macBook, standIn{bounds: usual}, 150, 150, mygo.Size{Width: 1470, Height: 998}},
		"too tall":              {"darwin", macBook, standIn{bounds: usual}, 175, 150, mygo.Size{Width: 1470, Height: 998}},
		"a smaller display":     {"darwin", mygo.Rectangle{Y: 25, Width: 1440, Height: 875}, standIn{bounds: usual}, 150, 125, mygo.Size{Width: 1225, Height: 832}},
		"not even at 100%":      {"darwin", mygo.Rectangle{Width: 1024, Height: 600}, standIn{bounds: mygo.Rectangle{Width: 1024, Height: 600}}, 100, 90, mygo.Size{Width: 882, Height: 599}},
		"never":                 {"darwin", mygo.Rectangle{Width: 640, Height: 400}, standIn{bounds: mygo.Rectangle{Width: 640, Height: 400}}, 125, 80, mygo.Size{Width: 640, Height: 400}},
		"no display":            {"darwin", mygo.Rectangle{}, standIn{bounds: usual}, 200, 200, mygo.Size{Width: 1960, Height: 1330}},
		"maximized":             {"darwin", macBook, standIn{bounds: macBook, maximized: true}, 150, 150, mygo.Size{Width: 1470, Height: 998}},
		"half of a full screen": {"darwin", macBook, standIn{bounds: mygo.Rectangle{Width: 870, Height: 1129}, full: true}, 125, 80, mygo.Size{Width: 784, Height: 532}},
		"maximized, but small":  {"darwin", macBook, standIn{bounds: mygo.Rectangle{Width: 1300, Height: 900}, maximized: true}, 150, 125, mygo.Size{Width: 1225, Height: 832}},
		"Windows":               {"windows", mygo.Rectangle{Width: 1920, Height: 1040}, standIn{bounds: usual, frame: mygo.Size{Width: 16, Height: 8}}, 175, 150, mygo.Size{Width: 1606, Height: 1006}},
		"no room for the frame": {"windows", mygo.Rectangle{Width: 1600, Height: 1040}, standIn{bounds: usual, frame: mygo.Size{Width: 16, Height: 8}}, 150, 125, mygo.Size{Width: 1364, Height: 840}},
		"room without a frame":  {"windows", mygo.Rectangle{Width: 1600, Height: 1040}, standIn{bounds: usual}, 150, 150, mygo.Size{Width: 1590, Height: 998}},
	} {
		w := c.window
		z, drawn := zoomOn(t, c.system, c.room, &w, c.requested)
		z.settle(mayGrow)
		if z.effective != c.zoom || w.least != c.least {
			t.Errorf("%s: %d%% in %v, not %d%% in %v", name, z.effective, w.least, c.zoom, c.least)
		}
		if n := len(*drawn); c.zoom == pages.DefaultZoomPercent && n > 0 || c.zoom != pages.DefaultZoomPercent && (n != 1 || (*drawn)[0] != pages.ZoomFactor(c.zoom)) {
			t.Errorf("%s: the pages were zoomed by %v", name, *drawn)
		}
		if z.requested != c.requested {
			t.Errorf("%s: the user asked for %d%%, not %d%%", name, c.requested, z.requested)
		}
		if _, err := os.Stat(filepath.Join(z.dir, zoomFile)); !os.IsNotExist(err) {
			t.Errorf("%s: a display changed what the user asked for: %v", name, err)
		}
		if filled := w.maximized || w.full; filled && w.bounds != c.window.bounds {
			t.Errorf("%s: the window went to %v", name, w.bounds)
		} else if !filled && (w.bounds.Width < w.least.Width || w.bounds.Height < w.least.Height) {
			t.Errorf("%s: the window is %v, less than %v", name, w.bounds, w.least)
		}
		// All is as it should be: another look changes nothing.
		moves, limits, draws := w.moves, w.limits, len(*drawn)
		z.settle(mayGrow)
		z.settle(keepSize)
		if w.moves != moves || w.limits != limits || len(*drawn) != draws {
			t.Errorf("%s: it does not come to rest", name)
		}
	}
}

func TestTheKeysZoomAsFarAsThereIsRoom(t *testing.T) {
	w := &standIn{bounds: usual}
	z, drawn := zoomOn(t, "darwin", macBook, w, 100)
	z.settle(mayGrow)
	for _, want := range []int{110, 125, 150, 150} {
		z.step(1)
		if z.effective != want || z.requested != want || readZoom(z.dir) != want {
			t.Fatalf("shows %d%%, asked for %d%%, saved %d%%, not %d%%", z.effective, z.requested, readZoom(z.dir), want)
		}
	}
	if w.answeredResize == 0 || w.moves == 0 {
		t.Fatal("the window did not grow")
	}
	for _, want := range []int{125, 110, 100, 90, 80, 80} {
		z.step(-1)
		if z.effective != want || readZoom(z.dir) != want {
			t.Fatalf("shows %d%%, not %d%%", z.effective, want)
		}
	}
	if w.least != (mygo.Size{Width: 784, Height: 532}) || w.bounds.Width != 1470 {
		t.Error("a smaller zoom gives way, and leaves the window as it is", w.least, w.bounds)
	}
	z.reset()
	if z.effective != 100 || readZoom(z.dir) != 100 {
		t.Error("back at", z.effective)
	}
	if want := []float32{1.1, 1.25, 1.5, 1.25, 1.1, 1, .9, .8, 1}; !slices.Equal(*drawn, want) {
		t.Error("the pages were zoomed by", *drawn)
	}
}

func TestAFilledWindowZoomsWithinItsSize(t *testing.T) {
	w := &standIn{bounds: mygo.Rectangle{Width: 1300, Height: 900}, maximized: true}
	z, _ := zoomOn(t, "darwin", macBook, w, 100)
	for range 5 {
		z.step(1)
	}
	if z.effective != 125 || z.requested != 125 || w.moves != 0 {
		t.Errorf("shows %d%%, asked for %d%%, moved %d times", z.effective, z.requested, w.moves)
	}
}

// A display without room does not change what the user asked for. The keys do.
func TestTheKeysStartFromWhatIsShown(t *testing.T) {
	small := mygo.Rectangle{Width: 1280, Height: 860}
	w := &standIn{bounds: usual}
	z, _ := zoomOn(t, "darwin", small, w, 200)
	z.settle(mayGrow)
	z.step(1)
	if z.effective != 125 || z.requested != 200 {
		t.Fatalf("a step without room: shows %d%%, asked for %d%%", z.effective, z.requested)
	}
	z.step(-1)
	if z.effective != 110 || z.requested != 110 {
		t.Fatalf("a step down: shows %d%%, asked for %d%%", z.effective, z.requested)
	}
	z.requested, z.effective = 150, 100
	z.reset()
	if z.requested != 100 || readZoom(z.dir) != 100 {
		t.Error("the way back to 100% is not kept:", z.requested)
	}
}

// 100% stays asked for where it has no room now, and shows as soon as it has.
func TestTheWayBackIsKeptWithoutRoom(t *testing.T) {
	for name, c := range map[string]struct {
		room   mygo.Rectangle
		window standIn
		shows  int
	}{
		"a small display":       {mygo.Rectangle{Width: 1024, Height: 600}, standIn{bounds: mygo.Rectangle{Width: 1024, Height: 600}}, 90},
		"half of a full screen": {macBook, standIn{bounds: mygo.Rectangle{Width: 870, Height: 1129}, full: true}, 80},
		"a small filled window": {macBook, standIn{bounds: mygo.Rectangle{Width: 900, Height: 700}, maximized: true}, 90},
	} {
		w := c.window
		z, _ := zoomOn(t, "darwin", c.room, &w, 125)
		if err := saveZoom(z.dir, 125); err != nil {
			t.Fatal(err)
		}
		z.settle(mayGrow)
		if z.effective != c.shows {
			t.Fatalf("%s: shows %d%%, not %d%%", name, z.effective, c.shows)
		}
		z.reset()
		if z.effective != c.shows || z.requested != 100 || readZoom(z.dir) != 100 {
			t.Errorf("%s: shows %d%%, asked for %d%%, saved %d%%", name, z.effective, z.requested, readZoom(z.dir))
		}
		w.full, w.maximized, w.bounds = false, false, usual
		z.workArea = func(mygo.Rectangle) mygo.Rectangle { return macBook }
		z.freed()
		if z.effective != 100 {
			t.Errorf("%s: with room again it shows %d%%", name, z.effective)
		}
	}
	// From above, there is room.
	w := &standIn{bounds: usual}
	z, _ := zoomOn(t, "darwin", macBook, w, 150)
	z.settle(mayGrow)
	z.reset()
	if z.effective != 100 || readZoom(z.dir) != 100 || w.least != (mygo.Size{Width: 980, Height: 665}) {
		t.Error("from 150% it goes to", z.effective, readZoom(z.dir), w.least)
	}
}

// The window shows a zoom before the disk has it.
func TestTheZoomShowsBeforeItIsSaved(t *testing.T) {
	w := &standIn{bounds: usual}
	z, _ := zoomOn(t, "darwin", macBook, w, 100)
	var saved []int
	z.draw = func(float32) { saved = append(saved, readZoom(z.dir)) }
	z.step(1)
	z.step(1)
	z.reset()
	if want := []int{100, 110, 125}; !slices.Equal(saved, want) || readZoom(z.dir) != 100 {
		t.Errorf("as it showed, %v were saved, and %d at the end", saved, readZoom(z.dir))
	}
}

// While the user or the system moves the window, the zoom gives way, and never
// the window: not by its bounds, nor by a smallest size above its own.
func TestAWindowOnTheMoveKeepsItsSize(t *testing.T) {
	for _, room := range []mygo.Rectangle{macBook, {Width: 1280, Height: 700}, {Width: 640, Height: 400}, {}} {
		for _, system := range []string{"darwin", "windows"} {
			for _, requested := range []int{80, 100, 150, 200} {
				for _, shown := range []int{80, 100, 150} {
					for _, size := range []mygo.Size{{Width: 300, Height: 200}, {Width: 800, Height: 600}, {Width: 1130, Height: 760}, {Width: 1470, Height: 998}, {Width: 2560, Height: 1400}} {
						at := mygo.Rectangle{X: 700, Y: 400, Width: size.Width, Height: size.Height}
						w := &standIn{bounds: at}
						z, _ := zoomOn(t, system, room, w, requested)
						z.effective = shown
						z.settle(keepSize)
						z.settle(keepSize)
						if w.moves != 0 || w.bounds != at {
							t.Fatalf("%s, %d%% asked for, %d%% shown, on %v: %v went to %v", system, requested, shown, room, at, w.bounds)
						}
						if w.least.Width > at.Width || w.least.Height > at.Height {
							t.Fatalf("%s, %d%% asked for, %d%% shown: least %v exceeds %v", system, requested, shown, w.least, at)
						}
						if least, _ := pages.MinWindowSize(system, pages.ZoomFactor(z.effective)); z.effective > 80 && least > size.Width {
							t.Fatalf("%d%% in a window of %v", z.effective, size)
						}
					}
				}
			}
		}
	}
}

// macOS tells that a window no longer fills the display at the first step to
// its size of before. The zoom waits for the last one, then the window grows.
func TestAWindowSettlesWhenItRests(t *testing.T) {
	w := &standIn{bounds: macBook, maximized: true}
	z, drawn := zoomOn(t, "darwin", macBook, w, 150)
	var waiting []func()
	z.later = func(fn func()) { waiting = append(waiting, fn) }
	rest := func() {
		t.Helper()
		if len(waiting) != 1 {
			t.Fatal(len(waiting), "wait for the window to rest")
		}
		next := waiting[0]
		waiting = nil
		next()
	}
	z.settle(mayGrow)
	step := func(share int) { // of the way from the display to its usual size
		w.bounds.X, w.bounds.Y = usual.X*share/100, macBook.Y+(usual.Y-macBook.Y)*share/100
		w.bounds.Width = macBook.Width + (usual.Width-macBook.Width)*share/100
		w.bounds.Height = macBook.Height + (usual.Height-macBook.Height)*share/100
	}
	w.maximized = false
	step(10)
	z.freed()
	z.settle(keepSize)
	step(60)
	z.settle(keepSize)
	rest() // it still moves
	step(100)
	z.settle(keepSize)
	rest()
	if w.moves != 0 || w.bounds != usual || !z.coming {
		t.Fatal("the window grew on its way:", w.bounds)
	}
	rest()
	if z.coming || len(waiting) != 0 || w.moves != 1 || w.bounds != (mygo.Rectangle{X: 276, Y: 131, Width: 1470, Height: 998}) {
		t.Error("at rest the window is", w.bounds, w.moves, len(waiting))
	}
	if !slices.Equal(*drawn, []float32{1.5}) {
		t.Error("on its way the pages were zoomed by", *drawn)
	}
	// One that closes meanwhile is left alone.
	z.freed()
	z.unmount()
	rest()
	if z.coming || w.moves != 1 {
		t.Error("a closed window was resized")
	}
	// On a tighter display, the first step is already below 150%, yet growth still waits for rest.
	tight := mygo.Rectangle{Width: 1500, Height: 1000}
	w2 := &standIn{bounds: tight, maximized: true}
	z2, _ := zoomOn(t, "darwin", tight, w2, 150)
	var wait2 []func()
	z2.later = func(fn func()) { wait2 = append(wait2, fn) }
	z2.settle(mayGrow)
	w2.maximized = false
	w2.bounds = mygo.Rectangle{X: 10, Y: 10, Width: 1463, Height: 976}
	z2.freed()
	if w2.moves != 0 {
		t.Fatalf("grew mid-animation on tighter display: %v (%d moves)", w2.bounds, w2.moves)
	}
	w2.bounds = usual
	wait2[0]()
	wait2 = wait2[1:]
	wait2[0]()
	if w2.moves != 1 || w2.bounds.Width != 1470 || w2.bounds.Height != 998 || z2.effective != 150 {
		t.Errorf("after rest on tighter display: %d%% at %v (%d moves)", z2.effective, w2.bounds, w2.moves)
	}
}

// At the scale of some displays a size comes back a point smaller.
func TestAPointLostToRoundingDoesNotZoom(t *testing.T) {
	w := &standIn{bounds: usual, frame: mygo.Size{Width: 15, Height: 8}}
	z, drawn := zoomOn(t, "windows", mygo.Rectangle{Width: 1920, Height: 1040}, w, 125)
	z.settle(mayGrow)
	w.bounds.Width--
	w.frame.Width++
	z.settle(keepSize)
	if z.effective != 125 || len(*drawn) != 1 {
		t.Error("it shows", z.effective, *drawn)
	}
	w.bounds.Width -= 10
	z.settle(keepSize)
	if z.effective != 110 {
		t.Error("a smaller window shows", z.effective)
	}
}

func TestAWindowGrowsInsideItsDisplay(t *testing.T) {
	second := mygo.Rectangle{X: -1746, Y: 33, Width: 1746, Height: 1096} // at the left of the first
	for name, c := range map[string]struct{ room, from, to mygo.Rectangle }{
		"in the middle":        {macBook, mygo.Rectangle{X: 100, Y: 60, Width: 1130, Height: 760}, mygo.Rectangle{X: 100, Y: 60, Width: 1470, Height: 998}},
		"at the corner":        {macBook, mygo.Rectangle{X: 616, Y: 369, Width: 1130, Height: 760}, mygo.Rectangle{X: 276, Y: 131, Width: 1470, Height: 998}},
		"on another display":   {second, mygo.Rectangle{X: -1130, Y: 369, Width: 1130, Height: 760}, mygo.Rectangle{X: -1470, Y: 131, Width: 1470, Height: 998}},
		"large enough":         {macBook, mygo.Rectangle{X: 900, Y: 300, Width: 1500, Height: 1000}, mygo.Rectangle{X: 900, Y: 300, Width: 1500, Height: 1000}},
		"beyond the left edge": {macBook, mygo.Rectangle{X: -300, Y: 40, Width: 1130, Height: 760}, mygo.Rectangle{X: 0, Y: 40, Width: 1470, Height: 998}},
	} {
		w := &standIn{bounds: c.from}
		z, _ := zoomOn(t, "darwin", c.room, w, 125)
		z.effective = 125
		z.step(1)
		if w.bounds != c.to {
			t.Errorf("%s: %v, not %v", name, w.bounds, c.to)
		}
	}
}

// A window that the system keeps small tells of a resize each time it is asked
// to grow. Asking again from there would never end, and the zoom falls back to
// what actually fits.
func TestAWindowThatCannotGrowIsAskedOnce(t *testing.T) {
	w := &standIn{bounds: usual, most: 1200}
	z, _ := zoomOn(t, "darwin", macBook, w, 100)
	z.settle(mayGrow)
	z.step(1)
	z.step(1)
	if w.moves != 1 || z.effective != 110 || z.requested != 125 {
		t.Errorf("it was asked %d times, shows %d%%, requested %d%%", w.moves, z.effective, z.requested)
	}
}

func TestTheZoomComesBackWhenThereIsRoom(t *testing.T) {
	room := mygo.Rectangle{Width: 1280, Height: 700}
	w := &standIn{bounds: mygo.Rectangle{Width: 1130, Height: 700}}
	z, _ := zoomOn(t, "darwin", room, w, 150)
	z.workArea = func(mygo.Rectangle) mygo.Rectangle { return room }
	z.settle(mayGrow)
	if z.effective != 100 {
		t.Fatal("on the small display it shows", z.effective)
	}
	// The user drags it to a large one. It must not grow under the pointer.
	room = macBook
	z.settle(keepSize)
	if z.effective != 100 || w.bounds.Width != 1130 {
		t.Error("the window grew while it moved:", z.effective, w.bounds)
	}
	w.bounds.Width, w.bounds.Height = 1240, 840 // the user resizes it
	z.settle(keepSize)
	if z.effective != 125 || w.bounds.Width != 1240 {
		t.Error("a larger window shows", z.effective, w.bounds)
	}
	w.maximized, w.bounds = true, macBook
	z.settle(keepSize)
	if z.effective != 150 {
		t.Error("maximized it shows", z.effective)
	}
	w.maximized, w.bounds = false, usual
	z.settle(mayGrow)
	if z.effective != 150 || w.bounds.Width != 1470 || w.bounds.X != 276 {
		t.Error("restored it shows", z.effective, w.bounds)
	}
	// Back on the small display, which only needs less.
	room = mygo.Rectangle{Width: 1280, Height: 700}
	z.settle(keepSize)
	if z.effective != 100 || w.least.Width != 980 || w.bounds.Width != 1470 {
		t.Error("on the small display again:", z.effective, w.least, w.bounds)
	}
}

func TestAMinimizedWindowWaits(t *testing.T) {
	w := &standIn{bounds: mygo.Rectangle{X: -32000, Y: -32000, Width: 160, Height: 28}, minimized: true}
	z, drawn := zoomOn(t, "windows", macBook, w, 125)
	z.settle(mayGrow)
	z.step(1)
	if len(*drawn) != 0 || w.moves+w.limits != 0 || z.requested != 125 {
		t.Error("it did not wait", *drawn, w)
	}
	z.unmount()
	z.settle(mayGrow)
	z.step(1)
	z.reset()
	if z.requested != 125 {
		t.Error("a closed window was zoomed")
	}
}

// The window opens no larger than usual, for the size that MyGo brings back.
func TestAWindowOpensBeforeItsZoomTakesRoom(t *testing.T) {
	large := mygo.Size{Width: 1746, Height: 1096}
	for _, c := range []struct {
		system     string
		requested  int
		room, want mygo.Size
	}{
		{"darwin", 100, large, mygo.Size{Width: 980, Height: 665}},
		{"darwin", 200, large, mygo.Size{Width: 980, Height: 665}},
		{"darwin", 80, large, mygo.Size{Width: 784, Height: 532}},
		{"windows", 150, large, mygo.Size{Width: 1106, Height: 665}},
		{"darwin", 100, mygo.Size{Width: 800, Height: 600}, mygo.Size{Width: 800, Height: 600}},
		{"darwin", 100, mygo.Size{}, mygo.Size{Width: 980, Height: 665}},
	} {
		z := &windowZoom{system: c.system, requested: c.requested}
		if got := z.leastIn(c.room); got != c.want {
			t.Errorf("%s at %d%% opens at %v, not %v", c.system, c.requested, got, c.want)
		}
	}
}

// MyGo may bring the window back on any display, so it has to fit on each.
func TestAWindowOpensForTheSmallestDisplay(t *testing.T) {
	display := func(x, width, height int) mygo.Display {
		return mygo.Display{Primary: x == 0, WorkArea: mygo.Rectangle{X: x, Width: width, Height: height}}
	}
	for name, c := range map[string]struct {
		displays    []mygo.Display
		room, least mygo.Size
	}{
		"one":                {[]mygo.Display{display(0, 1746, 1096)}, mygo.Size{Width: 1746, Height: 1096}, mygo.Size{Width: 980, Height: 665}},
		"a smaller second":   {[]mygo.Display{display(0, 1746, 1096), display(1746, 1024, 600)}, mygo.Size{Width: 1024, Height: 600}, mygo.Size{Width: 980, Height: 600}},
		"a second on end":    {[]mygo.Display{display(0, 1440, 640), display(1440, 900, 1560)}, mygo.Size{Width: 900, Height: 640}, mygo.Size{Width: 900, Height: 640}},
		"one that is asleep": {[]mygo.Display{display(0, 1746, 1096), display(1746, 0, 0)}, mygo.Size{Width: 1746, Height: 1096}, mygo.Size{Width: 980, Height: 665}},
		"none":               {nil, mygo.Size{}, mygo.Size{Width: 980, Height: 665}},
	} {
		room := commonRoom(c.displays)
		z := &windowZoom{system: "darwin", requested: 150}
		if least := z.leastIn(room); room != c.room || least != c.least {
			t.Errorf("%s: the room is %v and the window %v, not %v and %v", name, room, least, c.room, c.least)
		}
	}
	onMain(func() { // the fake display of MyGo is larger than the window
		z := newWindowZoom(t.TempDir())
		if got, _ := pages.MinWindowSize(z.system, 1); z.firstLeast().Width != got {
			t.Error("the window does not open at its usual least")
		}
	})
}

// drawDesk has the window draw itself, which the fake one only does when asked,
// and waits until it has its size.
func drawDesk(t *testing.T, d *desk) {
	t.Helper()
	var window *mygo.Window
	onMain(func() { window = d.window })
	if _, err := window.CapturePage(); err != nil {
		t.Fatal(err)
	}
	atRest(t, d)
}

func atRest(t *testing.T, d *desk) {
	t.Helper()
	eventually(t, "the window rests", func() bool { return d.zoom.window != nil && !d.zoom.coming })
}

// roomFor is the size of the main window at a zoom, where it has just enough.
func roomFor(d *desk, percent int) mygo.Size {
	width, height := pages.MinWindowSize(d.zoom.system, pages.ZoomFactor(percent))
	return mygo.Size{Width: width, Height: height}
}

// The fake display of MyGo has room for 1440 by 875, so 125% is the largest.
func TestTheWindowOpensAtTheZoomOfTheUser(t *testing.T) {
	dir := t.TempDir()
	if err := saveZoom(dir, 150); err != nil {
		t.Fatal(err)
	}
	d := startDesk(t, dir)
	drawDesk(t, d)
	check := func(when string, percent int, size mygo.Size) {
		t.Helper()
		b := d.window.Bounds()
		if d.zoom.effective != percent || (mygo.Size{Width: b.Width, Height: b.Height}) != size {
			t.Errorf("%s the window shows %d%% at %v, not %d%% at %v", when, d.zoom.effective, b, percent, size)
		}
		if d.zoom.requested != 150 {
			t.Errorf("%s the user asked for %d%%", when, d.zoom.requested)
		}
	}
	half := mygo.Size{Width: 870, Height: 900}
	onMain(func() {
		check("at first", 125, roomFor(d, 125))
		if b := d.window.Bounds(); b.Y != 25 {
			t.Error("the window is under the menu bar", b)
		}
		d.window.SetFullScreen(true)
		d.window.SetSize(half.Width, half.Height) // beside another app
		check("in half of a full screen", 80, half)
		d.window.SetFullScreen(false)
		d.window.Unmaximize()
		check("before rest", 80, half)
	})
	atRest(t, d)
	onMain(func() {
		check("at rest", 125, mygo.Size{Width: roomFor(d, 125).Width, Height: half.Height})
		d.window.Minimize()
		d.window.SetSize(500, 400)
		d.zoom.step(-1)
		d.zoom.reset()
		check("minimized", 125, mygo.Size{Width: 500, Height: 400})
		d.window.Restore()
		check("restored", 125, roomFor(d, 125))
		if hidden := <-d.hidden; hidden {
			t.Error("a restored window is out of sight")
		}
	})
	if readZoom(dir) != 150 {
		t.Error("the display changed what the user asked for:", readZoom(dir))
	}
}

// The user moves and resizes the window itself, and it only gives way.
func TestMovingTheWindowDoesNotResizeIt(t *testing.T) {
	dir := t.TempDir()
	if err := saveZoom(dir, 125); err != nil {
		t.Fatal(err)
	}
	d := startDesk(t, dir)
	drawDesk(t, d)
	onMain(func() {
		for _, r := range []mygo.Rectangle{
			{X: 900, Y: 500, Width: 1130, Height: 760}, {X: -400, Y: 300, Width: 700, Height: 500}, {X: 40, Y: 60, Width: 1400, Height: 860},
		} {
			d.window.SetBounds(r)
			if got := d.window.Bounds(); got != r {
				t.Errorf("the window at %v went to %v", r, got)
			}
			least := roomFor(d, d.zoom.effective)
			if d.zoom.effective > 80 && (least.Width > r.Width || least.Height > r.Height) {
				t.Errorf("%d%% in %v", d.zoom.effective, r)
			}
		}
		if d.zoom.effective != 125 || d.zoom.requested != 125 {
			t.Error("in a large window it shows", d.zoom.effective, d.zoom.requested)
		}
	})
}

// A window that opens again has a view of its own, which starts without a zoom.
func TestEveryNewViewIsZoomed(t *testing.T) {
	onMain(func() {
		w := &standIn{bounds: usual}
		z, _ := zoomOn(t, "darwin", macBook, w, 125)
		for i := range 2 {
			var view *ui.Context
			tt := ui.NewTester(func() {
				view = ui.Current()
				z.mount(w)
			}, float32(usual.Width), float32(usual.Height))
			if got := view.Zoom(); got != 1.25 {
				t.Errorf("view %d is drawn at %v", i, got)
			}
			tt.Close()
			z.unmount()
		}
	})
}

func TestTheZoomComesBackWithTheWindow(t *testing.T) {
	dir := t.TempDir()
	d := startDesk(t, dir)
	drawDesk(t, d)
	var was, want mygo.Rectangle
	var gotPct int
	onMain(func() {
		d.window.SetPosition(120, 30)
		d.zoom.step(1)
		d.zoom.step(1)
		was = d.window.Bounds()
		gotPct = d.zoom.effective
		least := roomFor(d, 125)
		want = mygo.Rectangle{X: min(120, 1440-least.Width), Y: 30, Width: least.Width, Height: least.Height}
	})
	if gotPct != 125 || was != want {
		t.Fatalf("before it closes it shows %d%% at %v, not at %v", gotPct, was, want)
	}
	check := func(when string) {
		t.Helper()
		onMain(func() {
			if b := d.window.Bounds(); b != was {
				t.Errorf("%s the window opens at %v, not %v", when, b, was)
			}
		})
		drawDesk(t, d)
		onMain(func() {
			if b := d.window.Bounds(); b != was || d.zoom.effective != 125 || d.zoom.requested != 125 {
				t.Errorf("%s the window shows %d%% at %v", when, d.zoom.effective, b)
			}
		})
	}
	if d.bar != nil { // the app goes on without its window
		onMain(func() { d.window.Close() })
		onMain(func() {
			if d.window != nil || d.zoom.window != nil {
				t.Error("the window is still there")
			}
			d.open()
		})
		check("from the menu bar")
	}
	quitDesk(d)
	d = launchDesk(t, dir)
	check("at the next launch")
}

func TestTheKeysAndTheViewMenuZoom(t *testing.T) {
	dir := t.TempDir()
	d := startDesk(t, dir)
	onMain(func() {
		tt := ui.NewTester(d.view, pages.WindowWidth, pages.WindowHeight)
		defer tt.Close()
		for range 3 { // new figures leave the keys as they are
			d.gate.Arrive(&pages.Screen{})
			tt.Frame()
		}
		check := func(how string, want int) {
			t.Helper()
			if d.zoom.effective != want || readZoom(dir) != want {
				t.Errorf("%s shows %d%% and saved %d%%, not %d%%", how, d.zoom.effective, readZoom(dir), want)
			}
		}
		for _, c := range []struct {
			mods ui.Modifiers
			key  ui.Key
			want int
		}{
			{ui.Cmd, ui.KeyEqual, 110}, {ui.Cmd | ui.Shift, ui.KeyEqual, 125}, {ui.Cmd, ui.KeyEqual, 125},
			{ui.Cmd, ui.KeyMinus, 110}, {ui.Cmd, ui.Key0, 100}, {ui.Cmd, ui.KeyMinus, 90}, {ui.Cmd, ui.Key0, 100},
		} {
			tt.Key(c.mods, c.key)
			check(ui.ShortcutText(c.mods, c.key), c.want)
		}
		if runtime.GOOS != "darwin" {
			return // elsewhere the window has no such menu
		}
		for _, c := range []struct {
			command string
			want    int
		}{{"zoomIn", 110}, {"zoomIn", 125}, {"zoomOut", 110}, {"resetZoom", 100}} {
			if !tt.Command(c.command) {
				t.Error("nothing takes", c.command)
			}
			check(c.command, c.want)
		}
	})
}

// The window comes back where it was, and no test sees the window of another or
// touches the file of the user.
func TestTheWindowComesBackWhereItWas(t *testing.T) {
	was := mygo.Rectangle{X: 200, Y: 60, Width: 1180, Height: 790}
	dir := t.TempDir()
	d := startDesk(t, dir)
	usualSize := func(when string) {
		t.Helper()
		onMain(func() {
			if b := d.window.Bounds(); b.Width != pages.WindowWidth || b.Height != pages.WindowHeight {
				t.Error(when, "the window of before came back at", b)
			}
		})
	}
	usualSize("in a new test")
	onMain(func() { d.window.SetBounds(was) })
	quitDesk(d)
	d = launchDesk(t, dir)
	onMain(func() {
		if b := d.window.Bounds(); b != was {
			t.Error("it came back at", b)
		}
		if got := places.saved[windowKey]; got.X != was.X || got.Width != was.Width || places.loads != 1 {
			t.Error("the store of the tests holds", got, places.loads)
		}
	})
	folder, err := mygo.App.Path(mygo.PathUserData)
	if err != nil || !strings.Contains(folder, "tokenbit-desktop-") {
		t.Fatal("the tests use the folder of the user:", folder, err)
	}
	if files, err := os.ReadDir(folder); err != nil || len(files) != 0 {
		t.Error("MyGo wrote", files, err)
	}
	quitDesk(d)
	places.forget()
	d = launchDesk(t, dir)
	usualSize("once forgotten,")
}
