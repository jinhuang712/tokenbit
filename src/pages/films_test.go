package pages

import (
	"bytes"
	"errors"
	"fmt"
	"image/png"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/tokenbit/src/index"
)

// The moving pictures of the README and of the site. TestFilms draws their frames, and
// tools/films.sh makes the films of them:
//
//	make pictures

const (
	filmStep  = 32 * time.Millisecond // two frames of the window
	filmDelay = 30 * time.Millisecond // a GIF counts in hundredths of a second
	tourStay  = 2400 * time.Millisecond
	filmPulls = 10 // frames of a page on its way to its end
)

// film keeps the frames of a window that differ, each with the time it shows.
type film struct {
	*ui.Tester
	t      *testing.T
	folder *os.Root
	last   []byte
	list   strings.Builder // for ffmpeg
	frames int
	shown  time.Duration // how long the last one stays
}

func newFilm(t *testing.T, name string, tt *ui.Tester) *film {
	t.Helper()
	root, err := os.OpenRoot(os.Getenv("TOKENBIT_FILMS"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = root.Close() }()
	if err := root.MkdirAll(name, 0o750); err != nil {
		t.Fatal(err)
	}
	folder, err := root.OpenRoot(name)
	if err != nil {
		t.Fatal(err)
	}
	tt.SetScale(2)
	settle(t, tt)
	f := &film{Tester: tt, t: t, folder: folder}
	f.list.WriteString("ffconcat version 1.0\n")
	t.Cleanup(f.finish)
	return f
}

func (f *film) run(d time.Duration) {
	f.t.Helper()
	for range int(d / filmStep) {
		img := f.Image()
		if !bytes.Equal(img.Pix, f.last) {
			f.enlist()
			f.last = bytes.Clone(img.Pix)
			f.frames++
			out, err := f.folder.Create(f.frame())
			if err != nil {
				f.t.Fatal(err)
			}
			enc := png.Encoder{CompressionLevel: png.BestSpeed}
			if err := errors.Join(enc.Encode(out, img), out.Close()); err != nil {
				f.t.Fatal(err)
			}
		}
		f.shown += filmDelay
		f.Frame()
		f.Frame()
	}
}

func (f *film) enlist() {
	if f.shown > 0 {
		fmt.Fprintf(&f.list, "file %s\nduration %.2f\n", f.frame(), f.shown.Seconds())
	}
	f.shown = 0
}

func (f *film) frame() string { return fmt.Sprintf("%04d.png", f.frames) }

func (f *film) click(name string) {
	f.t.Helper()
	if err := f.Click(name); err != nil {
		f.t.Fatal(name, err)
	}
}

// toTheEnd takes the overview to its end and back to its top, as two fingers
// do.
func (f *film) toTheEnd() {
	f.t.Helper()
	aside := ui.Point{X: WindowWidth - 8, Y: WindowHeight / 2} // where there is nothing to point at
	pull := func(by float32) { f.Wheel(aside, 0, by, true, 0) }
	quotas := func() float32 {
		at, ok := f.Find(Say("当前额度", "Current quotas"))
		if !ok {
			f.t.Fatal("no quotas")
		}
		return at.Y
	}
	top := quotas()
	pull(WindowHeight)
	way := top - quotas()
	pull(-WindowHeight)
	for _, way := range []float32{way, -way} {
		var gone float32
		for i := range filmPulls {
			to := way * ui.EaseInOut(float32(i+1)/filmPulls)
			pull(to - gone)
			gone = to
			f.run(filmStep)
		}
		f.run(tourStay)
	}
	f.MoveTo(ui.Point{})
}

func (f *film) finish() {
	f.Close()
	f.enlist()
	if err := errors.Join(f.folder.WriteFile("frames.txt", []byte(f.list.String()), 0o600), f.folder.Close()); err != nil {
		f.t.Error(err)
	}
}

// workGoesOn is a page some time before the pictures, when more was left of
// the quotas.
func workGoesOn(t *testing.T, db *index.Store, ago time.Duration) *Screen {
	t.Helper()
	v, last := samplePageAt(t, db, Selection{}, pictureTime.Add(-ago)), samplePage(t, db, Selection{})
	v.Now, v.Windows = last.Now, last.Windows
	for i, w := range v.Windows {
		if w.Remaining != nil && *w.Remaining < 100 {
			raise(&v.Windows[i].Remaining, min(ago.Minutes()/10, 100-*w.Remaining))
		}
	}
	return v
}

func TestFilms(t *testing.T) {
	if os.Getenv("TOKENBIT_FILMS") == "" {
		t.Skip("films are made with make pictures")
	}
	inEnglish.Store(os.Getenv("TOKENBIT_FILM_LANGUAGE") == "en")
	defer inEnglish.Store(false)
	db := sampleIndex(t)
	t.Run("tour", func(t *testing.T) { filmTour(t, db) })
	t.Run("overview", func(t *testing.T) { filmOverview(t, db) })
	t.Run("models", func(t *testing.T) { filmModels(t, db) })
	t.Run("menu-bar", func(t *testing.T) { filmMenuBar(t, db) })
}

// openFilm is the window with its first page, which brings the next ones as
// they are asked for.
func openFilm(t *testing.T, name string, first *Screen, page func(Selection) *Screen) (*film, *Gate) {
	t.Helper()
	stillLogo(t)
	var gate *Gate
	gate = NewGate(func(sel Selection) { gate.Arrive(page(sel)) })
	gate.want = first.Select
	tt := ui.NewTesterWith(func() {
		gate.Mount(func() {
			Content(gate.View, ui.NewSignal(""), gate.Open, func(string) {})
			macButtons.draw()
		})
	}, WindowWidth, WindowHeight, ui.TesterOptions{Now: pictureTime})
	tt.SetTitleBar(macButtons.room())
	gate.Arrive(first)
	return newFilm(t, name, tt), gate
}

// filmTour goes through every page of the window and ends where it began, so
// that it can go round without a jump.
func filmTour(t *testing.T, db *index.Store) {
	page := func(sel Selection) *Screen { return samplePage(t, db, sel) }
	f, _ := openFilm(t, "tour", page(Selection{}), page)
	f.run(tourStay)
	f.toTheEnd()
	for _, stop := range []string{
		Say("模型分析", "Models"), Say("速度", "Speed"), Say("订阅账本", "Plan value"), Say("报告", "Report"),
		Say("配置", "Settings"), "Claude", Say("总览", "Overview"),
	} {
		f.click(stop)
		f.MoveTo(ui.Point{})
		f.run(tourStay)
	}
}

func filmOverview(t *testing.T, db *index.Store) {
	f, gate := openFilm(t, "overview", workGoesOn(t, db, time.Hour), func(sel Selection) *Screen { return samplePage(t, db, sel) })
	f.run(1200 * time.Millisecond)
	for _, ago := range []time.Duration{30 * time.Minute, 0} {
		gate.Arrive(workGoesOn(t, db, ago))
		f.run(1800 * time.Millisecond)
	}
	f.toTheEnd()
	for _, period := range []string{Say("近 7 天", "Last 7 days"), Say("账期", "Billing"), Say("今天", "Today")} {
		f.click(period)
		f.run(2 * time.Second)
	}
}

func filmModels(t *testing.T, db *index.Store) {
	sel := Selection{Page: "models", Period: "7d"}
	f, _ := openFilm(t, "models", samplePage(t, db, sel), func(sel Selection) *Screen { return samplePage(t, db, sel) })
	f.run(time.Second)
	for range 2 {
		f.click("claude-opus-5-6")
		f.run(1600 * time.Millisecond)
	}
	f.click(Say("速度", "Speed"))
	f.run(2600 * time.Millisecond)
	f.click(Say("用量", "Usage"))
	f.run(1200 * time.Millisecond)
}

func filmMenuBar(t *testing.T, db *index.Store) {
	view := ui.NewSignal(workGoesOn(t, db, 90*time.Minute))
	f := newFilm(t, "menu-bar", ui.NewTesterWith(func() {
		ui.Dynamic(func() { Glance(view.Get(), "", func() {}) })
	}, GlanceWidth, glanceSample, ui.TesterOptions{Now: pictureTime}))
	f.run(1200 * time.Millisecond)
	for _, ago := range []time.Duration{time.Hour, 30 * time.Minute, 0} {
		view.Set(workGoesOn(t, db, ago))
		f.run(1800 * time.Millisecond)
	}
}
