package pages

import (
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
	View     *ui.Signal[*Screen]
	navigate func(Selection)
	want     Selection             // the page asked for last
	seen     map[Selection]*Screen // the last screen of each page
	next     *Screen               // figures that wait
	busy     bool                  // the pointer moves, presses or reads a tip
	held     bool                  // a panel is open, which new figures would make anew
	asked    bool                  // an action waits for its result
	stale    bool                  // the page was opened and has no new figures yet
	after    func(time.Duration, func()) func()
	stop     map[string]func() // the timers that run, by what they end
}

// NewGate has navigate fetch the figures of a page that the user opens.
func NewGate(navigate func(Selection)) *Gate {
	return &Gate{
		View: ui.NewSignal[*Screen](nil), navigate: navigate,
		seen: map[Selection]*Screen{}, stop: map[string]func(){},
	}
}

// Mount watches the pointer around body, which shows the view.
func (g *Gate) Mount(body func()) {
	g.after = ui.Current().After
	g.busy, g.held, g.asked = false, false, false // as an earlier window left them
	g.stale = true                                // it still shows what that window did
	clear(g.stop)
	ui.Watch(pnTime.shown.Get, func(open, was bool) {
		if g.held = open; was && !open {
			g.release()
		}
	})
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).
		OnPointerMove(func(float32, float32) { g.touch() }).
		OnPressInside(g.touch).
		OnHover(func(in bool) {
			if !in {
				g.rest()
			}
		}).
		Children(body)
}

// Arrive takes a screen from the background.
func (g *Gate) Arrive(v *Screen) {
	g.listen(v)
	if len(g.seen) >= gateKept {
		clear(g.seen)
	}
	g.seen[v.Select] = v
	if v.Select != g.want {
		return // left before its query was done
	}
	now := g.View.Peek()
	waits := (g.busy || g.held) && !g.asked && !g.stale && now != nil
	g.stale = false
	if !waits {
		g.show(v)
		return
	}
	if g.next == nil {
		g.time("longest", gateLongest, g.flush)
	}
	g.next = v
}

// Open goes to a page. Until its figures are there, the window shows what the
// page showed last, or marks where it is going.
func (g *Gate) Open(sel Selection) {
	g.want, g.stale = sel, true
	g.navigate(sel)
	if v := g.seen[sel]; v != nil {
		g.show(v)
	} else if now := g.View.Peek(); now != nil {
		w := *now
		w.Going = &sel
		g.show(&w)
	}
}

// listen has the actions of a screen show their results at once.
func (g *Gate) listen(v *Screen) {
	if act := v.QuotaAction; act != nil {
		v.QuotaAction = func(a index.QuotaAction) { g.Ask(); act(a) }
	}
	if save := v.SaveNotices; save != nil {
		v.SaveNotices = func(change func(*meter.Notices)) { g.Ask(); save(change) }
	}
	if set := v.SetAtLogin; set != nil {
		v.SetAtLogin = func(on bool) { g.Ask(); set(on) }
	}
}

// Forget lets go of what only an open window shows: the pages that it had, and
// the panel of the time.
func (g *Gate) Forget() {
	pnTime.shown.Set(false)
	clear(g.seen)
	g.next = nil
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
	g.next = nil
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
