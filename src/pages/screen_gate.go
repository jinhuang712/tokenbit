package pages

import (
	"cmp"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/tokenbit/src/index"
	"github.com/jinhuang712/tokenbit/src/meter"
)

const (
	gateRest    = 5 * time.Second  // the pointer counts as busy this long after it moved
	gateLongest = 20 * time.Second // new figures wait no longer than this
	gateAnswer  = 3 * time.Second  // what a click asked for shows at once within this
	gateKept    = 32               // pages kept to show again
)

// Gate decides when a new screen replaces the one in the window. That
// makes every element anew, which drops a press that is under way and the tip
// under the pointer, and tools at work bring new figures every second. So
// figures that nobody asked for wait until the pointer rests, and a page that
// was open before shows again at once. It runs on the main thread.
type Gate struct {
	View       *ui.Signal[*Screen]
	navigate   func(Selection)
	kept       *keeper               // what the reader picked, for the pages to come
	want       Selection             // the page asked for last
	seen       map[Selection]*Screen // the last screen of each page
	next       *Screen               // figures that wait
	busy       bool                  // the pointer moves, presses or reads a tip
	held       bool                  // a panel is open, which new figures would make anew
	asked      bool                  // an action waits for its result
	stale      bool                  // the page was opened and has no new figures yet
	refreshing bool                  // a refresh runs, as far as the last screen knew
	told       bool                  // what the sidebar was told last
	failed     bool                  // the background loop stopped
	after      func(time.Duration, func()) func()
	stop       map[string]func() // the timers that run, by what they end
}

// NewGate has navigate fetch the figures of a page that the user opens.
func NewGate(navigate func(Selection)) *Gate {
	return &Gate{
		View: ui.NewSignal[*Screen](nil), navigate: navigate, kept: &keeper{},
		seen: map[Selection]*Screen{}, stop: map[string]func(){},
	}
}

// Mount watches the pointer around body, which shows the view.
func (g *Gate) Mount(body func()) {
	g.after = ui.Current().After
	g.kept.window, pnTime.kept = ui.Current(), g.kept // the page that the window had stands again
	g.busy, g.held, g.asked = false, false, false     // as an earlier window left them
	g.stale = true                                    // it still shows what that window did
	g.refreshed()
	clear(g.stop)
	ui.Watch(pnTime.shown.Get, func(open, was bool) {
		if g.held = open; was && !open {
			g.release()
		}
	})
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).
		OnPointerMove(func(float32, float32) { g.touch() }).
		OnPressInside(g.press).
		OnHover(func(in bool) {
			if !in {
				g.rest()
			}
		}).
		Children(body)
}

// Arrive takes a screen from the background. While the pointer is busy or a
// panel is open, only the refresh button and the logo tell of a refresh.
func (g *Gate) Arrive(v *Screen) {
	if g.failed {
		v = v.withoutRefresh()
	}
	if g.resolveAccount(v) {
		return
	}
	g.listen(v)
	now := g.View.Peek()
	turns := v.Refreshing != g.told
	g.refreshing = v.Refreshing
	if len(g.seen) >= gateKept {
		clear(g.seen)
	}
	g.seen[v.Select] = v
	if v.Select != g.want {
		return // left before its query was done
	}
	waits := now != nil && !g.stale && (g.held || g.busy && !g.asked)
	g.stale = false
	if !waits {
		g.show(v)
		return
	}
	if turns {
		g.told = v.Refreshing
		pnSide.catchUp(v)
	}
	if g.next == nil {
		g.time("longest", gateLongest, g.flush)
	}
	g.next = v
}

// A plan can acquire its first accounts while open. Its old totals no
// longer describe an account page. Query the new target only if still here.
func (g *Gate) resolveAccount(v *Screen) bool {
	if !pnIsOverview(v.Select.Page) || v.Select.Subscription.One() == "" {
		return false
	}
	target := v.resolvePlan(v.Select)
	if target == v.Select {
		return false
	}
	if v.Select == g.want {
		g.Open(target)
	}
	return true
}

