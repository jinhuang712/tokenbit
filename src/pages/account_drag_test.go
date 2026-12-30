package pages

import (
	"bytes"
	"cmp"
	"errors"
	"image/color"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/tokenbit/src/index"
	"github.com/jinhuang712/tokenbit/src/meter"
)

// accountsView is a window that shows the accounts of an order.
type accountsView struct {
	refreshed
	order *AccountOrder
	page  bool // the main window, and not the panel
	zoom  float32
	muted []string
	went  []Selection
}

var (
	panelSize  = ui.Rect{W: GlanceWidth, H: 700}
	windowSize = ui.Rect{W: WindowWidth, H: WindowHeight}
)

// openAccounts is the panel of the menu bar.
func openAccounts(t *testing.T, v *Screen, order *AccountOrder, size ui.Rect) *accountsView {
	t.Helper()
	w := &accountsView{order: order, zoom: 1}
	w.view = ui.NewSignal(v)
	w.open(t, size, func() { GlancePanel(w.view, func() string { return "" }, func() {}, order) })
	return w
}

// openQuotas is the main window, scrolled down as far as it takes to have the last
// of the accounts in sight.
func openQuotas(t *testing.T, v *Screen, order *AccountOrder, size ui.Rect, zoom float32) *accountsView {
	t.Helper()
	kept := pnScroll
	pnScroll = &scrollPlaces{parts: map[scrollPart]*ui.ScrollState{}}
	t.Cleanup(func() { pnScroll = kept })
	w := &accountsView{order: order, page: true, zoom: zoom}
	w.view = ui.NewSignal(v)
	w.open(t, size, func() {
		ContentWindow(Window{
			View: w.view, Failure: ui.NewSignal(""),
			Choose: func(sel Selection) { w.went = append(w.went, sel) }, Silence: func(key string) { w.muted = append(w.muted, key) },
			Order: order,
		})
	})
	w.SetZoom(zoom)
	settle(t, w.Tester)
	if accounts := pnAccounts(v); len(accounts) > 0 && pnIsOverview(v.Select.Page) {
		last := accounts[len(accounts)-1]
		box, ok := w.Find(pnWindowLabel(last.windows[0], v.Now))
		if !ok {
			t.Fatal("no last account", w.Texts())
		}
		if below := box.Y + box.H + pnQuotaFoot*zoom - size.H; below > 0 {
			w.Scroll(ui.Point{X: size.W - 8, Y: size.H / 2}, 0, below)
			settle(t, w.Tester)
		}
	}
	return w
}

func (w *accountsView) open(t *testing.T, size ui.Rect, draw func()) {
	t.Helper()
	stillLogo(t)
	w.Tester = ui.NewTesterWith(draw, size.W, size.H, ui.TesterOptions{Now: overviewNow})
	t.Cleanup(w.Close)
	settle(t, w.Tester)
}

// at is the name of an account.
func (w *accountsView) at(t *testing.T, name string) ui.Point {
	t.Helper()
	box, ok := w.Find(name)
	if !ok {
		t.Fatal("no account", name, w.Texts())
	}
	return box.Center()
}

// shows are the accounts from top to bottom.
func (w *accountsView) shows(t *testing.T) string {
	t.Helper()
	names := slices.DeleteFunc(slices.Clone(accountNames), func(name string) bool { _, ok := w.Find(name); return !ok })
	slices.SortFunc(names, func(a, b string) int { return int(w.at(t, a).Y - w.at(t, b).Y) })
	return strings.Join(names, " ")
}

func (w *accountsView) wants(t *testing.T, order string) {
	t.Helper()
	if got := w.shows(t); got != order {
		t.Fatalf("the accounts stand as %q, not as %q", got, order)
	}
}

// lift presses an account and begins to drag it.
func (w *accountsView) lift(t *testing.T, name string) {
	t.Helper()
	at := w.at(t, name)
	w.Press(at, 0)
	w.MoveTo(ui.Point{X: at.X, Y: at.Y + 6*w.zoom})
}

// drag takes an account by its name and drops it a little over or under the
// name of another one.
func (w *accountsView) drag(t *testing.T, name, to string, off float32) {
	t.Helper()
	w.lift(t, name)
	at := w.at(t, to)
	at.Y += off * w.zoom
	w.MoveTo(at)
	w.Release(at)
}

const pastRow = 28 // from the name of an account down, though not halfway to the next one

// eachView runs a check in the panel and in the main window.
func eachView(t *testing.T, check func(t *testing.T, open func(*Screen, *AccountOrder) *accountsView)) {
	t.Helper()
	t.Run("panel", func(t *testing.T) {
		check(t, func(v *Screen, order *AccountOrder) *accountsView { return openAccounts(t, v, order, panelSize) })
	})
	t.Run("window", func(t *testing.T) {
		check(t, func(v *Screen, order *AccountOrder) *accountsView { return openQuotas(t, v, order, windowSize, 1) })
	})
}

// four are current accounts, and a fifth one with an old reading.
func four() *Screen {
	v := quotaScreen(Selection{}, 10, 30, 50, 70, 90)
	v.Windows[4] = stale(v.Windows[4], 5*time.Hour)
	return v
}

