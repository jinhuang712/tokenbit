package pages

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Destination is what a row of the menu bar panel or a notice leads to: a
// subscription or account. The window tells the page where to scroll.
type Destination struct {
	Subscription, Account string
	Pool                  string
	CycleBack             int
	CycleGroup            string
	Minutes               int64 // the length of the window, 0 for the account as a whole
}

// Selection is the page to open: the view of the subscription alone, whatever
// filtered the page before, or the whole overview where none is known.
func (d Destination) Selection() Selection {
	sel := Selection{Subscription: Subs(d.Subscription)}
	if sel.Subscription.One() != d.Subscription {
		return Selection{}
	}
	if d.Subscription != "" && d.Account != "" {
		sel.Account = d.Account
		sel.timeRange = lastDays(pnDaysInWeek)
		if d.CycleGroup != "" {
			sel.timeRange = quotaRange(d.CycleGroup, d.CycleBack)
		}
	}
	return sel
}

// HasAccount reports the account that it leads to.
func (d Destination) HasAccount(sub, account string) bool {
	return d.Account != "" && d.Subscription == sub && d.Account == account
}

// HasWindow reports the window that it leads to, whichever reading shows it.
func (d Destination) HasWindow(w Allowance) bool {
	return d.Minutes > 0 && d.HasAccount(w.Subscription, w.Account) && d.Pool == w.Pool && d.Minutes == w.Minutes
}

// windowDestination leads to a window of a screen.
func windowDestination(w Allowance) Destination {
	d := Destination{Subscription: w.Subscription, Account: w.Account, Pool: w.Pool, Minutes: w.Minutes}
	if w.CycleGroup != "" {
		d.CycleGroup, d.CycleBack = w.CycleGroup, w.cycleBack()
	}
	return d
}

// Arrival is where the main window was led to last. Turn grows each time, which
// tells a second way to the same place from new figures of it.
type Arrival struct {
	Destination
	Turn int
}

// pnLed lasts until the user goes to another page or closes the window.
var pnLed = ui.NewSignal(Arrival{})

// Led is where the user was led on the page of a selection. It is empty on every
// other page, also on the one that still shows while the figures are on their
// way.
func Led(sel Selection) Arrival {
	at := pnLed.Get()
	if at.Subscription == "" || at.Selection() != sel {
		return Arrival{Turn: at.Turn}
	}
	return at
}

// Lead goes to a destination, at the top of its page.
func (g *Gate) Lead(to Destination) {
	sel := to.Selection()
	pnTime.shown.Set(false)
	for part, place := range pnScroll.parts {
		if part.page == sel {
			place.ScrollTo(0, 0)
		}
	}
	pnLed.Set(Arrival{to, pnLed.Peek().Turn + 1})
	g.Open(sel)
}

// Unlead forgets where the user was led, as they go on by themselves.
func (g *Gate) Unlead() { pnLed.Set(Arrival{Turn: pnLed.Peek().Turn}) }

// mark keeps the same cell geometry as its neighbours. The arrival may
// survive many refreshes, but scrolling away is always the user's choice.
func (at Arrival) mark(el ui.Element) {
	el.Label(Say("定位到的额度", "Selected quota")).Draw(paintQuotaMark)
	if pnScroll.revealed != at.Turn {
		pnScroll.revealed = at.Turn
		el.ScrollIntoView(ui.ScrollIntoViewOptions{Align: s.Center})
	}
}

func paintQuotaMark(p *ui.Painter, r ui.Rect) {
	const inset, edge = 5, 2
	r.X -= inset
	r.Y -= inset
	r.W += inset
	r.H += 2 * inset
	p.Fill(r, pnAccent.Alpha(.12), inset)
	r.W = edge
	p.Fill(r, pnAccent, edge/2)
}
