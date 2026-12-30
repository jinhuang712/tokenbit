package pages

import (
	"bytes"
	"slices"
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

// forgetScroll has a test begin at the top of every page, and leave none scrolled.
func forgetScroll(t *testing.T) {
	kept := pnScroll
	pnScroll = &scrollPlaces{parts: map[scrollPart]*ui.ScrollState{}}
	t.Cleanup(func() { pnScroll = kept })
}

// openPageEnd is openPage scrolled down to its end, where the activity and the quotas are.
func openPageEnd(t *testing.T, v *Screen) refreshed {
	t.Helper()
	w := openPage(t, v)
	w.Scroll(ui.Point{X: WindowWidth - 8, Y: 300}, 0, 2000)
	settle(t, w.Tester)
	return w
}

func openMenuBar(t *testing.T, v *Screen) refreshed {
	return openIn(t, v, func(v *Screen) { Glance(v, "", func() {}) }, ui.Rect{W: GlanceWidth, H: 458})
}

func openIn(t *testing.T, v *Screen, draw func(*Screen), size ui.Rect) refreshed {
	t.Helper()
	stillLogo(t)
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
		"plan value": {Page: "economics"}, "report": {Page: "report"}, "menu bar": {},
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
		"a tone":               {openPageEnd, overview, func(v *Screen) { v.Days[len(v.Days)-20].Total /= 9 }},
		"a large quota":        {openPage, claude, quotas},
		"the sums":             {openPage, models, func(v *Screen) { v.Total.Output += 7_000_000 }},
		"a figure of a table":  {openPage, models, func(v *Screen) { v.Models[1].Output += 7_000_000 }},
		"the order of a table": {openPage, models, func(v *Screen) { v.Models[1], v.Models[2] = v.Models[2], v.Models[1] }},
		"a speed":              {openPage, speed, func(v *Screen) { v.Models[0].Writing.TPS += 7 }},
		"a point of a line":    {openPage, speed, func(v *Screen) { v.SpeedDays[len(v.SpeedDays)-1].TPS += 7 }},
		"a plan value":         {openPage, Selection{Page: "economics"}, func(v *Screen) { raise(&v.Ledger[0].Value.PeriodUSD, 210) }},
		"a week":               {openPage, Selection{Page: "report"}, func(v *Screen) { raise(&v.Weekly.Speed.Now, 7) }},
		"menu bar, a quota":    {openMenuBar, overview, quotas},
		"menu bar, today":      {openMenuBar, overview, func(v *Screen) { v.Total.Token += 7_000_000 }},
	}
}

// raise leaves an unknown figure unknown.
func raise(figure **float64, by float64) {
	if *figure != nil {
		next := **figure + by
		*figure = &next
	}
}