func TestAnAccountIsDraggedToItsPlace(t *testing.T) {
	eachView(t, func(t *testing.T, open func(*Screen, *AccountOrder) *accountsView) {
		saves := 0
		w := open(four(), NewAccountOrder(nil, func([]AccountKey) error { saves++; return nil }))
		w.wants(t, "one two three four five")
		for _, step := range []struct {
			name, to string
			off      float32
			want     string
		}{
			{"three", "one", -5, "three one two four five"},
			{"three", "two", pastRow, "one two three four five"},
			{"one", "four", pastRow, "two three four one five"},
			{"one", "one", 0, "two three four one five"},        // where it is
			{"two", "two", pastRow, "two three four one five"},  // not halfway to the next place
			{"four", "four", -20, "two three four one five"},    // nor to the one before
			{"four", "one", pastRow, "two three one four five"}, // past the last place there is
		} {
			was := saves
			before := w.shows(t)
			w.drag(t, step.name, step.to, step.off)
			settle(t, w.Tester)
			if w.wants(t, step.want); (saves != was) != (before != step.want) {
				t.Errorf("%+v was saved %d times", step, saves-was)
			}
		}
		for _, at := range slices.Concat(w.OwnedWrites(), w.Untracked(), w.StaticEffects()) {
			if strings.Contains(at, "account_") {
				t.Error("a signal is written, or read once, as the view is made:", at)
			}
		}
	})
}

// Both windows show an order at once, without new figures, and glide to it.
func TestBothViewsShareTheOrder(t *testing.T) {
	order := NewAccountOrder(nil, nil)
	views := map[string]*accountsView{
		"panel": openAccounts(t, four(), order, panelSize), "window": openQuotas(t, four(), order, windowSize, 1),
	}
	follow := func(want string, act func()) {
		t.Helper()
		type way struct{ from, to, between float32 }
		from := map[string]float32{}
		for name, w := range views {
			from[name] = w.at(t, "one").Y
		}
		act()
		for name, w := range views {
			w.Frame()
			w.Frame()
			on := way{from: from[name], between: w.at(t, "one").Y}
			if !w.Animating() {
				t.Errorf("the %s does not glide", name)
			}
			settle(t, w.Tester)
			on.to = w.at(t, "one").Y
			if on.from == on.to || (on.between-on.from)*(on.to-on.between) <= 0 {
				t.Errorf("the %s jumps: %+v", name, on)
			}
			w.wants(t, want)
		}
	}
	follow("four one two three five", func() { views["panel"].drag(t, "four", "one", -5) })
	follow("four two one three five", func() { views["window"].drag(t, "two", "one", -5) })
	follow("one two three four five", func() {
		if err := order.Reset(); err != nil {
			t.Fatal(err)
		}
	})
}

// The rows stand where the table says, also in another order, and a window with
// an order looks like one without.
func TestAnOrderLeavesTheLayout(t *testing.T) {
	v := four()
	plainPanel := ui.NewTesterWith(func() { Glance(v, "", func() {}) }, panelSize.W, panelSize.H, ui.TesterOptions{Now: overviewNow})
	t.Cleanup(plainPanel.Close)
	settle(t, plainPanel)
	want := plainPanel.Image()
	panel := openAccounts(t, v, NewAccountOrder(nil, nil), panelSize)
	if !bytes.Equal(panel.Image().Pix, want.Pix) {
		t.Error("the panel looks different")
	}
	bare := openQuotas(t, v, nil, windowSize, 1)
	want = bare.Image()
	page := openQuotas(t, v, NewAccountOrder(nil, nil), windowSize, 1)
	if !bytes.Equal(page.Image().Pix, want.Pix) {
		t.Error("the window looks different")
	}
	order := NewAccountOrder(chatAccounts("three", "one", "four", "two"), nil)
	for name, c := range map[string]struct {
		w     *accountsView
		moves *moves
	}{"panel": {openAccounts(t, v, order, panelSize), glanceMoves}, "window": {openQuotas(t, v, order, windowSize, 1), pnMoves}} {
		c.w.wants(t, "three one four two five")
		first := c.w.at(t, "three").Y
		for _, one := range accountNames[:4] { // the name of the fifth has its age below it
			if y, at := c.w.at(t, one).Y-first, c.moves.tables["accounts"]["account chatgpt\x00account "+one].y; !nearPt(y, at) {
				t.Errorf("%s: %s stands at %v, not at %v", name, one, y, at)
			}
		}
	}
}

func chatAccounts(names ...string) []AccountKey {
	keys := chat(names...)
	for i := range keys {
		keys[i].Account = "account " + keys[i].Account
	}
	return keys
}

// uneven are three accounts, of which the second one is much taller.
func uneven() *Screen {
	v := quotaScreen(Selection{}, 10, 30, 50)
	for _, currency := range []string{"USD", "EUR", "CNY"} { // which take a second line
		used := 5.
		v.Observations = append(v.Observations, index.ObservationView{
			Client: "codex", Subscription: "chatgpt", Account: "account two", Kind: meter.ObservationBudget, Currency: currency,
			AsOf: overviewNow.Add(-time.Minute), UsedPercent: &used,
		})
	}
	return v
}

// stands is where the accounts of a screen stand in either view.
func (w *accountsView) stands(v *Screen) []accountStand {
	if w.page {
		return pnQuotaStands(pnAccounts(v))
	}
	return glanceStands(v, pnAccounts(v))
}

// Accounts with more windows are taller. An account changes its place halfway
// between that and the next one, as far as its middle goes from one to the other.
func TestAccountsOfDifferentHeights(t *testing.T) {
	eachView(t, func(t *testing.T, open func(*Screen, *AccountOrder) *accountsView) {
		order := NewAccountOrder(nil, nil)
		w := open(uneven(), order)
		places := placesOf(w.stands(uneven()))
		if tall, low := places.heights[1], places.heights[0]; tall < 1.5*low {
			t.Fatal("the heights are alike:", tall, low)
		}
		half := places.of(0, 1) / 2
		for _, c := range []struct {
			name string
			way  float32
			want string
		}{
			{"one", half - 2, "one two three"}, {"one", half + 2, "two one three"},
			{"two", places.of(1, 0)/2 - places.tops[1]/2 + 2, "one two three"},
			{"two", places.of(1, 0)/2 - places.tops[1]/2 - 2, "two one three"},
		} {
			if err := order.Reset(); err != nil {
				t.Fatal(err)
			}
			settle(t, w.Tester)
			w.wants(t, "one two three")
			from := w.at(t, c.name)
			w.Press(from, 0)
			w.MoveTo(ui.Point{X: from.X, Y: from.Y + gripSlop})
			w.MoveTo(ui.Point{X: from.X, Y: from.Y + gripSlop + 1}) // from here on the account goes along
			from.Y += gripSlop + c.way
			w.MoveTo(from)
			w.Release(from)
			settle(t, w.Tester)
			w.wants(t, c.want)
		}
	})
}

