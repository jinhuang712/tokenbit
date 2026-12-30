package desktop

import (
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/tokenbit/src/pages"
)

// noteClock runs what a note waits for when the test says so.
type noteClock struct{ waits []*noteWait }

type noteWait struct {
	fn    func()
	ended bool
}

func (c *noteClock) after(d time.Duration, fn func()) func() {
	if d != zoomNoteHold {
		panic("a note holds for another time")
	}
	w := &noteWait{fn: fn}
	c.waits = append(c.waits, w)
	return func() { w.ended = true }
}

// waiting are the waits that go on.
func (c *noteClock) waiting() (on []*noteWait) {
	for _, w := range c.waits {
		if !w.ended {
			on = append(on, w)
		}
	}
	return on
}

func (w *noteWait) run() {
	w.ended = true
	w.fn()
}

// notedZoom is the zoom of a window, with the note that its view shows.
func notedZoom(t *testing.T, room mygo.Rectangle, w *standIn, requested int) (*windowZoom, *noteClock) {
	t.Helper()
	z, _ := zoomOn(t, "darwin", room, w, requested)
	clock := &noteClock{}
	z.note = &zoomNote{notice: ui.NewSignal(pages.ZoomNotice{}), after: clock.after}
	return z, clock
}

func most(percent int) pages.ZoomNotice {
	return pages.ZoomNotice{Percent: percent, Limit: pages.ZoomMost}
}

func least(percent int) pages.ZoomNotice {
	return pages.ZoomNotice{Percent: percent, Limit: pages.ZoomLeast}
}

func TestTheNoteTellsWhatTheWindowShows(t *testing.T) {
	in := func(z *windowZoom) { z.step(1) }
	out := func(z *windowZoom) { z.step(-1) }
	half := standIn{bounds: mygo.Rectangle{Width: 870, Height: 1129}, full: true}
	for name, c := range map[string]struct {
		room      mygo.Rectangle
		window    standIn
		requested int
		key       func(z *windowZoom)
		want      pages.ZoomNotice
	}{
		"a step in":                 {macBook, standIn{bounds: usual}, 100, in, pages.ZoomNotice{Percent: 110}},
		"a step out":                {macBook, standIn{bounds: usual}, 100, out, pages.ZoomNotice{Percent: 90}},
		"the way back":              {macBook, standIn{bounds: usual}, 125, (*windowZoom).reset, pages.ZoomNotice{Percent: 100}},
		"nothing to go back from":   {macBook, standIn{bounds: usual}, 100, (*windowZoom).reset, pages.ZoomNotice{Percent: 100}},
		"onto the smallest":         {macBook, standIn{bounds: usual}, 90, out, pages.ZoomNotice{Percent: 80}},
		"below the smallest":        {macBook, standIn{bounds: usual}, 80, out, least(80)},
		"onto the largest":          {mygo.Rectangle{}, standIn{bounds: usual}, 175, in, pages.ZoomNotice{Percent: 200}},
		"above the largest":         {mygo.Rectangle{}, standIn{bounds: usual}, 200, in, most(200)},
		"beyond the display":        {macBook, standIn{bounds: usual}, 150, in, most(150)},
		"beyond a filled window":    {macBook, standIn{bounds: mygo.Rectangle{Width: 1300, Height: 900}, maximized: true}, 125, in, most(125)},
		"a window that cannot grow": {macBook, standIn{bounds: usual, most: 1200}, 110, in, most(110)},
		"beyond half of the screen": {macBook, half, 100, in, most(80)},
		"back without room":         {macBook, half, 125, (*windowZoom).reset, pages.ZoomNotice{Percent: 80}},
	} {
		w := c.window
		z, clock := notedZoom(t, c.room, &w, c.requested)
		z.settle(mayGrow)
		if got := z.note.notice.Peek(); got != (pages.ZoomNotice{}) || len(clock.waits) != 0 {
			t.Errorf("%s: before the key it says %+v", name, got)
		}
		c.key(z)
		if got := z.note.notice.Peek(); got != c.want || got.Percent != z.effective {
			t.Errorf("%s: it says %+v, not %+v, and the window shows %d%%", name, got, c.want, z.effective)
		}
		if n := len(clock.waiting()); n != 1 {
			t.Errorf("%s: %d waits go on", name, n)
		}
	}
}

