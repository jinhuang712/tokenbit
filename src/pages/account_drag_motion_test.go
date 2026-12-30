package pages

import (
	"bytes"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

const testFrame = 16 * time.Millisecond // between two frames of a Tester

// row is how an account moves in the view.
func (w *accountsView) row(name string) *rowMove {
	m := glanceMoves
	if w.page {
		m = pnMoves
	}
	for row, at := range m.tables["accounts"] {
		if strings.HasSuffix(row, "\x00account "+name) {
			return at
		}
	}
	return nil
}

// shown is where each account shows.
func (w *accountsView) shown(t *testing.T) map[string]float32 {
	t.Helper()
	out := map[string]float32{}
	for _, name := range accountNames {
		if _, ok := w.Find(name); ok {
			out[name] = w.at(t, name).Y
		}
	}
	return out
}

// take presses an account and moves just so far that it comes off the page, from
// where it goes along with the pointer. It returns the pointer.
func (w *accountsView) take(t *testing.T, name string) ui.Point {
	t.Helper()
	at := w.at(t, name)
	w.Press(at, 0)
	at.Y += (gripSlop + .5) * w.zoom
	w.MoveTo(at)
	if !w.lifted(name) {
		t.Fatal(name, "does not come off the page")
	}
	return at
}

func (w *accountsView) lifted(name string) bool {
	at := w.row(name)
	return at != nil && at.lift != nil && at.lift.level.Peek() == rowHeld
}

// by moves the pointer down.
func (w *accountsView) by(at *ui.Point, way float32) {
	at.Y += way
	w.MoveTo(*at)
}

// flat fails unless every account lies on the page, with nothing left of a drag.
func (w *accountsView) flat(t *testing.T) {
	t.Helper()
	settle(t, w.Tester)
	for _, name := range accountNames[:4] {
		at := w.row(name)
		if at.level() != 0 || at.off.Peek() != 0 || at.lift.card.Peek() != 0 || at.lift.scale.Peek() != 1 {
			t.Errorf("%s is still off the page: %v, %v off, card %v, scale %v", name, at.level(), at.off.Peek(), at.lift.card.Peek(), at.lift.scale.Peek())
		}
	}
}

// sprung is where a row shows that was at rest, a while after it set off.
func sprung(from, to float32, by ui.Animation, after time.Duration) float32 {
	return from + (to-from)*float32(by.Spring.Progress(after))
}

// places goes over all rows of up to four accounts of these heights.
func places(check func(p accountPlaces, gap float32)) {
	heights := []float32{40, 64, 68, 196.5}
	var add func(p accountPlaces, gap float32)
	add = func(p accountPlaces, gap float32) {
		n := len(p.tops)
		if n >= accountsToMove {
			check(p, gap)
		}
		if n == len(heights) {
			return
		}
		top := float32(0)
		if n > 0 {
			top = p.tops[n-1] + p.heights[n-1] + gap
		}
		for _, height := range heights {
			add(accountPlaces{append(slices.Clone(p.tops), top), append(slices.Clone(p.heights), height)}, gap)
		}
	}
	add(accountPlaces{}, 0)
	add(accountPlaces{}, glanceApart)
}

// However tall the accounts are, each place is further down than the one before,
// and the rows make room exactly where the next layout has them.
func TestPlacesAreWhereTheAccountsWillStand(t *testing.T) {
	seen := 0
	places(func(p accountPlaces, gap float32) {
		for from := range p.tops {
			for to := range p.tops {
				seen++
				order := make([]int, len(p.tops))
				for i := range order {
					order[i] = i
				}
				order = slices.Insert(slices.Delete(order, from, from+1), to, from)
				y := float32(0)
				for _, i := range order {
					got := p.tops[i] + p.shift(i, from, to)
					if i == from {
						got = p.of(from, to)
					}
					if !nearPt(got, y) {
						t.Fatalf("%v from %d to %d: row %d is at %v, not at %v", p, from, to, i, got, y)
					}
					y += p.heights[i] + gap
				}
				if to > 0 && p.of(from, to) <= p.of(from, to-1) {
					t.Fatalf("%v: place %d of %d is not below the one before", p, to, from)
				}
				if got := p.nearest(from, p.of(from, to)); got != to {
					t.Fatalf("%v: %d in place %d counts for %d", p, from, to, got)
				}
			}
		}
	})
	if seen < 1152 {
		t.Error("only", seen, "cases")
	}
}

// The others make room while the account is still held, a little in each frame,
// and go home as it comes back or leaves the accounts.
func TestTheOthersMakeRoomBeforeTheDrop(t *testing.T) {
	eachView(t, func(t *testing.T, open func(*Screen, *AccountOrder) *accountsView) {
		saves := 0
		w := open(four(), NewAccountOrder(nil, func([]AccountKey) error { saves++; return nil }))
		home := w.shown(t)
		pitch := home["two"] - home["one"]
		at := w.take(t, "one")
		start := at
		goes := func(what string, move func(), to float32) {
			t.Helper()
			from := w.at(t, "two").Y
			move()
			last, steps := from, 0
			for range 60 {
				w.Frame()
				y := w.at(t, "two").Y
				if (y-last)*(to-from) < 0 || (to-y)*(to-from) < -.1 {
					t.Fatalf("%s: goes from %v over %v to %v", what, from, last, y)
				}
				if y != last {
					steps++
				}
				last = y
			}
			if !nearPt(last, to) || steps < 8 {
				t.Errorf("%s: at %v after %d steps, not at %v", what, last, steps, to)
			}
			if w.Animating() || w.FrameRequested() {
				t.Errorf("%s: asks for frames under a pointer that rests", what)
			}
		}
		goes("over the second", func() { w.by(&at, pitch-10) }, home["one"])
		goes("back", func() { w.by(&at, 20-pitch) }, home["two"])
		goes("over the third", func() { w.by(&at, 2*pitch) }, home["one"])
		goes("outside", func() { w.MoveTo(ui.Point{X: -40, Y: at.Y}) }, home["two"])
		goes("inside again", func() { w.MoveTo(at) }, home["one"])
		goes("on an old account", func() { w.MoveTo(ui.Point{X: at.X, Y: home["five"] + 10}) }, home["two"])
		if saves != 0 {
			t.Error("saved before the drop")
		}
		w.MoveTo(start)
		w.Release(start)
		w.flat(t)
		if w.wants(t, "one two three four five"); saves != 0 {
			t.Error("a drop at home is saved")
		}
	})
}

// A low account goes over a tall one and back. Each way it takes the place once,
// at the same height, and the drop leaves every account where it shows.
func TestALowAccountPassesATallOne(t *testing.T) {
	eachView(t, func(t *testing.T, open func(*Screen, *AccountOrder) *accountsView) {
		w := open(uneven(), NewAccountOrder(nil, nil))
		places := placesOf(w.stands(uneven()))
		at := w.take(t, "one")
		top := at.Y
		sweep := func(step float32) []float32 {
			var turns []float32
			was := w.row("two").off.Target()
			for off := float32(0); off <= places.of(0, 1); off += 2 {
				w.by(&at, step)
				if now := w.row("two").off.Target(); now != was {
					turns, was = append(turns, at.Y-top), now
				}
			}
			return turns
		}
		down, up := sweep(2), sweep(-2)
		half := places.of(0, 1) / 2
		if len(down) != 1 || len(up) != 1 || !within(down[0], half, 2.1) || !within(up[0], half, 2.1) {
			t.Fatalf("makes room at %v and %v, not once at %v", down, up, half)
		}
		w.MoveTo(ui.Point{X: at.X, Y: top + places.of(0, 1) - 10})
		settle(t, w.Tester)
		before := w.shown(t)
		w.Release(ui.Point{X: at.X, Y: top + places.of(0, 1) - 10})
		for name, y := range w.shown(t) {
			if !within(y, before[name], 1) {
				t.Errorf("%s jumps from %v to %v", name, before[name], y)
			}
		}
		settle(t, w.Tester)
		w.wants(t, "two one three")
		if got := w.at(t, "one").Y; !within(got, before["one"]+10, 1) {
			t.Error("the account lands at", got, "from", before["one"])
		}
	})
}

// An account that is let go on the way goes on as fast as it went, and comes to
// rest looking as if it had always been there.
func TestAnAccountKeepsItsSpeedAsItLands(t *testing.T) {
	eachView(t, func(t *testing.T, open func(*Screen, *AccountOrder) *accountsView) {
		w := open(four(), NewAccountOrder(nil, nil))
		w.MoveTo(ui.Point{X: 1, Y: 1})
		home := w.shown(t)
		at := w.take(t, "one")
		const step = 6
		for w.at(t, "one").Y-home["one"] < .6*(home["two"]-home["one"]) {
			w.by(&at, step)
		}
		last := w.at(t, "one").Y
		w.Release(at)
		first := w.at(t, "one").Y - last
		if first < step*.6 || first > step*1.8 {
			t.Errorf("goes %v in the frame after the drop, and %v in those before", first, step)
		}
		if at := w.row("one"); at.level() != rowFalls || at.lift.scale.Peek() <= 1 || at.lift.card.Peek() <= 0 {
			t.Error("the account falls flat at once", at.level(), at.lift.scale.Peek(), at.lift.card.Peek())
		}
		if !w.Animating() {
			t.Fatal("the account is there already")
		}
		w.MoveTo(ui.Point{X: 1, Y: 1})
		w.flat(t)
		w.wants(t, "two one three four five")
		other := open(four(), NewAccountOrder(chatAccounts("two", "one", "three", "four"), nil))
		other.MoveTo(ui.Point{X: 1, Y: 1})
		settle(t, other.Tester)
		if !bytes.Equal(w.Image().Pix, other.Image().Pix) {
			t.Error("the account looks different where it landed")
		}
	})
}

// Another account can be taken while the last one is still landing. Neither
// jumps, and the press counts.
func TestAnAccountIsTakenWhileAnotherLands(t *testing.T) {
	eachView(t, func(t *testing.T, open func(*Screen, *AccountOrder) *accountsView) {
		var saved []string
		w := open(four(), NewAccountOrder(nil, func(keys []AccountKey) error { saved = append(saved, namesOf(keys)); return nil }))
		pitch := w.at(t, "two").Y - w.at(t, "one").Y
		at := w.take(t, "one")
		w.by(&at, pitch+15)
		w.Release(at) // while the second one still makes room
		w.Advance(50*time.Millisecond - testFrame)
		if off := w.row("two").off.Peek(); off == 0 || w.row("one").off.Peek() == 0 {
			t.Fatal("the accounts have landed already", off)
		}
		before := w.shown(t)
		at = w.at(t, "two")
		w.Press(at, 0)
		pressed := w.shown(t)
		at.Y += gripSlop + .5
		w.MoveTo(at)
		if !w.lifted("two") || w.lifted("one") {
			t.Fatal("the press is lost")
		}
		if y := w.at(t, "two").Y; !within(y, pressed["two"], 1.5) || !within(pressed["two"], before["two"], pitch/4) {
			t.Error("the account jumps as it is taken", before["two"], pressed["two"], y)
		}
		if w.row("two").level() <= w.row("one").level() {
			t.Error("the account that lands lies on the one that is held")
		}
		w.by(&at, 2*pitch)
		settle(t, w.Tester)
		w.Release(at)
		w.flat(t)
		w.wants(t, "one three two four five")
		if want := []string{"account two account one account three account four", "account one account three account two account four"}; !slices.Equal(saved, want) {
			t.Error("saved as", saved)
		}
	})
}

// setOff checks the first frame after the last account has become the first one,
// while the first one was held over the second.
func (w *accountsView) setOff(t *testing.T, home, before map[string]float32) {
	t.Helper()
	lands := map[string]float32{"four": home["one"], "one": home["two"], "two": home["three"], "three": home["four"]}
	now := w.shown(t)
	for name, by := range map[string]ui.Animation{"one": accountLands, "two": accountParts} {
		if want := sprung(before[name], lands[name], by, testFrame); !within(now[name], want, 1) {
			t.Errorf("%s jumps from %v to %v, not to %v", name, before[name], now[name], want)
		}
	}
	for _, name := range []string{"three", "four"} { // which were at rest, and glide as ever
		if gone := (now[name] - home[name]) / (lands[name] - home[name]); gone <= 0 || gone > .15 {
			t.Errorf("%s has gone %v of its way in a frame", name, gone)
		}
	}
	if now["five"] != home["five"] {
		t.Error("the old account moves", home["five"], now["five"])
	}
}

// Another order, or new figures, can come from elsewhere while an account is
// held. As it is let go, each account sets off from where it shows.
func TestWhatComesDuringADragTakesOverSmoothly(t *testing.T) {
	all := chatAccounts("one", "two", "three", "four")
	for name, end := range map[string]func(w *accountsView, at ui.Point){
		"Escape":            func(w *accountsView, _ ui.Point) { w.Key(0, ui.KeyEscape) },
		"another app":       func(w *accountsView, _ ui.Point) { w.SetFocused(false) },
		"a drop beside all": func(w *accountsView, at ui.Point) { w.Release(ui.Point{X: -40, Y: at.Y}) },
	} {
		t.Run(name, func(t *testing.T) {
			eachView(t, func(t *testing.T, open func(*Screen, *AccountOrder) *accountsView) {
				order := NewAccountOrder(nil, nil)
				w := open(four(), order)
				home := w.shown(t)
				at := w.take(t, "one")
				w.by(&at, home["two"]-home["one"]-10)
				settle(t, w.Tester)
				if err := order.Reorder(all, all, 3, 0); err != nil {
					t.Fatal(err)
				}
				w.view.Set(share(44))
				w.Frame()
				before := w.shown(t)
				if w.HasExactText("44") || !nearPt(before["two"], home["one"]) {
					t.Fatal("the window does not wait for the drag")
				}
				end(w, at)
				w.setOff(t, home, before)
				w.flat(t)
				if w.wants(t, "four one two three five"); !w.HasExactText("44") {
					t.Error("the figures did not come in")
				}
				w.Release(at)
				w.drag(t, "two", "four", -5)
				w.flat(t)
				w.wants(t, "two four one three five")
			})
		})
	}
}

// An account that cannot stay where it was dropped goes back the way it came.
func TestAnAccountGoesHomeWhenItsOrderIsNotSaved(t *testing.T) {
	eachView(t, func(t *testing.T, open func(*Screen, *AccountOrder) *accountsView) {
		w := open(four(), NewAccountOrder(nil, func([]AccountKey) error { return errors.New("the disk is full") }))
		home := w.shown(t)
		at := w.take(t, "one")
		w.by(&at, home["three"]-home["one"])
		settle(t, w.Tester)
		before, remakes := w.shown(t), len(w.Remakes())
		w.Release(at)
		for name, by := range map[string]ui.Animation{"one": accountLands, "two": accountParts, "three": accountParts} {
			if got, want := w.at(t, name).Y, sprung(before[name], home[name], by, testFrame); !within(got, want, 1) {
				t.Errorf("%s goes to %v, not to %v", name, got, want)
			}
		}
		w.flat(t)
		if w.wants(t, "one two three four five"); len(w.Remakes()) != remakes {
			t.Error("the window is made anew for nothing")
		}
	})
}

// Escape gives up the drag, and what the pointer does until it lets go. After
// that Escape is for the window again, as to close the panel.
func TestEscapeEndsOnlyTheDrag(t *testing.T) {
	stillLogo(t)
	escapes, saves := 0, 0
	order := NewAccountOrder(nil, func([]AccountKey) error { saves++; return nil })
	w := &accountsView{order: order, zoom: 1}
	w.view = ui.NewSignal(four())
	w.open(t, panelSize, func() {
		ui.Shortcut(0, ui.KeyEscape, func() { escapes++ })
		GlancePanel(w.view, func() string { return "" }, func() {}, order)
	})
	w.Key(0, ui.KeyEscape)
	if escapes != 1 {
		t.Fatal("the panel keeps Escape without a drag")
	}
	home := w.shown(t)
	at := w.take(t, "one")
	w.by(&at, 120)
	w.Key(0, ui.KeyEscape)
	if escapes != 1 || w.lifted("one") {
		t.Fatal("Escape does not end the drag")
	}
	w.by(&at, 60)
	w.flat(t)
	if got := w.shown(t); got["one"] != home["one"] || got["two"] != home["two"] {
		t.Error("the accounts did not go home", got, home)
	}
	w.Key(0, ui.KeyEscape)
	if escapes != 2 {
		t.Error("Escape is lost after a drag")
	}
	w.by(&at, 60)
	w.Release(at)
	w.flat(t)
	if w.wants(t, "one two three four five"); saves != 0 {
		t.Error("the drag goes on after Escape")
	}
	w.drag(t, "two", "one", -5)
	w.flat(t)
	w.wants(t, "two one three four five")
}

// Where less motion is wanted, an account still goes along with the pointer, and
// the others stand in their new places at once.
func TestADragWithLessMotion(t *testing.T) {
	eachView(t, func(t *testing.T, open func(*Screen, *AccountOrder) *accountsView) {
		w := open(four(), NewAccountOrder(nil, nil))
		w.SetReduceMotion(true)
		home := w.shown(t)
		at := w.take(t, "one")
		way := home["two"] - home["one"] - 10
		w.by(&at, way)
		if got := w.shown(t); !within(got["one"], home["one"]+way, .6) || !nearPt(got["two"], home["one"]) || got["three"] != home["three"] {
			t.Error("the accounts are not in place", got, home)
		}
		if at := w.row("one"); at.lift.scale.Peek() != 1 || at.level() != rowHeld {
			t.Error("the account grows")
		}
		settle(t, w.Tester)
		if w.row("one").lift.card.Peek() != 1 {
			t.Error("the account has no card")
		}
		w.Key(0, ui.KeyEscape)
		if got := w.shown(t); got["one"] != home["one"] || got["two"] != home["two"] {
			t.Error("the accounts are not home", got, home)
		}
		w.Release(at)
		w.flat(t)
		w.drag(t, "one", "two", 0)
		if got := w.shown(t); got["two"] != home["one"] || got["one"] != home["two"] {
			t.Error("the drop is not in place", got, home)
		}
		w.flat(t)
	})
}

// A row that has already come to rest after making room glides smoothly back
// when waiting figures make an account above it old, so its final y matches its
// original y.
func TestAPartedRowGlidesWhenAnAccountAboveBecomesOld(t *testing.T) {
	eachView(t, func(t *testing.T, open func(*Screen, *AccountOrder) *accountsView) {
		w := open(four(), NewAccountOrder(nil, nil))
		home := w.shown(t)
		pitch := home["two"] - home["one"]
		at := w.take(t, "four")
		w.MoveTo(ui.Point{X: at.X, Y: home["two"]})
		settle(t, w.Tester) // two and three now rest at +pitch
		before := w.shown(t)
		if !within(before["two"], home["two"]+pitch, 1) || !within(before["three"], home["three"]+pitch, 1) {
			t.Fatalf("rows did not part and rest: before=%v home=%v", before, home)
		}
		updated := four()
		updated.Windows[0] = stale(updated.Windows[0], 3*time.Hour) // "one" becomes old while waiting
		w.view.Set(updated)
		w.Release(ui.Point{X: at.X, Y: home["two"]})
		after := w.shown(t)
		for _, name := range []string{"two", "three"} {
			if !within(after[name], before[name], pitch/3) {
				t.Errorf("%s snapped from %v to %v instead of gliding back to %v", name, before[name], after[name], home[name])
			}
		}
		settle(t, w.Tester)
		for _, name := range []string{"two", "three", "four"} {
			if at := w.row(name); at.level() != 0 || at.off.Peek() != 0 || at.lift.card.Peek() != 0 || at.lift.scale.Peek() != 1 {
				t.Errorf("%s did not come to rest: %+v", name, at)
			}
		}
		w.wants(t, "four two three one five")
	})
}

// Pressing a row that is still settling holds it under the pointer; releasing
// without dragging lets it finish settling.
func TestPressingASettlingRowHoldsItInPlace(t *testing.T) {
	eachView(t, func(t *testing.T, open func(*Screen, *AccountOrder) *accountsView) {
		w := open(four(), NewAccountOrder(nil, nil))
		pitch := w.at(t, "two").Y - w.at(t, "one").Y
		at := w.take(t, "one")
		w.by(&at, pitch+15)
		w.Release(at)
		w.Advance(30*time.Millisecond - testFrame)
		catch := w.at(t, "two")
		w.Press(catch, 0)
		w.Advance(300 * time.Millisecond)
		if got := w.at(t, "two").Y; !within(got, catch.Y, 1) {
			t.Fatalf("the held row slipped from %v to %v", catch.Y, got)
		}
		w.Release(catch)
		w.flat(t)
		w.wants(t, "two one three four five")
	})
}

// When the dragged account itself becomes old in waiting figures, its rebuilt
// row still falls smoothly from its lifted state instead of flattening at once.
func TestADraggedAccountThatBecomesOldStillLandsSmoothly(t *testing.T) {
	eachView(t, func(t *testing.T, open func(*Screen, *AccountOrder) *accountsView) {
		w := open(four(), NewAccountOrder(nil, nil))
		home := w.shown(t)
		at := w.take(t, "one")
		w.MoveTo(ui.Point{X: at.X, Y: home["two"] + 10})
		updated := four()
		updated.Windows[0] = stale(updated.Windows[0], 3*time.Hour) // "one" becomes old
		w.view.Set(updated)
		w.Release(ui.Point{X: at.X, Y: home["two"] + 10})
		if row := w.row("one"); row.level() != rowFalls || row.lift.scale.Peek() <= 1 || row.lift.card.Peek() <= 0 {
			t.Errorf("the newly stale row flattened at once: level=%v lift=%+v", row.level(), row.lift)
		}
		settle(t, w.Tester)
		if row := w.row("one"); row.level() != 0 || row.lift.card.Peek() != 0 || row.lift.scale.Peek() != 1 {
			t.Errorf("the newly stale row did not settle: level=%v card=%v scale=%v", row.level(), row.lift.card.Peek(), row.lift.scale.Peek())
		}
		w.wants(t, "two three four one five")
	})
}

// Dropping outside the accounts drops any throw speed, matching Escape.
func TestAnOutsideDropDropsThrowSpeed(t *testing.T) {
	eachView(t, func(t *testing.T, open func(*Screen, *AccountOrder) *accountsView) {
		w := open(four(), NewAccountOrder(nil, nil))
		home := w.shown(t)
		at := w.take(t, "one")
		for range 4 {
			at.Y += 18
			w.MoveTo(at)
		}
		out := ui.Point{X: -40, Y: at.Y + 18}
		w.MoveTo(out)
		before := w.at(t, "one").Y
		w.Release(out)
		if after := w.at(t, "one").Y; after > before {
			t.Errorf("the cancelled row kept going downward from %v to %v (home %v)", before, after, home["one"])
		}
		w.flat(t)
		w.wants(t, "one two three four five")
	})
}