// A drop in the space under the last current account puts it at the end. One on
// an old account, which has no place, or out of the accounts does nothing, nor
// does one that is given up.
func TestADragThatEndsElsewhereChangesNothing(t *testing.T) {
	eachView(t, func(t *testing.T, open func(*Screen, *AccountOrder) *accountsView) {
		saves := 0
		order := NewAccountOrder(nil, func([]AccountKey) error { saves++; return nil })
		w := open(four(), order)
		old := w.at(t, "five")
		stands := func(what string) {
			t.Helper()
			if saves != 0 || order.HasCustom() {
				t.Fatal("an order is saved after", what, order.Keys())
			}
			settle(t, w.Tester)
			w.wants(t, "one two three four five")
			was := w.Image()
			w.view.Set(four())
			settle(t, w.Tester)
			if !bytes.Equal(was.Pix, w.Image().Pix) {
				t.Error("something of the drag stays after", what)
			}
		}
		edge := ui.Point{X: old.X, Y: Band / 2} // the head of the page
		if !w.page {
			edge.Y = panelEnd(t, w.Tester) - GlanceFoot/2
		}
		// Each would be another place for the second account, if it were one.
		for what, at := range map[string]ui.Point{
			"an old account": old, "the head or the foot": edge, "outside": {X: old.X, Y: -40}, "beside": {X: -30, Y: old.Y - 100},
		} {
			w.lift(t, "two")
			w.MoveTo(w.at(t, "four"))
			w.MoveTo(at)
			w.Release(at)
			stands(what)
		}
		w.lift(t, "one")
		w.MoveTo(w.at(t, "three"))
		w.Key(0, ui.KeyEscape)
		w.MoveTo(w.at(t, "four"))
		w.Release(w.at(t, "four"))
		stands("Escape")

		w.drag(t, "two", "two", 0)
		stands("a drop where it was")

		// The old account stays where it is.
		w.drag(t, "five", "one", -5)
		stands("a drag of an old account")

		// Just above the old account there is still room at the end.
		w.lift(t, "one")
		at := w.at(t, "five")
		at.Y -= glanceName/2 + 2
		if w.page { // its age is below its name
			at.Y = w.at(t, "four").Y - pnSmallSquare.width()/2 - 6 + pnQuotaRow + pnQuotaOldGap - 2
		}
		w.MoveTo(at)
		w.Release(at)
		settle(t, w.Tester)
		if w.wants(t, "two three four one five"); saves != 1 {
			t.Error("a drop at the end is saved", saves, "times")
		}
	})
}

func TestOrderThatCannotBeSavedDoesNotShow(t *testing.T) {
	eachView(t, func(t *testing.T, open func(*Screen, *AccountOrder) *accountsView) {
		tried := 0
		order := NewAccountOrder(nil, func([]AccountKey) error { tried++; return errors.New("the disk is full") })
		w := open(four(), order)
		w.drag(t, "one", "three", pastRow)
		settle(t, w.Tester)
		if w.wants(t, "one two three four five"); tried != 1 || order.HasCustom() {
			t.Error("after", tried, "saves the order is", order.Keys())
		}
	})
}

// Another drag can begin before the rows have arrived.
func TestAnotherDragBeginsAtOnce(t *testing.T) {
	eachView(t, func(t *testing.T, open func(*Screen, *AccountOrder) *accountsView) {
		order := NewAccountOrder(nil, nil)
		w := open(four(), order)
		w.drag(t, "four", "one", -5)
		if !w.Animating() {
			t.Fatal("the rows have arrived already")
		}
		w.lift(t, "three")
		at := w.at(t, "three")
		w.Advance(time.Second)
		at.Y = w.at(t, "four").Y - 5
		w.MoveTo(at)
		w.Release(at)
		settle(t, w.Tester)
		w.wants(t, "three four one two five")
		if got := namesOf(order.Keys()); got != "account three account four account one account two" {
			t.Error(got)
		}
	})
}

// share is what the first account has left in later figures.
func share(left float64) *Screen {
	v := four()
	*v.Windows[0].Remaining = left
	return v
}

// New figures wait while the pointer holds an account, however long that is, and
// come in as it lets go.
func TestNewFiguresWaitForTheDrag(t *testing.T) {
	eachView(t, func(t *testing.T, open func(*Screen, *AccountOrder) *accountsView) {
		w := open(four(), NewAccountOrder(nil, nil))
		waits := func(what string, left float64, shown string) {
			t.Helper()
			remakes := len(w.Remakes())
			w.view.Set(share(left))
			w.Advance(50 * time.Millisecond)
			if !w.HasExactText(shown) || len(w.Remakes()) != remakes {
				t.Fatal("new figures come in", what, w.Texts())
			}
		}
		comes := func(what, text string) {
			t.Helper()
			settle(t, w.Tester)
			if !w.HasExactText(text) {
				t.Fatal("no new figures after", what, w.Texts())
			}
		}
		at := w.at(t, "one")
		w.Press(at, 0)
		waits("during a press", 11, "10")
		w.Release(at)
		comes("a press", "11")

		at = w.at(t, "three") // which then makes room
		w.lift(t, "one")
		waits("during a drag", 12, "11")
		w.MoveTo(at)
		w.Advance(25 * time.Second) // longer than the gate would hold them back
		waits("while the pointer rests", 13, "11")
		at.Y += pastRow
		w.MoveTo(at)
		remakes := len(w.Remakes())
		w.Release(at)
		if len(w.Remakes()) == remakes {
			t.Error("the drop does not show at once")
		}
		comes("a drop", "13")
		w.wants(t, "two three one four five")

		w.lift(t, "one")
		waits("during a drag", 14, "13")
		w.Key(0, ui.KeyEscape)
		comes("Escape", "14")

		w.lift(t, "one")
		waits("during a drag", 15, "14")
		w.SetFocused(false) // as the user goes to another app
		comes("a drag that the system ended", "15")
	})
}

