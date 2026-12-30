package pages

import (
	"image/color"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestTheNoteOfAZoomSaysHowFarItWent(t *testing.T) {
	for notice, want := range map[ZoomNotice]words{
		{Percent: 125}:                  {"125%", "125%"},
		{Percent: 150, Limit: ZoomMost}: {"150% · 最大", "150% · Max"},
		{Percent: 80, Limit: ZoomLeast}: {"80% · 最小", "80% · Min"},
	} {
		zh := notice.text()
		inEnglish.Store(true)
		en := notice.text()
		inEnglish.Store(false)
		if zh != want.zh || en != want.en {
			t.Errorf("%+v says %q and %q", notice, zh, en)
		}
	}
}

// notedWindow is the content of the window with the note of the zoom.
type notedWindow struct {
	*ui.Tester
	view    *ui.Signal[*Screen]
	failure *ui.Signal[string]
	notice  *ui.Signal[ZoomNotice]
}

// notedScreen is a page that leaves the corner of the note free.
func notedScreen() *Screen {
	v := figuredScreen(pairs())
	v.Select.Subscription = "chatgpt"
	return v
}

func openNoted(t *testing.T) notedWindow {
	t.Helper()
	stillLogo(t)
	w := notedWindow{nil, ui.NewSignal(notedScreen()), ui.NewSignal(""), ui.NewSignal(ZoomNotice{})}
	w.Tester = ui.NewTesterWith(func() {
		Content(w.view, w.failure, func(Selection) {}, func(string) {}, func() { ZoomHUD(w.notice) })
	}, WindowWidth, WindowHeight, ui.TesterOptions{Now: overviewNow})
	t.Cleanup(w.Close)
	settle(t, w.Tester)
	return w
}

func (w notedWindow) tell(notice ZoomNotice) {
	w.notice.Set(notice)
	w.Frame()
}

// ground is the color just inside the left edge of a note that was there.
func (w notedWindow) ground(text ui.Rect) color.RGBA {
	return w.Image().RGBAAt(int(text.X)-pnZoomPadX/2, int(text.Center().Y))
}

func TestTheNoteStandsInTheCornerAboveTheTrouble(t *testing.T) {
	const trouble = "无法更新本地索引"
	w := openNoted(t)
	check := func(when string, foot float32) {
		t.Helper()
		text, ok := w.Find("150% · 最大")
		if !ok {
			t.Fatal(when, "there is no note", w.Texts())
		}
		right, bottom := WindowWidth-text.X-text.W, foot-text.Y-text.H
		if !nearPt(right, pnZoomAside+pnZoomPadX) || !nearPt(bottom, pnZoomAside+pnZoomPadY) {
			t.Errorf("%s the text ends %v from the right and %v from the foot", when, right, bottom)
		}
	}
	w.tell(ZoomNotice{Percent: 150, Limit: ZoomMost})
	check("alone", WindowHeight)
	w.failure.Set(trouble)
	w.Frame()
	line, ok := w.Find(trouble)
	if !ok {
		t.Fatal("the trouble does not show")
	}
	check("over the trouble", line.Y-troublePad)
	w.view.Set(nil) // before the first figures
	w.Frame()
	check("while the window waits", line.Y-troublePad)
}

// The note is there at once, stays as it is while new figures come, and fades
// with its last text.
func TestTheNoteShowsAtOnceAndFades(t *testing.T) {
	w := openNoted(t)
	w.tell(ZoomNotice{Percent: 125})
	text, _ := w.Find("125%")
	lit, bare := plain(pnRaise), plain(pnBase)
	if got := w.ground(text); got != lit {
		t.Fatal("in its first frame the note is", got)
	}
	w.view.Set(notedScreen())
	w.Frame()
	if at, _ := w.Find("125%"); at != text || w.ground(text) != lit {
		t.Error("new figures moved the note", at)
	}
	settle(t, w.Tester)
	w.tell(ZoomNotice{})
	if w.HasText("125%") || !w.Animating() {
		t.Error("the note does not go")
	}
	w.Advance(pnSoftTime / 4)
	if got := w.ground(text); got.R <= bare.R || got.R >= lit.R {
		t.Error("on its way out the note is", got)
	}
	w.Advance(pnSoftTime)
	if got := w.ground(text); got != bare || w.Animating() {
		t.Error("the note leaves", got)
	}
}

// A key that comes as the note fades has it stand again.
func TestAFadingNoteComesBack(t *testing.T) {
	w := openNoted(t)
	w.tell(ZoomNotice{Percent: 150, Limit: ZoomMost})
	w.tell(ZoomNotice{})
	w.Advance(pnSoftTime / 4)
	w.tell(ZoomNotice{Percent: 125})
	text, ok := w.Find("125%")
	if got := w.ground(text); !ok || got != plain(pnRaise) {
		t.Fatal("the note is", got)
	}
	w.Advance(time.Second)
	if !w.HasExactText("125%") || w.HasText("150%") {
		t.Error("the window shows", w.Texts())
	}
}

func TestTheNoteLetsThePointerAndTheKeysThrough(t *testing.T) {
	const side = 300
	notice := ui.NewSignal(ZoomNotice{Percent: 100})
	clicks, scrolled := 0, ui.NewScrollState()
	tt := ui.NewTester(func() {
		ui.ZStack().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
			ui.ScrollView().TrackScroll(scrolled).Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
				ui.Box().Label("page").Focusable().OnClick(func() { clicks++ }).Style(s.Width(s.Fill), s.Height(3*side))
			})
			ZoomHUD(notice)
		})
	}, side, side)
	defer tt.Close()
	text, ok := tt.Find("100%")
	if !ok {
		t.Fatal("there is no note")
	}
	tt.ClickAt(text.Center())
	tt.Scroll(text.Center(), 0, side/2)
	tt.Advance(time.Second)
	if clicks != 1 || scrolled.Y() != side/2 {
		t.Errorf("%d clicks and %v of scrolling reached the page", clicks, scrolled.Y())
	}
	for range 3 {
		tt.Key(0, ui.KeyTab)
		if tt.Focused("100%") {
			t.Error("the note took the focus")
		}
	}
	if !tt.Focused("page") {
		t.Error("the page has lost the focus")
	}
}