// Open goes to a page. Until its figures are there, the window shows what the
// page showed last, or marks where it is going.
func (g *Gate) Open(sel Selection) {
	g.want, g.stale = sel, true
	g.navigate(sel)
	v := g.seen[sel]
	// A series has the same selection on either side of a reset. Only the
	// index can tell whether a cached "current" or "previous" still applies.
	if sel.Period == periodQuota {
		v = nil
	}
	if v == nil {
		now := g.View.Peek()
		if now == nil {
			return
		}
		w := *now
		w.Going = &sel
		v = &w
	}
	if v.Refreshing != g.refreshing { // it changed since that screen
		w := *v
		w.Refreshing = g.refreshing
		v = &w
	}
	g.show(v)
}

// Fail tells that nothing brings figures any more. No refresh goes on, and none
// can be asked for on any page.
func (g *Gate) Fail() {
	g.failed, g.refreshing, g.told = true, false, false
	for sel, v := range g.seen {
		g.seen[sel] = v.withoutRefresh()
	}
	v := cmp.Or(g.next, g.View.Peek())
	if v == nil {
		return
	}
	v = v.withoutRefresh()
	pnSide.catchUp(v)
	if g.held {
		g.next = v // for when the panel closes
		return
	}
	g.show(v)
}

// listen has the actions of a screen show their results at once.
func (g *Gate) listen(v *Screen) {
	if act := v.QuotaAction; act != nil {
		v.QuotaAction = func(all ...index.QuotaAction) { g.Ask(); act(all...) }
	}
	if save := v.SaveNotices; save != nil {
		v.SaveNotices = func(change func(*meter.Notices)) { g.Ask(); save(change) }
	}
	if set := v.SetAtLogin; set != nil {
		v.SetAtLogin = func(on bool) { g.Ask(); set(on) }
	}
	if refresh := v.Refresh; refresh != nil {
		v.Refresh = func() { g.Ask(); refresh() }
	}
}

// refreshed lets go of a refresh that began in an earlier window. If it still
// runs, the next screen tells.
func (g *Gate) refreshed() {
	g.refreshing, g.told = false, false
	now := g.View.Peek()
	switch {
	case now == nil:
	case g.failed:
		g.View.Set(now.withoutRefresh())
	case now.Refreshing:
		w := *now
		w.Refreshing = false
		g.View.Set(&w)
	}
}

// Forget lets go of what only an open window shows: the pages that it had, and
// the panel of the time.
func (g *Gate) Forget() {
	pnTime.shown.Set(false)
	pnRefreshing.Set(false)
	clear(g.seen)
	g.next, g.held, g.refreshing, g.told = nil, false, false, false
}

// Ask has the next figures show at once, since the user waits for them.
func (g *Gate) Ask() {
	g.asked = true
	g.time("asked", gateAnswer, func() { g.asked = false })
}

func (g *Gate) touch() {
	g.busy = true
	g.time("rest", gateRest, g.rest)
}

// press protects an active click or drag even within an earlier action's
// answer window; if this press completes an action, its click sets asked anew.
func (g *Gate) press() {
	if stop := g.stop["asked"]; stop != nil {
		stop()
		delete(g.stop, "asked")
	}
	g.asked = false
	g.touch()
}

func (g *Gate) rest() {
	g.busy = false
	g.flush()
}

func (g *Gate) flush() {
	if g.next != nil && !g.held {
		g.show(g.next)
	}
}

// release lets the figures in that waited for a panel to close. The press that
// closed it may still be under way, so they go on to wait for the pointer.
func (g *Gate) release() {
	g.time("longest", gateLongest, g.flush)
	g.touch()
}

func (g *Gate) show(v *Screen) {
	if g.failed {
		v = v.withoutRefresh()
	}
	g.next, g.told = nil, v.Refreshing
	pnRefreshing.Set(v.Refreshing)
	g.View.Set(v)
}

// time runs fn once d passed, instead of what ran under that name before.
func (g *Gate) time(name string, d time.Duration, fn func()) {
	if stop := g.stop[name]; stop != nil {
		stop()
	}
	if g.after == nil {
		return
	}
	g.stop[name] = g.after(d, fn)
}