// The gate of the main window lets figures in after a while. They wait for the
// drag all the same.
func TestTheGateDoesNotEndADrag(t *testing.T) {
	stillLogo(t)
	kept := pnScroll
	pnScroll = &scrollPlaces{parts: map[scrollPart]*ui.ScrollState{}}
	t.Cleanup(func() { pnScroll = kept })
	gate, w := NewGate(func(Selection) {}), &accountsView{page: true, zoom: 1}
	gate.Arrive(four())
	w.open(t, windowSize, func() {
		gate.Mount(func() {
			ContentWindow(Window{View: gate.View, Failure: ui.NewSignal(""), Choose: gate.Open, Silence: func(string) {}, Order: NewAccountOrder(nil, nil)})
		})
	})
	gate.Arrive(four())
	w.Scroll(ui.Point{X: windowSize.W - 8, Y: 300}, 0, 3000)
	settle(t, w.Tester)
	w.lift(t, "one")
	w.MoveTo(w.at(t, "two"))
	gate.Arrive(share(44))
	w.Advance(gateLongest + 5*time.Second)
	if gate.View.Peek().Windows[0].Remaining == nil || *gate.View.Peek().Windows[0].Remaining != 44 {
		t.Fatal("the gate still holds the figures")
	}
	if !w.HasExactText("10") {
		t.Fatal("the page is made anew under the drag")
	}
	at := w.at(t, "three")
	at.Y += pastRow
	w.MoveTo(at)
	w.Release(at)
	settle(t, w.Tester)
	if w.wants(t, "two three one four five"); !w.HasExactText("44") {
		t.Error("the figures do not come in after the drop")
	}
}

// When a refresh ends while the gate still holds its screen, dropping an account
// redraws the old screen without starting the refresh button again.
func TestOrderDoesNotRestartACompletedRefresh(t *testing.T) {
	stillLogo(t)
	kept := pnScroll
	pnScroll = &scrollPlaces{parts: map[scrollPart]*ui.ScrollState{}}
	t.Cleanup(func() { pnScroll = kept })
	gate, w := NewGate(func(Selection) {}), &accountsView{page: true, zoom: 1}
	running := four()
	running.Refreshing, running.Refresh = true, func() {}
	gate.Arrive(running)
	w.open(t, windowSize, func() {
		gate.Mount(func() {
			ContentWindow(Window{View: gate.View, Failure: ui.NewSignal(""), Choose: gate.Open, Silence: func(string) {}, Order: NewAccountOrder(nil, nil)})
		})
	})
	gate.Arrive(running)
	w.Scroll(ui.Point{X: windowSize.W - 8, Y: 300}, 0, 3000)
	settle(t, w.Tester)
	if !pnSide.refreshing || !pnRefreshing.Peek() {
		t.Fatal("the refresh did not start")
	}
	w.lift(t, "one")
	w.MoveTo(w.at(t, "two"))
	done := share(44)
	done.Refresh = func() {}
	gate.Arrive(done)
	if gate.View.Peek() != running {
		t.Fatal("the gate did not hold the new screen")
	}
	if pnSide.refreshing || pnRefreshing.Peek() {
		t.Fatal("the sidebar did not catch up to the finished refresh")
	}
	at := w.at(t, "three")
	at.Y += pastRow
	w.MoveTo(at)
	w.Release(at)
	w.Frame()
	w.Frame()
	if pnSide.refreshing || pnRefreshing.Peek() {
		t.Error("reordering started the finished refresh again")
	}
	settle(t, w.Tester)
	w.wants(t, "two three one four five")
}

// many is more than a low window shows at once.
func many() *Screen {
	v := four()
	for i, name := range accountNames[:4] {
		for _, minutes := range []int64{300, 44640} {
			v.Windows = append(v.Windows, left("codex", "chatgpt", "account "+name, minutes, float64(91+i)))
		}
	}
	for i := range 6 {
		w := left("claude", "claude", "account "+string(rune('a'+i)), 10080, float64(40+i))
		v.Aliases[w.Account] = string(rune('a' + i))
		v.Windows = append(v.Windows, w)
	}
	return v
}

// place is how far down the accounts an account stands.
func (w *accountsView) place(name string) int {
	return slices.IndexFunc(w.order.Keys(), func(key AccountKey) bool { return key.Account == "account "+name })
}

