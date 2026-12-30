package pages

import (
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/tokenbit/src/index"
	"github.com/jinhuang712/tokenbit/src/meter"
)

// leadingPanel is the panel with rows that lead to the main window.
type leadingPanel struct {
	*accountsView
	led    []Destination
	opened int
}

func openLeading(t *testing.T, v *Screen, size ui.Rect) *leadingPanel {
	t.Helper()
	w := &leadingPanel{accountsView: &accountsView{order: NewAccountOrder(nil, nil), zoom: 1}}
	w.view = ui.NewSignal(v)
	ways := GlanceWays{Open: func() { w.opened++ }, Lead: func(to Destination) { w.led = append(w.led, to) }}
	w.open(t, size, func() { GlancePanelWith(w.view, func() string { return "" }, ways, w.order) })
	return w
}

// row is what a window reads out, which names its row.
func (w *leadingPanel) row(t *testing.T, a Allowance) ui.AccessInfo {
	t.Helper()
	row, ok := w.AccessNamed(pnWindowLabel(a, overviewNow))
	if !ok || row.Role != ui.RoleButton {
		t.Fatalf("no button for %+v in %q", a, w.Texts())
	}
	return row
}

// leads takes what the panel led to since the last time.
func (w *leadingPanel) leads(t *testing.T, what string, want ...Destination) {
	t.Helper()
	if !slices.Equal(w.led, want) || w.opened != 0 {
		t.Errorf("%s led to %+v and opened the window %d times, not to %+v", what, w.led, w.opened, want)
	}
	w.led, w.opened = nil, 0
}

// weekAndHours are two accounts with two windows each, and an old one.
func weekAndHours() *Screen {
	v := &Screen{Now: overviewNow, Aliases: map[string]string{"account one": "one", "account two": "two", "account three": "three"}}
	add := func(account, status string, minutes int64, percent float64) {
		a := left("codex", "chatgpt", account, minutes, percent)
		a.Pool, a.Status = "codex", status
		v.Windows = append(v.Windows, a)
	}
	add("account one", "one 5h", 300, 10)
	add("account one", "one 7d", 10080, 20)
	add("account two", "two 5h", 300, 60)
	add("account two", "two 7d", 10080, 70)
	add("account three", "three 7d", 10080, 80)
	v.Windows[4] = stale(v.Windows[4], 3*time.Hour)
	return v
}

func TestARowOfThePanelLeadsToItsWindow(t *testing.T) {
	eachLanguage(t, func(bool) {
		all, lone := weekAndHours(), weekAndHours()
		lone.Windows = lone.Windows[:2] // which nobody can drag
		for _, v := range []*Screen{all, lone} {
			w := openLeading(t, v, panelSize)
			for _, a := range v.Windows {
				want := Destination{Subscription: "chatgpt", Account: a.Account, Pool: "codex", Minutes: a.Minutes}
				w.ClickAt(w.row(t, a).Bounds.Center())
				settle(t, w.Tester)
				w.leads(t, "a click on "+a.Status, want)
				for name, key := range map[string]ui.Key{"Enter": ui.KeyEnter, "Space": ui.KeySpace} {
					if err := w.Focus(pnWindowLabel(a, overviewNow)); err != nil {
						t.Fatal(err)
					}
					w.Key(0, key)
					w.leads(t, name+" on "+a.Status, want)
				}
			}
			if err := w.Click(Say("打开", "Open")); err != nil || w.opened != 1 || len(w.led) != 0 {
				t.Error("the foot does not open the window as it is", err, w.opened, w.led)
			}
		}
	})
}

// A press that moves a little is a click. One that drags the account leads
// nowhere, wherever it ends, and leaves the row to the next click and key.
func TestADragOfARowIsNoClick(t *testing.T) {
	w := openLeading(t, weekAndHours(), panelSize)
	first, second := w.view.Peek().Windows[0], w.view.Peek().Windows[2]
	want := windowDestination(first)
	press := func() ui.Point {
		at := w.row(t, first).Bounds.Center()
		w.Press(at, 0)
		return at
	}
	at := press()
	at.Y += gripSlop - 1
	w.MoveTo(at)
	w.Release(at)
	settle(t, w.Tester)
	w.leads(t, "a press that shakes", want)

	at = press()
	w.MoveTo(ui.Point{X: at.X, Y: at.Y + 3*gripSlop})
	if !w.Animating() {
		t.Fatal("the row does not take the account along")
	}
	w.MoveTo(at)
	w.Release(at)
	settle(t, w.Tester)
	w.wants(t, "one two three")
	w.leads(t, "a drag back to where it was")

	at = press()
	w.MoveTo(ui.Point{X: at.X, Y: at.Y + 3*gripSlop})
	w.Key(0, ui.KeyEscape)
	w.Release(ui.Point{X: at.X, Y: at.Y + 3*gripSlop})
	settle(t, w.Tester)
	w.leads(t, "a drag that is given up")
	if err := w.Focus(pnWindowLabel(first, overviewNow)); err != nil {
		t.Fatal(err)
	}
	w.Key(0, ui.KeyEnter)
	w.leads(t, "Enter after a drag", want)

	at = press()
	w.MoveTo(ui.Point{X: at.X, Y: at.Y + 3*gripSlop})
	at.Y = w.row(t, second).Bounds.Center().Y + glanceRow
	w.MoveTo(at)
	w.Release(at)
	settle(t, w.Tester)
	w.wants(t, "two one three")
	w.leads(t, "a drag to another place")
	w.ClickAt(press())
	settle(t, w.Tester)
	w.leads(t, "a click after a drag", want)
}

