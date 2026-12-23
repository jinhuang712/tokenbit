package main

import (
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/tokenbit/internal/index"
	"github.com/jinhuang712/tokenbit/internal/meter"
)

const (
	gateRest    = 5 * time.Second  // the pointer counts as busy this long after it moved
	gateLongest = 20 * time.Second // new figures wait no longer than this
	gateAnswer  = 3 * time.Second  // what a click asked for shows at once within this
	gateKept    = 32               // pages kept to show again
)

// screenGate decides when a new screen replaces the one in the window. That
// makes every element anew, which drops a press that is under way and the tip
// under the pointer, and tools at work bring new figures every second. So
// figures that nobody asked for wait until the pointer rests, and a page that
// was open before shows again at once. It runs on the main thread.
type screenGate struct {
	view     *ui.Signal[*screen]
	navigate func(selection)
	want     selection             // the page asked for last
	seen     map[selection]*screen // the last screen of each page
	next     *screen               // figures that wait
	busy     bool                  // the pointer moves, presses or reads a tip
	held     bool                  // a panel is open, which new figures would make anew
	asked    bool                  // an action waits for its result
	stale    bool                  // the page was opened and has no new figures yet
	after    func(time.Duration, func()) func()
	stop     map[string]func() // the timers that run, by what they end
}

func newScreenGate(navigate func(selection)) *screenGate {
	return &screenGate{
		view: ui.NewSignal[*screen](nil), navigate: navigate,
		seen: map[selection]*screen{}, stop: map[string]func(){},
	}
}

// mount watches the pointer around body, which shows the view.
func (g *screenGate) mount(body func()) {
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

// arrive takes a screen from the background.
func (g *screenGate) arrive(v *screen) {
	g.listen(v)
	if len(g.seen) >= gateKept {
		clear(g.seen)
	}
	g.seen[v.Select] = v
	if v.Select != g.want {
		return // left before its query was done
	}
	now := g.view.Peek()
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

// open goes to a page. Until its figures are there, the window shows what the
// page showed last, or marks where it is going.
func (g *screenGate) open(sel selection) {
	g.want, g.stale = sel, true
	g.navigate(sel)
	if v := g.seen[sel]; v != nil {
		g.show(v)
	} else if now := g.view.Peek(); now != nil {
		w := *now
		w.Going = &sel
		g.show(&w)
	}
}

// listen has the actions of a screen show their results at once.
func (g *screenGate) listen(v *screen) {
	if act := v.quotaAction; act != nil {
		v.quotaAction = func(a index.QuotaAction) { g.ask(); act(a) }
	}
	if save := v.saveNotices; save != nil {
		v.saveNotices = func(change func(*meter.Notices)) { g.ask(); save(change) }
	}
	if set := v.setAtLogin; set != nil {
		v.setAtLogin = func(on bool) { g.ask(); set(on) }
	}
}

// forget lets go of the pages that only an open window shows again.
func (g *screenGate) forget() {
	clear(g.seen)
	g.next = nil
}

func (g *screenGate) ask() {
	g.asked = true
	g.time("asked", gateAnswer, func() { g.asked = false })
}

func (g *screenGate) touch() {
	g.busy = true
	g.time("rest", gateRest, g.rest)
}

func (g *screenGate) rest() {
	g.busy = false
	g.flush()
}

func (g *screenGate) flush() {
	if g.next != nil && !g.held {
		g.show(g.next)
	}
}

// release lets the figures in that waited for a panel to close. The press that
// closed it may still be under way, so they go on to wait for the pointer.
func (g *screenGate) release() {
	g.time("longest", gateLongest, g.flush)
	g.touch()
}

func (g *screenGate) show(v *screen) {
	g.next = nil
	g.view.Set(v)
}

// time runs fn once d passed, instead of what ran under that name before.
func (g *screenGate) time(name string, d time.Duration, fn func()) {
	if stop := g.stop[name]; stop != nil {
		stop()
	}
	if g.after == nil {
		return
	}
	g.stop[name] = g.after(d, fn)
}