// Near an edge the accounts scroll under a pointer that rests, which then is over
// others.
func TestADragScrollsTheAccounts(t *testing.T) {
	current := many()
	current.Windows = slices.Delete(current.Windows, 4, 5) // nothing stands below the last place
	panel := openAccounts(t, current, NewAccountOrder(nil, nil), ui.Rect{W: GlanceWidth, H: 400})
	first := panel.at(t, "one")
	panel.lift(t, "one")
	foot := ui.Point{X: first.X, Y: 400 - GlanceFoot - 6}
	panel.MoveTo(foot)
	panel.Advance(6 * time.Second)
	panel.Release(foot)
	settle(t, panel.Tester)
	if at := panel.place("one"); at != 9 {
		t.Fatal("the panel does not scroll down to the last place:", at, namesOf(panel.order.Keys()))
	}
	panel.lift(t, "one")
	top := ui.Point{X: first.X, Y: 4}
	panel.MoveTo(top)
	panel.Advance(6 * time.Second)
	panel.Release(top)
	settle(t, panel.Tester)
	if at := panel.place("one"); at != 0 || !nearPt(panel.at(t, "one").Y, first.Y) {
		t.Error("the panel does not scroll up to the first place:", at)
	}

	// The page fades out over the first points under its head, where it has to
	// scroll too.
	w := openQuotas(t, many(), NewAccountOrder(nil, nil), ui.Rect{W: WindowWidth, H: 420}, 1)
	last := w.at(t, "f")
	head := w.at(t, "a")
	for name := range strings.FieldsSeq("a b c d e f") {
		if y := w.at(t, name).Y; y > Band+60 && y < head.Y {
			head.Y = y
		}
	}
	w.lift(t, "f")
	if last.Y < Band+60 {
		t.Fatal("the last account is not in sight", last)
	}
	place := pnScroll.of("overview")
	was := place.Y()
	up := ui.Point{X: last.X, Y: Band + pnHeadFade/2}
	w.MoveTo(up)
	for range 400 { // up to the first account, and not past it
		if w.Frame(); w.at(t, "one").Y > up.Y+10 {
			break
		}
	}
	if place.Y() >= was {
		t.Fatal("the page does not scroll up", was, place.Y())
	}
	at := w.at(t, "one")
	at.Y -= 5
	w.MoveTo(at)
	w.Release(at)
	settle(t, w.Tester)
	if at := w.place("f"); at != 0 {
		t.Error("the account is not the first one:", at, namesOf(w.order.Keys()))
	}
}

func TestAccountsAreDraggedAtAnyZoom(t *testing.T) {
	for _, zoom := range []float32{.8, 1.5, 2} {
		size := ui.Rect{W: WindowWidth * zoom, H: WindowHeight * zoom}
		w := openQuotas(t, four(), NewAccountOrder(nil, nil), size, zoom)
		w.drag(t, "four", "two", -5)
		settle(t, w.Tester)
		w.wants(t, "one four two three five")
		w.drag(t, "one", "three", pastRow)
		settle(t, w.Tester)
		w.wants(t, "four two three one five")
		w.drag(t, "two", "two", pastRow) // not halfway to the next place, wherever the zoom puts it
		settle(t, w.Tester)
		w.wants(t, "four two three one five")
	}
}

// The bell on a row is a button of its own, which also keeps a press that slips.
func TestTheBellStillMutes(t *testing.T) {
	v := four()
	v.Windows[1].Risk, v.Windows[1].Key = true, "the key"
	w := openQuotas(t, v, NewAccountOrder(nil, nil), windowSize, 1)
	if err := w.Click("本次不再提醒"); err != nil || !slices.Equal(w.muted, []string{"the key"}) {
		t.Fatal(w.muted, err)
	}
	box, _ := w.Find("本次不再提醒")
	at := box.Center()
	w.Press(ui.Point{X: at.X, Y: at.Y - 4}, 0)
	w.MoveTo(ui.Point{X: at.X, Y: at.Y + 3})
	w.Release(ui.Point{X: at.X, Y: at.Y + 3})
	if len(w.muted) != 2 {
		t.Error("a press that slips a little does not mute")
	}
	if w.wants(t, "two one three four five"); w.order.HasCustom() {
		t.Error("the bell drags its account")
	}
}

func TestARightClickBringsTheDefaultOrderBack(t *testing.T) {
	const item = "恢复默认排序"
	eachView(t, func(t *testing.T, open func(*Screen, *AccountOrder) *accountsView) {
		var saved []string
		order := NewAccountOrder(nil, func(keys []AccountKey) error { saved = append(saved, namesOf(keys)); return nil })
		w := open(four(), order)
		w.SetSystemMenus(true)
		for _, name := range []string{"one", "five"} { // also on an old account
			w.RightClickAt(w.at(t, name))
			if got := w.Menu(); !slices.Equal(got, []string{item}) {
				t.Fatal("the menu has", got)
			}
			if w.ChooseMenuItem(item) == nil {
				t.Fatal("the default order can be asked for while it shows")
			}
			w.CloseMenu()
		}
		w.drag(t, "four", "one", -5)
		settle(t, w.Tester)
		for _, name := range []string{"two", "five"} {
			w.drag(t, "four", "four", 0)
			if !order.HasCustom() {
				if err := order.Reorder(chatAccounts("one", "two"), chatAccounts("one", "two"), 0, 2); err != nil {
					t.Fatal(err)
				}
				settle(t, w.Tester)
			}
			w.RightClickAt(w.at(t, name))
			if err := w.ChooseMenuItem(item); err != nil {
				t.Fatal(err)
			}
			if w.Frame(); !w.Animating() {
				t.Error("the rows do not glide back")
			}
			settle(t, w.Tester)
			if w.wants(t, "one two three four five"); order.HasCustom() || saved[len(saved)-1] != "" {
				t.Error("the order is still there", saved)
			}
		}
	})
}

func within(got, want, off float32) bool { return max(got-want, want-got) <= off }

// inOrder are the accounts of many() from top to bottom, as they show now.
func (w *accountsView) inOrder(t *testing.T) string {
	t.Helper()
	list := strings.Fields(manyNames)
	slices.SortFunc(list, func(a, b string) int { return cmp.Compare(w.at(t, a).Y, w.at(t, b).Y) })
	return strings.Join(list, " ")
}