// Whatever else changes the zoom of the window says nothing of it.
func TestOnlyTheKeysBringTheNote(t *testing.T) {
	room := macBook
	w := &standIn{bounds: usual}
	z, clock := notedZoom(t, room, w, 150)
	z.workArea = func(mygo.Rectangle) mygo.Rectangle { return room }
	z.later = func(fn func()) { fn() }
	seen := map[int]bool{}
	quiet := func(what string) {
		t.Helper()
		seen[z.effective] = true
		if got := z.note.notice.Peek(); got != (pages.ZoomNotice{}) || len(clock.waits) != 0 {
			t.Errorf("%s has it say %+v", what, got)
		}
	}
	z.settle(mayGrow)
	quiet("the start")
	w.bounds.Width, w.bounds.Height = 1000, 700
	z.settle(keepSize)
	quiet("a resize")
	room = mygo.Rectangle{Width: 900, Height: 620}
	z.settle(keepSize)
	quiet("another display")
	room, w.bounds, w.maximized = macBook, macBook, true
	z.settle(keepSize)
	quiet("a maximized window")
	w.bounds, w.maximized = usual, false
	z.freed()
	quiet("the way back from there")
	w.minimized = true
	z.step(1)
	z.reset()
	quiet("a key without a window in sight")
	if len(seen) < 3 {
		t.Fatal("the zoom did not change:", seen)
	}
}

func TestEachKeyHoldsTheNoteAnew(t *testing.T) {
	z, clock := notedZoom(t, macBook, &standIn{bounds: usual}, 100)
	for range 5 { // the last two have no room
		z.step(1)
	}
	if len(clock.waits) != 5 || len(clock.waiting()) != 1 || clock.waits[4].ended {
		t.Fatal("not only the last key holds the note", len(clock.waiting()))
	}
	clock.waits[4].run()
	if got := z.note.notice.Peek(); got != (pages.ZoomNotice{}) || z.note.cancel != nil {
		t.Error("after its time it says", got)
	}
	z.step(-1)
	note := z.note
	z.unmount()
	if got := note.notice.Peek(); got != (pages.ZoomNotice{}) || len(clock.waiting()) != 0 || z.note != nil {
		t.Error("a closed window says", got)
	}
	z.step(1)
	z.reset()
	z.unmount()
	if len(clock.waits) != 6 {
		t.Error("a closed window takes keys")
	}
}

// noteIn is the note that a window shows.
func noteIn(tt *ui.Tester) string {
	for _, text := range tt.Texts() {
		if strings.Contains(text, "%") {
			return text
		}
	}
	return ""
}

func TestTheWindowShowsTheNoteForAMoment(t *testing.T) {
	d := startDesk(t, t.TempDir())
	onMain(func() {
		tt := ui.NewTester(d.view, pages.WindowWidth, pages.WindowHeight)
		defer tt.Close()
		says := func(when, want string) {
			t.Helper()
			if got := noteIn(tt); got != want {
				t.Errorf("%s the window says %q, not %q", when, got, want)
			}
		}
		const early = zoomNoteHold - 100*time.Millisecond
		tt.Advance(time.Second)
		says("at first", "")
		d.gate.Arrive(&pages.Screen{})
		tt.Resize(1300, 860)
		says("with figures", "")
		tt.Key(ui.Cmd, ui.KeyEqual)
		says("after a key", "110%")
		tt.Advance(early)
		says("for a while", "110%")
		d.gate.Arrive(&pages.Screen{})
		tt.Frame()
		says("as new figures come", "110%")
		tt.Key(ui.Cmd|ui.Shift, ui.KeyEqual)
		tt.Advance(early)
		says("after another key", "125%")
		tt.Key(ui.Cmd, ui.KeyEqual) // the fake display of MyGo has room for 125%
		tt.Advance(early)
		says("without room", "125% · 最大")
		tt.Advance(zoomNoteHold - early)
		says("after its time", "")
		tt.Advance(time.Second)
		if tt.Animating() || d.zoom.note.cancel != nil {
			t.Error("the note is not over")
		}
		d.gate.Arrive(&pages.Screen{})
		tt.Frame()
		says("with the next figures", "")
		tt.Key(ui.Cmd, ui.Key0)
		says("on the way back", "100%")
	})
}

// A window that closes under its note takes it along.
func TestANewWindowHasNoNote(t *testing.T) {
	d := openDesk(t, t.TempDir())
	drawDesk(t, d)
	var note *zoomNote
	onMain(func() {
		d.zoom.step(1)
		note = d.zoom.note
		if got := note.notice.Peek(); got.Percent != 110 {
			t.Error("the note says", got)
		}
		d.window.Close()
	})
	onMain(func() {
		if got := note.notice.Peek(); got != (pages.ZoomNotice{}) || note.cancel != nil || d.zoom.note != nil {
			t.Error("the closed window says", got)
		}
		d.open()
	})
	drawDesk(t, d)
	onMain(func() {
		if d.zoom.note == note || d.zoom.note.notice.Peek() != (pages.ZoomNotice{}) {
			t.Error("the new window says", d.zoom.note.notice.Peek())
		}
		d.zoom.step(1)
	})
	eventually(t, "the end of the note", func() bool { return d.zoom.note.notice.Peek() == pages.ZoomNotice{} })
}
