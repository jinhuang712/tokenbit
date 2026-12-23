package main

import (
	"bytes"
	"errors"
	"fmt"
	"image/png"
	"os"
	"strings"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/tokenbit/internal/index"
)

// The moving pictures of the README. TestFilms draws their frames, and
// tools/films.sh makes the films of them:
//
//	make films

const (
	filmStep  = 32 * time.Millisecond // two frames of the window
	filmDelay = 30 * time.Millisecond // a GIF counts in hundredths of a second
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

func (f *film) finish() {
	f.Close()
	f.enlist()
	if err := errors.Join(f.folder.WriteFile("frames.txt", []byte(f.list.String()), 0o600), f.folder.Close()); err != nil {
		f.t.Error(err)
	}
}

// workGoesOn is a page some time before the pictures, when more was left of
// the quotas.
func workGoesOn(t *testing.T, db *index.Store, ago time.Duration) *screen {
	t.Helper()
	v, last := samplePageAt(t, db, selection{}, pictureTime.Add(-ago)), samplePage(t, db, selection{})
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
		t.Skip("films are made with make films")
	}
	inEnglish.Store(os.Getenv("TOKENBIT_FILM_LANGUAGE") == "en")
	defer inEnglish.Store(false)
	db := sampleIndex(t)
	t.Run("overview", func(t *testing.T) { filmOverview(t, db) })
	t.Run("models", func(t *testing.T) { filmModels(t, db) })
	t.Run("menu-bar", func(t *testing.T) { filmMenuBar(t, db) })
}

// openFilm is the window with its first page, which brings the next ones as
// they are asked for.
func openFilm(t *testing.T, name string, first *screen, page func(selection) *screen) (*film, *screenGate) {
	t.Helper()
	var gate *screenGate
	gate = newScreenGate(func(sel selection) { gate.arrive(page(sel)) })
	gate.want = first.Select
	tt := ui.NewTesterWith(func() {
		gate.mount(func() {
			renderDesktopContent(gate.view, ui.NewSignal(""), gate.open, func(string) {})
			sampleMark(s.Left(24), s.Bottom(66))
			macButtons.draw()
		})
	}, desktopWindowWidth, desktopWindowHeight, ui.TesterOptions{Now: pictureTime})
	tt.SetTitleBar(macButtons.room())
	gate.arrive(first)
	return newFilm(t, name, tt), gate
}

func filmOverview(t *testing.T, db *index.Store) {
	f, gate := openFilm(t, "overview", workGoesOn(t, db, time.Hour), func(sel selection) *screen { return samplePage(t, db, sel) })
	f.run(1200 * time.Millisecond)
	for _, ago := range []time.Duration{30 * time.Minute, 0} {
		gate.arrive(workGoesOn(t, db, ago))
		f.run(1800 * time.Millisecond)
	}
	for _, period := range []string{say("7 天", "7 days"), say("账期", "Cycle"), say("今天", "Today")} {
		f.click(period)
		f.run(2 * time.Second)
	}
}

func filmModels(t *testing.T, db *index.Store) {
	sel := selection{Page: "models", Period: "7d"}
	f, _ := openFilm(t, "models", samplePage(t, db, sel), func(sel selection) *screen { return samplePage(t, db, sel) })
	f.run(time.Second)
	for range 2 {
		f.click("claude-opus-5-6")
		f.run(1600 * time.Millisecond)
	}
	f.click(say("速度", "Speed"))
	f.run(2600 * time.Millisecond)
	f.click(say("用量", "Usage"))
	f.run(1200 * time.Millisecond)
}

func filmMenuBar(t *testing.T, db *index.Store) {
	view := ui.NewSignal(workGoesOn(t, db, 90*time.Minute))
	f := newFilm(t, "menu-bar", ui.NewTesterWith(func() {
		ui.Dynamic(func() { glance(view.Get(), "", func() {}) })
		sampleMark(s.Right(20), s.Top(17))
	}, glanceWidth, 458, ui.TesterOptions{Now: pictureTime}))
	f.run(1200 * time.Millisecond)
	for _, ago := range []time.Duration{time.Hour, 30 * time.Minute, 0} {
		view.Set(workGoesOn(t, db, ago))
		f.run(1800 * time.Millisecond)
	}
}
