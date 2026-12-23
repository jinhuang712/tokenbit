package pages

import (
	"bytes"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/tokenbit/src/index"
)

// samplePageAt is a page as it was at another time than that of the pictures.
func samplePageAt(t *testing.T, db *index.Store, sel Selection, now time.Time) *Screen {
	t.Helper()
	q := Request(sel, now)
	r, err := db.Query(t.Context(), q)
	if err != nil {
		t.Fatal(err)
	}
	r.Stale = false
	v := NewScreen(sel, r, q.Now)
	v.Settings, v.AtLogin, v.SetAtLogin = r.Settings, true, func(bool) {}
	return v
}

// refreshed is a window whose figures are changed while it is open.
type refreshed struct {
	*ui.Tester
	view *ui.Signal[*Screen]
}

func openPage(t *testing.T, v *Screen) refreshed {
	draw := func(v *Screen) { panel(v, func(Selection) {}, func(string) {}) }
	return openIn(t, v, draw, ui.Rect{W: WindowWidth, H: WindowHeight})
}

func openMenuBar(t *testing.T, v *Screen) refreshed {
	return openIn(t, v, func(v *Screen) { Glance(v, "", func() {}) }, ui.Rect{W: GlanceWidth, H: 458})
}

func openIn(t *testing.T, v *Screen, draw func(*Screen), size ui.Rect) refreshed {
	t.Helper()
	w := refreshed{view: ui.NewSignal(v)}
	w.Tester = ui.NewTesterWith(func() { ui.Dynamic(func() { draw(w.view.Get()) }) }, size.W, size.H, ui.TesterOptions{Now: pictureTime})
	t.Cleanup(w.Close)
	settle(t, w.Tester)
	return w
}

// A refresh moves what changed, and ends where a window opened later begins.
func TestARefreshMovesEachPageToItsNewFigures(t *testing.T) {
	db := sampleIndex(t)
	pages := map[string]Selection{
		"overview": {}, "claude": {Period: "7d", Subscription: "claude"},
		"models": {Page: "models", Period: "7d"}, "speed": {Page: "models", Period: "7d", View: viewSpeed},
		"cycles": {Page: "economics"}, "report": {Page: "report"}, "menu bar": {},
	}
	for name, sel := range pages {
		open := openPage
		if name == "menu bar" {
			open = openMenuBar
		}
		before, after := samplePageAt(t, db, sel, pictureTime.Add(-3*time.Hour)), samplePage(t, db, sel)
		w := open(t, before)
		was := w.Image()
		w.view.Set(samplePageAt(t, db, sel, pictureTime.Add(-3*time.Hour)))
		w.Frame()
		w.Frame()
		if w.Animating() || w.FrameRequested() || !bytes.Equal(was.Pix, w.Image().Pix) {
			t.Error(name, "moves without new figures")
		}
		w.view.Set(after)
		w.Frame()
		w.Advance(50 * time.Millisecond)
		if !w.Animating() && !w.FrameRequested() {
			t.Error(name, "shows new figures without a move")
		}
		settle(t, w.Tester)
		got, want := w.Image(), open(t, after).Image()
		if !bytes.Equal(got.Pix, want.Pix) {
			t.Error(name, "does not end where it should")
		}
	}
}

// oneChange is a page of which a refresh changes a single thing.
type oneChange struct {
	open   func(*testing.T, *Screen) refreshed
	sel    Selection
	change func(*Screen)
}

func oneChanges() map[string]oneChange {
	overview, models := Selection{}, Selection{Page: "models", Period: "7d"}
	claude, speed := Selection{Period: "7d", Subscription: "claude"}, models
	speed.View = viewSpeed
	quotas := func(v *Screen) {
		for i := range v.Windows {
			raise(&v.Windows[i].Remaining, -4)
		}
	}
	resets := func(v *Screen) {
		for i, w := range v.Windows {
			v.Windows[i].Reset = w.Reset.Add(-3 * time.Minute)
		}
	}
	return map[string]oneChange{
		"a quota":              {openPage, overview, quotas},
		"a reset":              {openPage, overview, resets},
		"a tone":               {openPage, overview, func(v *Screen) { v.Days[len(v.Days)-20].Total /= 9 }},
		"a large quota":        {openPage, claude, quotas},
		"the sums":             {openPage, models, func(v *Screen) { v.Total.Output += 7_000_000 }},
		"a figure of a table":  {openPage, models, func(v *Screen) { v.Models[1].Output += 7_000_000 }},
		"the order of a table": {openPage, models, func(v *Screen) { v.Models[1], v.Models[2] = v.Models[2], v.Models[1] }},
		"a speed":              {openPage, speed, func(v *Screen) { v.Models[0].Writing.TPS += 7 }},
		"a point of a line":    {openPage, speed, func(v *Screen) { v.SpeedDays[len(v.SpeedDays)-1].TPS += 7 }},
		"a cycle":              {openPage, Selection{Page: "economics"}, func(v *Screen) { raise(&v.Ledger[0].Value.PeriodUSD, 210) }},
		"a week":               {openPage, Selection{Page: "report"}, func(v *Screen) { raise(&v.Weekly.Speed.Now, 7) }},
		"menu bar, a quota":    {openMenuBar, overview, quotas},
		"menu bar, today":      {openMenuBar, overview, func(v *Screen) { v.Total.Token += 7_000_000 }},
	}
}