// pocketed is from where to where the pocket shows beside the rows, though not
// what the account over it covers.
func (w *accountsView) pocketed(t *testing.T) (top, foot float32) {
	t.Helper()
	x := glancePad - glanceLitX/2
	if w.page {
		side, _ := w.Find("当前额度")
		x = int(side.X) - glanceLitX/2
	}
	mix := func(base, over uint8) uint8 { return uint8(float32(base) + (float32(over)-float32(base))*.65 + .5) }
	want := color.RGBA{R: mix(pnBase.R, pnTrack.R), G: mix(pnBase.G, pnTrack.G), B: mix(pnBase.B, pnTrack.B), A: 255}
	img, first, last := w.Image(), -1, -1
	for y := range img.Bounds().Dy() {
		if img.RGBAAt(x, y) == want {
			if last = y + 1; first < 0 {
				first = y
			}
		}
	}
	return float32(first), float32(last)
}

func (w *accountsView) reach() accountReach {
	if w.page {
		return pnQuotaReach
	}
	return glanceReach
}

// While it is dragged, an account goes along with the pointer, the others make
// room before it is dropped, and a pocket shows where it would land.
func TestADragShowsWhereTheAccountGoes(t *testing.T) {
	eachView(t, func(t *testing.T, open func(*Screen, *AccountOrder) *accountsView) {
		w := open(four(), NewAccountOrder(nil, nil))
		places, card := placesOf(w.stands(four())[:4]), w.reach().card
		one, tops := w.at(t, "one"), w.shown(t)
		if top, _ := w.pocketed(t); top >= 0 {
			t.Fatal("a pocket without a drag", top)
		}
		w.MoveTo(ui.Point{X: 1, Y: 1})
		still := w.Image()
		w.Press(one, 0)
		w.MoveTo(ui.Point{X: one.X, Y: one.Y + gripSlop + 1})
		for _, c := range []struct {
			place int
			off   float32 // from that place, so that the pocket shows beside the account
			order string
		}{
			{0, 25, "one two three four five"},
			{1, -25, "two one three four five"},
			{3, -25, "two three four one five"},
			{2, 25, "two three one four five"},
			{0, 25, "one two three four five"},
		} {
			y := one.Y + places.of(0, c.place) + c.off
			w.MoveTo(ui.Point{X: one.X, Y: y + gripSlop})
			if got := w.at(t, "one").Y; !within(got, y, 1) { // it is a little larger
				t.Errorf("at %+v the account shows at %v, not at %v", c, got, y)
			}
			settle(t, w.Tester)
			w.wants(t, c.order)
			for i, name := range accountNames[1:4] {
				if got, want := w.at(t, name).Y, tops[name]+places.shift(i+1, 0, c.place); !nearPt(got, want) {
					t.Errorf("at %+v %s shows at %v, not at %v", c, name, got, want)
				}
			}
			// The end of the pocket that the account leaves free, inside its rim.
			row := w.rowTop(t) + places.of(0, c.place)
			if top, foot := w.pocketed(t); c.off > 0 && !within(top, row-card, 2) || c.off < 0 && !within(foot, row+places.heights[0]+card, 2) {
				t.Errorf("at %+v the pocket shows from %v to %v, not around %v", c, top, foot, row)
			}
		}
		w.Key(0, ui.KeyEscape)
		w.Release(one)
		w.MoveTo(ui.Point{X: 1, Y: 1})
		settle(t, w.Tester)
		if !bytes.Equal(still.Pix, w.Image().Pix) {
			t.Error("something of the drag stays")
		}
	})
}

// rowTop is where the row of the first account begins in the window.
func (w *accountsView) rowTop(t *testing.T) float32 {
	t.Helper()
	if !w.page {
		return glancePad
	}
	head, _ := w.Find("当前额度")
	return head.Center().Y + 22./2 + pnQuotaTop
}

// The accounts can scroll under a pointer that rests, as with a wheel. The one
// that is dragged stays under it, and the drop goes where the others make room.
func TestTheAccountStaysWithThePointerAsTheOthersScroll(t *testing.T) {
	order := NewAccountOrder(nil, nil)
	w := openAccounts(t, many(), order, ui.Rect{W: GlanceWidth, H: 400})
	w.lift(t, "one")
	at := ui.Point{X: w.at(t, "one").X, Y: 180}
	w.MoveTo(at)
	settle(t, w.Tester)
	shown, was := w.at(t, "one").Y, w.at(t, "two").Y
	w.Scroll(at, 0, 400)
	settle(t, w.Tester)
	if was-w.at(t, "two").Y < 300 {
		t.Fatal("the accounts do not scroll", was, w.at(t, "two").Y)
	}
	if got := w.at(t, "one").Y; !nearPt(got, shown) {
		t.Error("the account leaves the pointer", shown, got)
	}
	want := w.inOrder(t)
	if strings.HasPrefix(want, "one") {
		t.Fatal("nothing makes room", want)
	}
	w.Release(at)
	settle(t, w.Tester)
	if got := w.inOrder(t); got != want {
		t.Errorf("dropped as %q, not as %q", got, want)
	}
}

// The whole account can be taken, wherever the pointer presses it.
func TestAnAccountIsDraggedByAnyPart(t *testing.T) {
	eachView(t, func(t *testing.T, open func(*Screen, *AccountOrder) *accountsView) {
		for _, part := range []string{"one", "10", "%"} {
			w := open(four(), NewAccountOrder(nil, nil))
			w.drag(t, part, "three", pastRow)
			settle(t, w.Tester)
			if got := w.shows(t); got != "two three one four five" {
				t.Errorf("dragged by %q, the accounts stand as %q", part, got)
			}
		}
		w := open(four(), NewAccountOrder(nil, nil))
		at := w.at(t, "one") // and where there is nothing to see
		at.X += 60
		w.Press(at, 0)
		w.MoveTo(ui.Point{X: at.X, Y: at.Y + 8})
		at.Y = w.at(t, "three").Y + pastRow
		w.MoveTo(at)
		w.Release(at)
		settle(t, w.Tester)
		w.wants(t, "two three one four five")
	})
}