// Whatever a refresh changes is on its way for a moment: neither as it was nor
// as it will be.
func TestEveryFigureMovesOnItsOwn(t *testing.T) {
	db := sampleIndex(t)
	for name, c := range oneChanges() {
		t.Run(name, func(t *testing.T) {
			forgetScroll(t)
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
		})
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
	if !w.HasExactText("账号未知") {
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

// scrolled is a page in a low window, scrolled down: the overview almost to its
// end, where all of its quotas are in sight, and any other to its end.
type scrolled struct{ refreshed }

const quotaScroll = 10 // a small step: the overview stops two of them before its end

func openScrolled(t *testing.T, v *Screen) scrolled {
	t.Helper()
	kept := pnScroll
	pnScroll = &scrollPlaces{parts: map[scrollPart]*ui.ScrollState{}}
	t.Cleanup(func() { pnScroll = kept })
	pnModelState.picked.Set(nil)
	pnModelState.open.Set(false)
	draw := func(v *Screen) { panel(v, func(Selection) {}, func(string) {}) }
	w := scrolled{openIn(t, v, draw, ui.Rect{W: WindowWidth, H: 560})}
	w.down(t, 2000)
	if pnIsOverview(v.Select.Page) {
		w.down(t, -2*quotaScroll)
		w.showsQuotas(t, v)
	}
	return w
}

// showsQuotas wants the accounts in the window, from their title to the last one.
func (w scrolled) showsQuotas(t *testing.T, v *Screen) {
	t.Helper()
	names := []string{"当前额度"}
	for _, a := range pnAccounts(v) {
		names = append(names, pnWindowLabel(a.windows[0], v.Now))
	}
	for _, name := range names {
		if box, ok := w.Find(name); !ok || box.Y < Band || box.Y+box.H > float32(w.Image().Bounds().Dy()) {
			t.Fatal(name, "is not in sight", box)
		}
	}
}

// down scrolls the page, and leaves the pointer where nothing answers it.
func (w scrolled) down(t *testing.T, by float32) {
	t.Helper()
	w.Scroll(ui.Point{X: WindowWidth - 8, Y: 300}, 0, by)
	settle(t, w.Tester)
	found := false
	for part, place := range pnScroll.parts {
		if part.page != w.view.Peek().Select {
			continue
		}
		found = true
		if place.Y() <= 0 {
			t.Fatal("the page does not scroll")
		}
	}
	if !found {
		t.Fatal("no scroll state for the current page")
	}
}

// tops are how far down the window the rows show.
func (w scrolled) tops(t *testing.T, names []string) []float32 {
	t.Helper()
	out := make([]float32, len(names))
	for i, name := range names {
		box, ok := w.Find(name)
		if !ok {
			t.Fatal("no row", name, w.Texts())
		}
		out[i] = box.Y
	}
	return out
}

// above is all of the page area that shows over a height of the window,
// leaving out the sidebar whose logo hops for new figures.
func (w scrolled) above(y float32) []byte {
	img := w.Image()
	rows := int(y)
	out := make([]byte, 0, rows*(img.Bounds().Dx()-pnSideWidth)*4)
	for row := range rows {
		out = append(out, img.Pix[img.PixOffset(pnSideWidth, row):img.PixOffset(img.Bounds().Max.X, row)]...)
	}
	return out
}

// stands fails when a page that is made anew looks different in any frame.
func (w scrolled) stands(t *testing.T, again *Screen, names []string) {
	t.Helper()
	was, tops := w.Image(), w.tops(t, names)
	w.view.Set(again)
	for frame := range 30 {
		w.Frame()
		if got := w.tops(t, names); !slices.Equal(got, tops) || !bytes.Equal(was.Pix, w.Image().Pix) {
			t.Fatalf("frame %d looks different without new figures: %v, not %v", frame, got, tops)
		}
		if frame > 0 && (w.Animating() || w.FrameRequested()) { // the ground of a switch takes a frame to match
			t.Fatal("the page moves without new figures in frame", frame)
		}
	}
}

// glides fails when a row leaves the way from its old place to its new one,
// goes back on it, or jumps. What stands above the rows must not change.
func (w scrolled) glides(t *testing.T, next *Screen, names []string, head float32) {
	t.Helper()
	from, over := w.tops(t, names), w.above(head)
	w.view.Set(next)
	var way [][]float32
	for range int(pnMoveTime/(16*time.Millisecond)) + 3 {
		w.Frame()
		way = append(way, w.tops(t, names))
		if !bytes.Equal(over, w.above(head)) {
			t.Fatal("a row shows above its table in frame", len(way), way[len(way)-1])
		}
	}
	settle(t, w.Tester)
	to, moved := w.tops(t, names), 0
	if !slices.Equal(way[len(way)-1], to) {
		t.Error("the rows take too long", way[len(way)-1], to)
	}
	for i, name := range names {
		if from[i] != to[i] {
			moved++
		}
		last, between := from[i], 0
		for frame, tops := range way {
			y, step := tops[i], to[i]-last
			if y != last && (y-last)*step <= 0 || (to[i]-y)*step < 0 || max(y-last, last-y) > max(to[i]-from[i], from[i]-to[i])/4 {
				t.Fatalf("%s is at %v in frame %d, after %v, from %v to %v", name, y, frame, last, from[i], to[i])
			}
			if y != from[i] && y != to[i] {
				between++
			}
			last = y
		}
		if from[i] != to[i] && between < 10 {
			t.Errorf("%s jumps from %v to %v", name, from[i], to[i])
		}
	}
	if moved == 0 {
		t.Error("the order did not change")
	}
}

var accountNames = []string{"one", "two", "three", "four", "five"}

// quotaScreen has an account for each share that is left, by the names above.
// One without a share is not there, and the last has an old reading.
func quotaScreen(sel Selection, shares ...float64) *Screen {
	v := &Screen{Select: sel, Now: overviewNow, From: index.Midnight(overviewNow), Until: overviewNow, Days: overviewDays(), Total: stats{Requests: 1}, Aliases: map[string]string{}}
	for i, name := range accountNames[:len(shares)] {
		w := left("codex", "chatgpt", "account "+name, 10080, shares[i])
		if i == len(accountNames)-1 {
			w = stale(w, 48*time.Hour)
		}
		v.Aliases[w.Account] = name
		if shares[i] > 0 {
			v.Windows = append(v.Windows, w)
		}
	}
	return v
}

func (w scrolled) quotaHead(t *testing.T) float32 { return w.tops(t, []string{"当前额度"})[0] }

func TestQuotasOfAScrolledPageStandStill(t *testing.T) {
	w := openScrolled(t, quotaScreen(Selection{}, 10, 30, 50, 70, 90))
	for range 3 {
		w.stands(t, quotaScreen(Selection{}, 10, 30, 50, 70, 90), accountNames)
	}
	was, tops := w.Image(), w.tops(t, accountNames)
	w.view.Set(quotaScreen(Selection{}, 6, 26, 46, 66, 86))
	moving := false
	for range 60 {
		w.Frame()
		moving = moving || w.Animating() || w.FrameRequested()
		if got := w.tops(t, accountNames); !slices.Equal(got, tops) {
			t.Fatal("new shares move the rows", got, tops)
		}
	}
	if !moving || bytes.Equal(was.Pix, w.Image().Pix) {
		t.Error("the new shares do not show")
	}
}

func TestQuotasOfAScrolledPageGlideToTheirPlaces(t *testing.T) {
	w := openScrolled(t, quotaScreen(Selection{}, 10, 30, 50, 70, 90))
	w.glides(t, quotaScreen(Selection{}, 70, 50, 30, 10, 90), accountNames, w.quotaHead(t))
	w.glides(t, quotaScreen(Selection{}, 70, 80, 30, 10, 90), accountNames, w.quotaHead(t))
}

// Each row says itself how far down it stands, which has to be true.
func TestQuotasKnowWhereTheyStand(t *testing.T) {
	v := quotaScreen(Selection{}, 10, 30, 50, 70, 90)
	w := openScrolled(t, v)
	accounts := pnAccounts(v)
	if a := accounts[len(accounts)-1]; !a.old() || a.rowHeight() != pnQuotaRow {
		t.Fatal("the last account has no old reading")
	}
	var labels []string
	for _, a := range accounts {
		labels = append(labels, pnWindowLabel(a.windows[0], v.Now))
	}
	for i, top := range w.tops(t, labels) {
		first, a := w.tops(t, labels[:1])[0], accounts[i]
		if y := pnMoves.tables["accounts"]["account "+a.sub+"\x00"+a.id].y; top-first != y {
			t.Errorf("row %d stands at %v, not at %v", i, top-first, y)
		}
	}
}

func TestAnotherRangeKeepsTheScrolledQuotas(t *testing.T) {
	today, week := Selection{}, Selection{Period: "7d"}
	page := func(sel Selection) *Screen { return quotaScreen(sel, 10, 30, 50, 70, 90) }
	w := openScrolled(t, page(week))
	w.down(t, quotaScroll)
	at := w.tops(t, accountNames)
	w.view.Set(page(today))
	w.Frame()
	w.down(t, 2000)
	w.showsQuotas(t, page(today))
	if slices.Equal(at, w.tops(t, accountNames)) {
		t.Fatal("both ranges are scrolled as far")
	}
	for _, sel := range []Selection{week, today, week} {
		w.view.Set(page(sel))
		w.Frame()
		tops := w.tops(t, accountNames)
		for range 40 {
			w.Frame()
			if got := w.tops(t, accountNames); !slices.Equal(got, tops) {
				t.Fatal("the rows move to another range", got, tops)
			}
		}
		if sel == week && !slices.Equal(tops, at) {
			t.Error("the rows are not where they were in this range", tops, at)
		}
	}
}

func TestModelsOfAScrolledPageGlideToTheirPlaces(t *testing.T) {
	page := func(a, b int) *Screen {
		v := modelsScreen(t)
		v.Models[a], v.Models[b] = v.Models[b], v.Models[a]
		return v
	}
	var names []string
	for _, m := range modelsScreen(t).Models[:pnModelPageRows] {
		names = append(names, m.Model)
	}
	w := openScrolled(t, page(0, 0))
	w.stands(t, page(0, 0), names)
	tops := w.tops(t, names)
	for i, top := range tops {
		if y := pnMoves.tables["models"]["model "+names[i]].y; top-tops[0] != y {
			t.Errorf("row %d stands at %v, not at %v", i, top-tops[0], y)
		}
	}
	w.glides(t, page(1, 5), names, tops[0])
	w.stands(t, page(1, 5), names)
}

// Figures may come in again before the rows have arrived.
func TestARefreshOnTheWayLeavesTheRowsGliding(t *testing.T) {
	first, swapped := quotaScreen(Selection{}, 10, 30, 50, 70, 90), []float64{70, 30, 50, 10, 90}
	w := openScrolled(t, first)
	from := w.tops(t, accountNames)
	w.view.Set(quotaScreen(Selection{}, swapped...))
	w.Advance(84 * time.Millisecond) // and a frame
	gone, last := 100*time.Millisecond, w.tops(t, accountNames)
	for ; gone < pnMoveTime+32*time.Millisecond; gone += 16 * time.Millisecond {
		if gone < 200*time.Millisecond {
			w.view.Set(quotaScreen(Selection{}, swapped...))
		}
		w.Frame()
		tops := w.tops(t, accountNames)
		if tops[0] < last[0] || tops[0] > from[3] || tops[3] > last[3] || tops[3] < from[0] || tops[0]-last[0] > (from[3]-from[0])/5 {
			t.Fatalf("after %v the rows are at %v, before that at %v", gone, tops, last)
		}
		last = tops
	}
	if last[0] != from[3] || last[3] != from[0] {
		t.Error("the rows arrive late", last, from)
	}
	settle(t, w.Tester)
}

// A row that was gone has no place to come from.
func TestARowThatComesBackIsInPlace(t *testing.T) {
	w := openScrolled(t, quotaScreen(Selection{}, 10, 30, 50, 70, 90))
	places := w.tops(t, accountNames)
	for name, gone := range map[string]*Screen{
		"one account": quotaScreen(Selection{}, 10, 30, 0, 70, 90), "every account": quotaScreen(Selection{}),
	} {
		w.view.Set(gone)
		settle(t, w.Tester)
		if w.HasExactText("three") {
			t.Fatal(name, "is still there")
		}
		w.view.Set(quotaScreen(Selection{}, 10, 30, 5, 70, 90))
		for range 30 {
			w.Frame()
			heading := w.quotaHead(t)
			box, ok := w.Find("three")
			if !ok {
				t.Fatal(name, "did not come back")
			}
			if box.Y > heading+pnQuotaRow {
				t.Fatal(name, "comes from its old place", box.Y, heading)
			}
		}
		w.view.Set(quotaScreen(Selection{}, 10, 30, 50, 70, 90))
		settle(t, w.Tester)
		if short := w.tops(t, accountNames[:1])[0] - places[0]; short > 0 { // with fewer accounts the page ends sooner
			w.down(t, short)
		}
		if got := w.tops(t, accountNames); !slices.Equal(got, places) {
			t.Fatal(name, "leaves the rows elsewhere", got, places)
		}
	}
}

func TestAModelThatUnfoldsAgainIsInPlace(t *testing.T) {
	v, swapped := modelsScreen(t), modelsScreen(t)
	n := len(v.Models)
	swapped.Models[n-1], swapped.Models[n-2] = swapped.Models[n-2], swapped.Models[n-1]
	w := openScrolled(t, v)
	t.Cleanup(func() { pnModelState.open.Set(false) })
	pnModelState.open.Set(true)
	settle(t, w.Tester)
	pnModelState.open.Set(false)
	settle(t, w.Tester)
	w.view.Set(swapped)
	settle(t, w.Tester)
	pnModelState.open.Set(true)
	w.Frame()
	names := []string{v.Models[n-1].Model, v.Models[n-2].Model}
	tops := w.tops(t, names)
	settle(t, w.Tester)
	if got := w.tops(t, names); !slices.Equal(got, tops) || got[1]-got[0] != pnModelPageRow {
		t.Error("the rows glide as they unfold", tops, got)
	}
}

func TestEmptiedModelsReturnInPlace(t *testing.T) {
	first, swapped := modelsScreen(t), modelsScreen(t)
	swapped.Models[0], swapped.Models[2] = swapped.Models[2], swapped.Models[0]
	empty := modelsScreen(t)
	empty.Models = nil
	w := openScrolled(t, first)
	w.view.Set(empty)
	settle(t, w.Tester)
	w.view.Set(swapped)
	w.Frame()
	names := []string{swapped.Models[0].Model, swapped.Models[2].Model}
	tops := w.tops(t, names)
	settle(t, w.Tester)
	if got := w.tops(t, names); !slices.Equal(got, tops) {
		t.Error("models that come back after an empty table glide", tops, got)
	}
}

func TestAReorderMidGlideTurnsWithoutAJump(t *testing.T) {
	first := quotaScreen(Selection{}, 10, 30, 50, 70, 90)
	w := openScrolled(t, first)
	from, head := w.tops(t, accountNames), w.quotaHead(t)
	over := w.above(head)
	w.view.Set(quotaScreen(Selection{}, 70, 30, 50, 10, 90))
	w.Advance(120 * time.Millisecond)
	mid := w.tops(t, accountNames)
	if mid[0] <= from[0] || mid[0] >= from[3] {
		t.Fatalf("row did not start gliding: from=%v mid=%v", from, mid)
	}
	w.view.Set(quotaScreen(Selection{}, 10, 30, 50, 70, 90))
	w.Frame()
	turn := w.tops(t, accountNames)
	if turn[0] < from[0] || turn[0] > mid[0]+1 {
		t.Fatalf("row jumped when reversing mid-glide: from=%v mid=%v turn=%v", from, mid, turn)
	}
	if !bytes.Equal(over, w.above(head)) {
		t.Fatal("row painted above table when reversing mid-glide")
	}
	settle(t, w.Tester)
	if got := w.tops(t, accountNames); !slices.Equal(got, from) {
		t.Error("rows did not return to original places", got, from)
	}
}

func TestLessMotionPutsTheRowsInPlaceAtOnce(t *testing.T) {
	w := openScrolled(t, quotaScreen(Selection{}, 10, 30, 50, 70, 90))
	from := w.tops(t, accountNames)
	w.SetReduceMotion(true)
	w.view.Set(quotaScreen(Selection{}, 70, 30, 50, 10, 90))
	w.Frame()
	if got := w.tops(t, accountNames); got[0] != from[3] || got[3] != from[0] {
		t.Error("the rows still glide", got, from)
	}
}