// raise leaves an unknown figure unknown.
func raise(figure **float64, by float64) {
	if *figure != nil {
		*figure = new(**figure + by)
	}
}

// Whatever a refresh changes is on its way for a moment: neither as it was nor
// as it will be.
func TestEveryFigureMovesOnItsOwn(t *testing.T) {
	db := sampleIndex(t)
	for name, c := range oneChanges() {
		w := c.open(t, samplePage(t, db, c.sel))
		was, later := w.Image(), samplePage(t, db, c.sel)
		c.change(later)
		w.view.Set(later)
		w.Frame()
		w.Advance(100 * time.Millisecond)
		moving := w.Image()
		settle(t, w.Tester)
		rests := w.Image()
		switch {
		case bytes.Equal(was.Pix, rests.Pix):
			t.Error(name, "looks the same after the change")
		case bytes.Equal(moving.Pix, was.Pix), bytes.Equal(moving.Pix, rests.Pix):
			t.Error(name, "jumps")
		}
	}
}

// An account without a name has a line of its own under its subscription.
func TestALedgerWithUnnamedUsageStandsStill(t *testing.T) {
	db := sampleIndex(t)
	page := func() *Screen {
		v := samplePage(t, db, Selection{Page: "economics"})
		v.Ledger[0].Accounts = []index.LedgerAccount{{Account: "one", USD: 120, Count: 9, Priced: 9}}
		v.Ledger[0].Unnamed = 45
		return v
	}
	w := openPage(t, page())
	if !w.HasExactText("没写明账号") {
		t.Fatal("no row for the unnamed usage", w.Texts())
	}
	was := w.Image()
	for range 2 {
		w.view.Set(page())
		w.Frame()
		w.Frame()
		if w.Animating() || w.FrameRequested() || !bytes.Equal(was.Pix, w.Image().Pix) {
			t.Error("the rows roll into each other")
		}
	}
}

// The pointer usually rests on a row when new figures come in.
func TestARowUnderThePointerGlidesLit(t *testing.T) {
	db := sampleIndex(t)
	sel := Selection{Page: "models", Period: "7d"}
	first := samplePage(t, db, sel)
	w := openPage(t, first)
	box, ok := w.Find(first.Models[1].Model)
	if !ok {
		t.Fatal("no second row")
	}
	w.MoveTo(box.Center())
	w.Advance(300 * time.Millisecond) // before the words on the row come up
	lit := w.Image()
	w.view.Set(samplePage(t, db, sel))
	for range 4 {
		w.Frame()
		if !bytes.Equal(lit.Pix, w.Image().Pix) {
			t.Fatal("the row blinks with the same figures")
		}
	}
	swapped := samplePage(t, db, sel)
	swapped.Models[1], swapped.Models[2] = swapped.Models[2], swapped.Models[1]
	w.view.Set(swapped)
	settle(t, w.Tester)
	if box, _ = w.Find(first.Models[1].Model); box.Center().Y <= 0 || bytes.Equal(lit.Pix, w.Image().Pix) {
		t.Error("the rows do not change places")
	}
}

// The square of a quota moves too, so its figure is watched on its own.
func TestTheShareOfAQuotaRolls(t *testing.T) {
	left := ui.NewSignal(58.0)
	tt := ui.NewTester(func() {
		pnMoves.turn("a quota")
		ui.Dynamic(func() {
			share := left.Get()
			pnMoves.line("quota", func() { pnWindowFigure(Allowance{Length: "5h", Remaining: &share}, pnSmallFigure) })
		})
	}, 200, 60)
	defer tt.Close()
	settle(t, tt)
	left.Set(49)
	tt.Frame()
	tt.Frame()
	if !tt.HasExactText("49") || !tt.Animating() {
		t.Error("the share jumps", tt.Texts())
	}
	settle(t, tt)
}
