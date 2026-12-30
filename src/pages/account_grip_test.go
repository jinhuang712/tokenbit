package pages

import (
	"slices"
	"strings"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestTheSpeedOfThePointer(t *testing.T) {
	now := overviewNow
	speed := func(rest time.Duration, steps ...float32) float32 {
		var p pointerSpeed
		at, y := now, float32(100)
		p.note(at, y)
		for _, step := range steps {
			at, y = at.Add(10*time.Millisecond), y+step
			p.note(at, y)
		}
		return p.at(at.Add(rest))
	}
	for name, c := range map[string]struct{ got, want float32 }{
		"no move":        {new(pointerSpeed).at(now), 0},
		"one place":      {speed(0), 0},
		"down":           {speed(0, 5, 5, 5), 500},
		"up":             {speed(time.Millisecond, -2, -2), -200},
		"far too fast":   {speed(0, 90, 90), gripFastest},
		"and up":         {speed(0, -90, -90), -gripFastest},
		"after a rest":   {speed(2*gripRests, 5, 5, 5), 0},
		"by the last":    {speed(0, slices.Concat(slices.Repeat([]float32{0}, 20), slices.Repeat([]float32{3}, 10))...), 300},
		"back and forth": {speed(0, 8, -8), 0},
	} {
		if !nearPt(c.got, c.want) {
			t.Errorf("%s: %v, not %v", name, c.got, c.want)
		}
	}
}

const manyNames = "one two three four a b c d e f"

// scrolled waits until nothing scrolls any more under a pointer that holds an
// account, and tells in which orders the accounts showed.
func (w *accountsView) scrolled(t *testing.T, held, end string) []string {
	t.Helper()
	stands, _ := splitActiveStands(w.stands(many()))
	up, down := placesOf(stands).ends(slices.IndexFunc(stands, func(a accountStand) bool { return a.id == "account "+held }))
	shown := w.at(t, held).Y
	var orders []string
	for still := 0; still < 60; still++ {
		was := w.at(t, end).Y
		w.Frame()
		if w.at(t, end).Y != was {
			still = 0
		}
		off := w.row(held).off.Peek() // until there are no more places
		if y := w.at(t, held).Y; off > up && off < down && !within(y, shown, w.zoom) {
			t.Fatalf("the account goes from %v to %v under a pointer that rests", shown, y)
		}
		if now := w.inOrder(t); !slices.Contains(orders, now) {
			orders = append(orders, now)
		}
	}
	return orders
}

// Near an edge the page scrolls. The account stays with the pointer in every
// frame, and the others make room as they come by.
func TestTheAccountStaysWithThePointerAtAnEdge(t *testing.T) {
	low := ui.Rect{W: WindowWidth, H: 420}
	for name, c := range map[string]struct {
		open func() *accountsView
		take string
		to   func(w *accountsView, at ui.Point) float32
		end  string // the account whose place it gets to
	}{
		"panel down": {func() *accountsView {
			return openAccounts(t, many(), NewAccountOrder(nil, nil), ui.Rect{W: GlanceWidth, H: 400})
		}, "one", func(*accountsView, ui.Point) float32 { return 400 - GlanceFoot - 8 }, "four"},
		"window up": {func() *accountsView { return openQuotas(t, many(), NewAccountOrder(nil, nil), low, 1) },
			"f", func(*accountsView, ui.Point) float32 { return Band + pnHeadFade/2 }, "one"},
		"window up, larger": {func() *accountsView {
			return openQuotas(t, many(), NewAccountOrder(nil, nil), ui.Rect{W: WindowWidth * 1.5, H: 420 * 1.5}, 1.5)
		}, "f", func(*accountsView, ui.Point) float32 { return (Band + pnHeadFade/2) * 1.5 }, "one"},
	} {
		t.Run(name, func(t *testing.T) {
			w := c.open()
			at := w.take(t, c.take)
			at.Y = c.to(w, at)
			w.MoveTo(at)
			first := w.at(t, c.end).Y
			orders := w.scrolled(t, c.take, c.end)
			if w.Animating() || w.FrameRequested() || w.at(t, c.end).Y == first {
				t.Fatal("the page does not come to rest at its end", first, w.at(t, c.end).Y)
			}
			if len(orders) < 5 {
				t.Error("the others do not make room as they come by", orders)
			}
			want := w.inOrder(t)
			w.Release(at)
			settle(t, w.Tester)
			got := w.inOrder(t)
			if list := strings.Fields(got); got != want || list[0] != c.take && list[len(list)-1] != c.take {
				t.Errorf("dropped as %q, shown as %q", got, want)
			}
		})
	}
}

// Once it is let go, nothing scrolls on.
func TestNothingScrollsAfterTheDrop(t *testing.T) {
	w := openAccounts(t, many(), NewAccountOrder(nil, nil), ui.Rect{W: GlanceWidth, H: 400})
	at := w.take(t, "one")
	at.Y = 400 - GlanceFoot - 8
	w.MoveTo(at)
	w.Advance(300 * time.Millisecond)
	w.Release(at)
	was := glancePage.scroll.Y()
	if was == 0 {
		t.Fatal("the panel does not scroll")
	}
	settle(t, w.Tester)
	if now := glancePage.scroll.Y(); now != was {
		t.Error("the panel scrolls on", was, now)
	}
}

func TestThePointerHoldsWhatItDrags(t *testing.T) {
	eachView(t, func(t *testing.T, open func(*Screen, *AccountOrder) *accountsView) {
		w := open(four(), NewAccountOrder(nil, nil))
		at := w.at(t, "one")
		if w.MoveTo(at); w.Cursor() != s.CursorGrab {
			t.Fatal("the pointer cannot take the account", w.Cursor())
		}
		at = w.take(t, "one")
		if w.by(&at, 30); w.Cursor() != s.CursorGrabbing {
			t.Error("the pointer does not hold the account", w.Cursor())
		}
		w.Release(at)
		settle(t, w.Tester)
		if w.MoveTo(w.at(t, "one")); w.Cursor() != s.CursorGrab {
			t.Error("the pointer still holds the account", w.Cursor())
		}
	})
}

// The menu gives up the drag under it, though the button is still down.
func TestAMenuEndsTheDrag(t *testing.T) {
	eachView(t, func(t *testing.T, open func(*Screen, *AccountOrder) *accountsView) {
		order := NewAccountOrder(nil, nil)
		w := open(four(), order)
		w.SetSystemMenus(true)
		at := w.take(t, "one")
		w.by(&at, 100)
		w.PressButton(at, 1, 1)
		if w.Menu() == nil || w.lifted("one") {
			t.Fatal("the menu does not end the drag", w.Menu())
		}
		w.CloseMenu()
		w.by(&at, 60)
		w.Release(at)
		w.flat(t)
		if w.wants(t, "one two three four five"); order.HasCustom() {
			t.Error("the drag goes on under the menu")
		}
		at = w.take(t, "one")
		w.PressButton(at, 2, 1) // nor does another button drag on
		if w.lifted("one") {
			t.Error("two buttons drag")
		}
		w.ReleaseButton(at, 2)
		w.Release(at)
		w.flat(t)
	})
}

// A press comes before the window is made anew after a drop. It must not drag an
// account of the order before.
func TestAPressOnAnOldOrderIsNone(t *testing.T) {
	h := accountHold{free: func() {}}
	if h.leaving() {
		t.Error("a window that nobody holds is made anew")
	}
	h.beginPress()
	if h.leaving() {
		t.Error("a press ends itself")
	}
	h.pressing = false
	if !h.leaving() {
		t.Error("a press would be taken before the window is made anew")
	}
}