func TestOnlyWhatCanBeDraggedSaysSo(t *testing.T) {
	eachView(t, func(t *testing.T, open func(*Screen, *AccountOrder) *accountsView) {
		cursor := func(w *accountsView, name string) s.CursorShape {
			w.MoveTo(w.at(t, name))
			return w.Cursor()
		}
		w := open(four(), NewAccountOrder(nil, nil))
		if cursor(w, "one") != s.CursorGrab || cursor(w, "five") == s.CursorGrab {
			t.Error("the pointer says something else", cursor(w, "one"), cursor(w, "five"))
		}
		for _, node := range w.AccessAll() {
			if node.Name == "one" && node.Role == ui.RoleButton {
				t.Error("a screen reader takes an account for a button")
			}
		}
		if alone := open(quotaScreen(Selection{}, 10), NewAccountOrder(nil, nil)); cursor(alone, "one") == s.CursorGrab {
			t.Error("a single account has nowhere to go")
		}
		if bare := open(four(), nil); cursor(bare, "one") == s.CursorGrab {
			t.Error("without an order there is none to change")
		}
	})
}

// The view of one subscription follows the order. There, nothing is dragged.
func TestASubscriptionFollowsTheOrder(t *testing.T) {
	order := NewAccountOrder(nil, nil)
	w := openQuotas(t, quotaScreen(Selection{Subscription: "chatgpt"}, 10, 30, 50, 70), order, windowSize, 1)
	across := func() string {
		names := slices.Clone(accountNames[:4])
		slices.SortFunc(names, func(a, b string) int { return int(w.at(t, a).X - w.at(t, b).X) })
		return strings.Join(names, " ")
	}
	if got := across(); got != "one two three four" {
		t.Fatal(got)
	}
	all := chatAccounts("one", "two", "three", "four")
	if err := order.Reorder(all, all, 3, 0); err != nil {
		t.Fatal(err)
	}
	settle(t, w.Tester)
	if got := across(); got != "four one two three" {
		t.Error(got)
	}
	w.lift(t, "four")
	at := w.at(t, "two")
	w.MoveTo(at)
	w.Release(at)
	settle(t, w.Tester)
	if got := across(); got != "four one two three" {
		t.Error("an account was dragged:", got)
	}
}

// A window that closes under a drag takes the hold on its figures along.
func TestAWindowClosesUnderADrag(t *testing.T) {
	order := NewAccountOrder(nil, nil)
	w := openAccounts(t, four(), order, panelSize)
	w.lift(t, "one")
	w.MoveTo(w.at(t, "three"))
	w.Close()
	w.view.Set(share(20))
	again := openAccounts(t, share(20), order, panelSize)
	again.drag(t, "one", "three", pastRow)
	settle(t, again.Tester)
	again.wants(t, "two three one four five")
}

// Of five accounts the page shows two. They trade only their own places, which
// shows once it has all of them again.
func TestFilteredDragKeepsTheOthers(t *testing.T) {
	screen := func(sel Selection) *Screen {
		v := quotaScreen(sel, 10, 30, 50, 70, 90)
		v.Windows[4] = left("codex", "chatgpt", "account five", 10080, 90)
		for i, sub := range []string{"opencode-go", "claude", "opencode-go", "chatgpt", "google-ai-ultra"} {
			v.Windows[i].Subscription = sub
		}
		return v
	}
	var saved []string
	order := NewAccountOrder(nil, func(keys []AccountKey) error { saved = append(saved, namesOf(keys)); return nil })
	w := openQuotas(t, screen(Selection{Subscription: Subs("").With("claude", "chatgpt")}), order, windowSize, 1)
	w.wants(t, "two four")
	w.drag(t, "four", "two", -5)
	settle(t, w.Tester)
	w.wants(t, "four two")
	w.view.Set(screen(Selection{}))
	settle(t, w.Tester)
	w.wants(t, "one four three two five")
	if want := []string{"account one account four account three account two account five"}; !slices.Equal(saved, want) {
		t.Error("the order is saved as", saved)
	}
}

// A press can end without its release. The figures that waited for it come in all
// the same.
func TestHoldEndsWithoutARelease(t *testing.T) {
	eachView(t, func(t *testing.T, open func(*Screen, *AccountOrder) *accountsView) {
		order := NewAccountOrder(nil, nil)
		w := open(four(), order)
		w.SetSystemMenus(true)
		shown := 10
		during := func(what string, end func(at ui.Point)) {
			t.Helper()
			at := w.at(t, "one")
			w.Press(at, 0)
			w.view.Set(share(float64(shown + 1)))
			w.Advance(50 * time.Millisecond)
			if !w.HasExactText(strconv.Itoa(shown)) {
				t.Fatal("a press does not hold the figures before", what)
			}
			end(at)
			settle(t, w.Tester)
			if shown++; !w.HasExactText(strconv.Itoa(shown)) {
				t.Fatal("the window is stuck after", what, w.Texts())
			}
		}
		during("a press that the system took", func(ui.Point) { w.CancelPress() })
		during("another app", func(ui.Point) { w.SetFocused(false); w.SetFocused(true) })
		during("a menu that keeps the release", func(at ui.Point) {
			w.PressButton(at, 1, 1) // and never lets go
			if w.Menu() == nil {
				t.Fatal("no menu")
			}
			w.CloseMenu()
		})
		w.CancelPress()

		// On a Mac, Control makes a menu of the primary button.
		at := w.at(t, "one")
		w.Press(at, ui.Ctrl)
		if runtime.GOOS == "darwin" && w.Menu() == nil {
			t.Fatal("no menu for Control")
		}
		w.CloseMenu()
		if runtime.GOOS != "darwin" {
			w.Release(at)
		}
		w.view.Set(share(20))
		w.MoveTo(w.at(t, "three")) // with the button up, though nobody said so
		settle(t, w.Tester)
		if !w.HasExactText("20") {
			t.Error("the window is stuck after a press with Control", w.Texts())
		}
		w.Release(w.at(t, "three"))
		settle(t, w.Tester)
		if order.HasCustom() {
			t.Error("the pointer drags an account that nobody holds")
		}
		w.drag(t, "four", "one", -5) // and all goes on
		settle(t, w.Tester)
		w.wants(t, "four one two three five")
	})
}