// New figures come every few seconds, also between a press and its release.
func TestAClickOnARowLivesThroughNewFiguresOfThePanel(t *testing.T) {
	for name, windows := range map[string]int{"an account that can be dragged": 5, "a lone account": 2} {
		figures := func(percent float64) *Screen {
			v := weekAndHours()
			v.Windows = v.Windows[:windows]
			*v.Windows[0].Remaining = percent
			return v
		}
		w := openLeading(t, figures(10), panelSize)
		at := w.row(t, w.view.Peek().Windows[0]).Bounds.Center()
		w.Press(at, 0)
		w.view.Set(figures(9))
		w.Frame()
		w.Release(at)
		settle(t, w.Tester)
		w.leads(t, "a click on "+name, windowDestination(w.view.Peek().Windows[0]))
		if !w.HasExactText("9") {
			t.Errorf("%s: the figures that waited do not come in: %q", name, w.Texts())
		}
	}
}

// The keyboard goes from row to row and on to the foot, and stays on its row as
// new figures put another account above it.
func TestTheKeyboardStaysOnItsRowOfThePanel(t *testing.T) {
	w := openLeading(t, weekAndHours(), panelSize)
	focused := func() string {
		for _, a := range w.AccessAll() {
			if a.Focused {
				return a.Name
			}
		}
		return ""
	}
	for _, a := range append(slices.Clone(w.view.Peek().Windows), Allowance{}) {
		w.Key(0, ui.KeyTab)
		w.Frame()
		want := Say("打开 Tokenbit", "Open Tokenbit")
		if a.Account != "" {
			want = pnWindowLabel(a, overviewNow)
		}
		if got := focused(); got != want {
			t.Fatalf("Tab leads to %q, not to %q", got, want)
		}
	}
	if err := w.Focus(pnWindowLabel(w.view.Peek().Windows[1], overviewNow)); err != nil {
		t.Fatal(err)
	}
	next := weekAndHours()
	*next.Windows[2].Remaining = 2 // which is the first to run out now
	w.view.Set(next)
	settle(t, w.Tester)
	w.wants(t, "two one three")
	if got, want := focused(), pnWindowLabel(next.Windows[1], overviewNow); got != want {
		t.Fatalf("new figures move the focus to %q, not %q", got, want)
	}
	w.Key(0, ui.KeyEnter)
	w.leads(t, "Enter after new figures", windowDestination(next.Windows[1]))
}

// The rows leave the wheel to the list, and lead from where it was scrolled to.
func TestRowsOfThePanelScroll(t *testing.T) {
	w := openLeading(t, weekAndHours(), ui.Rect{W: GlanceWidth, H: 260})
	last := w.view.Peek().Windows[3]
	w.Scroll(w.row(t, w.view.Peek().Windows[0]).Bounds.Center(), 0, 140)
	settle(t, w.Tester)
	if glancePage.scroll.Y() == 0 {
		t.Fatal("the panel does not scroll over a row")
	}
	w.ClickAt(w.row(t, last).Bounds.Center())
	w.leads(t, "a click further down", windowDestination(last))
}

// A balance has no window, so it leads to its account.
func TestAReadingOfThePanelLeadsToItsAccount(t *testing.T) {
	used := 40.
	o := index.ObservationView{
		Client: "codex", Subscription: "chatgpt", Account: "account one", Kind: meter.ObservationBudget, Currency: "USD",
		AsOf: overviewNow.Add(-time.Minute), UsedPercent: &used,
	}
	v := weekAndHours()
	v.Observations = []index.ObservationView{o}
	w := openLeading(t, v, panelSize)
	var rows []ui.AccessInfo
	for _, a := range w.AccessAll() {
		if a.Role == ui.RoleButton && a.Name == newReading(o, overviewNow).about(overviewNow) {
			rows = append(rows, a)
		}
	}
	if len(rows) != 1 {
		t.Fatalf("%d buttons for the reading: %q", len(rows), w.Texts())
	}
	w.ClickAt(rows[0].Bounds.Center())
	settle(t, w.Tester)
	w.leads(t, "a click on a reading", Destination{Subscription: "chatgpt", Account: "account one"})
}

// Where the rows lead nowhere they are no buttons, and they stand where those
// that lead somewhere do.
func TestRowsThatLeadNowhereAreNoButtons(t *testing.T) {
	v := weekAndHours()
	still, leading := openAccounts(t, v, NewAccountOrder(nil, nil), panelSize), openLeading(t, v, panelSize)
	for _, a := range v.Windows {
		row, ok := still.AccessNamed(pnWindowLabel(a, overviewNow))
		if !ok || row.Role == ui.RoleButton || row.Bounds != leading.row(t, a).Bounds {
			t.Errorf("%s is %+v, and leads from %+v", a.Status, row, leading.row(t, a))
		}
	}
}