// A press that ends late lets go of nothing that a drag, or another press, holds.
func TestHoldOutlastsALateRelease(t *testing.T) {
	var ctx *ui.Context
	tt := ui.NewTester(func() { ctx = ui.Current(); ui.Text("a window") }, 100, 100)
	t.Cleanup(tt.Close)
	freed := 0
	h := accountHold{free: func() { freed++ }}
	h.beginPress()
	h.beginDrag()
	h.endPress(ctx)
	if tt.Frame(); !h.pinned || freed != 0 {
		t.Fatal("the end of the press lets go of the drag")
	}
	h.beginPress()
	h.endDrag(ctx)
	if tt.Frame(); !h.pinned || freed != 0 {
		t.Fatal("the end of the drag lets go of the next press")
	}
	h.endPress(ctx)
	if tt.Frame(); h.pinned || freed != 1 {
		t.Error("the window is still held", freed)
	}
}

// A pocket that nobody took away asks for no frames.
func TestHoldAsksForNoFramesWithoutADrag(t *testing.T) {
	stillLogo(t)
	var b *accountBoard
	tt := ui.NewTesterWith(func() {
		b = newAccountBoard(NewAccountOrder(nil, nil))
		glance(four(), "", func() {}, b)
	}, panelSize.W, panelSize.H, ui.TesterOptions{Now: overviewNow})
	t.Cleanup(tt.Close)
	settle(t, tt)
	b.pocket.open(0, 60)
	settle(t, tt)
	tt.SetScale(2) // which paints everything anew
	tt.Frame()
	tt.Frame()
	if tt.FrameRequested() {
		t.Error("the panel is painted for ever")
	}
}

func TestResetFromAMenuThatNewFiguresLeaveBehind(t *testing.T) {
	const item = "恢复默认排序"
	eachView(t, func(t *testing.T, open func(*Screen, *AccountOrder) *accountsView) {
		order := NewAccountOrder(nil, nil)
		w := open(four(), order)
		w.SetSystemMenus(true)
		w.drag(t, "four", "one", -5)
		settle(t, w.Tester)
		w.RightClickAt(w.at(t, "two"))
		w.view.Set(share(20))
		settle(t, w.Tester)
		if w.wants(t, "four one two three five"); !w.HasExactText("20") {
			t.Fatal("the figures wait for the menu", w.Texts())
		}
		if err := w.ChooseMenuItem(item); err != nil {
			t.Fatal(err)
		}
		settle(t, w.Tester)
		if w.wants(t, "one two three four five"); order.HasCustom() {
			t.Error("the order is still there")
		}
		w.drag(t, "two", "one", -5)
		settle(t, w.Tester)
		w.wants(t, "two one three four five")
	})
}

// Another order in the panel of the menu bar makes no page anew that does not
// show it. The overview has it as soon as it opens.
func TestOrderLeavesOtherPagesAlone(t *testing.T) {
	all := chatAccounts("one", "two", "three", "four")
	for _, v := range []*Screen{modelsScreen(t), ledgerScreen(), reportScreen(), configScreen()} {
		order := NewAccountOrder(nil, nil)
		w := openQuotas(t, v, order, windowSize, 1)
		was, remakes := pnStanding.now, len(w.Remakes())
		if err := order.Reorder(all, all, 3, 0); err != nil {
			t.Fatal(err)
		}
		settle(t, w.Tester)
		if pnStanding.now != was || len(w.Remakes()) != remakes {
			t.Errorf("the page %q is made anew", v.Select.Page)
		}
		w.view.Set(four())
		settle(t, w.Tester)
		w.wants(t, "four one two three five")
	}
}

// The panel of the time stays open under another order, which shows as it closes.
// The click that closes it counts.
func TestOrderWaitsForThePanelOfTheTime(t *testing.T) {
	t.Cleanup(func() { pnTime.shown.Set(false) })
	all := chatAccounts("one", "two", "three", "four")
	order := NewAccountOrder(nil, nil)
	w := openQuotas(t, four(), order, windowSize, 1)
	was := pnStanding.now
	pnTime.shown.Set(true)
	settle(t, w.Tester)
	if !w.HasText("快速选择") || pnStanding.now != was {
		t.Fatal("the panel is not open", w.Texts())
	}
	if err := order.Reorder(all, all, 3, 0); err != nil {
		t.Fatal(err)
	}
	settle(t, w.Tester)
	if !w.HasText("快速选择") || pnStanding.now != was {
		t.Fatal("another order makes the panel anew")
	}
	if err := w.Click("报告"); err != nil {
		t.Fatal(err)
	}
	if len(w.went) != 1 || w.went[0].Page != "report" {
		t.Error("the click was lost", w.went)
	}
	settle(t, w.Tester)
	if w.wants(t, "four one two three five"); pnTime.shown.Peek() || w.HasText("快速选择") {
		t.Error("the panel is still open")
	}
}

// Without an order, the page stays as it is when the panel of the time opens.
func TestOrderlessPageIgnoresThePanelOfTheTime(t *testing.T) {
	t.Cleanup(func() { pnTime.shown.Set(false) })
	w := openQuotas(t, four(), nil, windowSize, 1)
	was := pnStanding.now
	pnTime.shown.Set(true)
	settle(t, w.Tester)
	if pnStanding.now != was {
		t.Error("the page is made anew")
	}
}
