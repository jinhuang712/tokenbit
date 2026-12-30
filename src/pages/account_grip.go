package pages

import (
	"time"

	"github.com/egoist/mygo/ui"
)

// The pointer that holds an account, from the press until it lets go.

const (
	gripSlop        = 4    // a press that moves no further drags nothing
	gripEdge        = 44   // from an edge of what scrolls, where it scrolls
	gripClear       = 24   // from the edge to the first or last account, which then is in sight
	gripScroll      = 900  // points a second at the very edge
	gripScrollLeast = .25  // a smaller step than this counts as done
	gripFastest     = 1800 // points a second that an account is thrown with
	gripSlows       = 24   // from the first or the last place, where a throw comes to nothing
	gripSpeedFor    = 100 * time.Millisecond
	gripRests       = 50 * time.Millisecond // since the last move, and nothing is thrown
	gripStepMost    = 50 * time.Millisecond // a frame that comes late scrolls no further
)

// accountGrip is a press on an account, and the drag that comes of it.
type accountGrip struct {
	line     *accountLine
	from, to int      // the place of the account, and where it would go
	down, at ui.Point // where the press began, and the pointer now, in the window
	lifted   bool     // it is dragged
	hold     float32  // where the pointer was in the area as the account stood in its place
	top      float32  // where the area showed last
	speed    pointerSpeed
}

func (g *accountGrip) row() *rowMove { return g.line.moves[g.from] }

// move follows the pointer. The account comes along once it is clear that this
// is no click.
func (g *accountGrip) move(at ui.Point) {
	b := g.line.board
	g.speed.note(b.window.Now(), at.Y)
	if !g.lifted {
		if x, y := at.X-g.down.X, at.Y-g.down.Y; x*x+y*y <= gripSlop*gripSlop {
			return
		}
		g.lift(at)
	}
	g.follow(at)
	b.scrolls.Start() // for as long as something does
}

// lift takes the account where it shows, also on its way to another place. It
// does not jump by the way that the pointer went until now.
func (g *accountGrip) lift(at ui.Point) {
	l, b := g.line, g.line.board
	began := g.down.Y + min(max(at.Y-g.down.Y, -gripSlop), gripSlop)
	_, y, _ := l.zone.WindowToLocal(at.X, began)
	g.lifted, g.hold, g.top = true, y-g.row().off.Peek(), l.zone.Bounds().Y
	for _, row := range l.moves {
		if row.level() == 0 {
			row.lift.level.Set(0) // it has landed since it was dragged itself
		}
	}
	scale := float32(accountGrown)
	if b.window.Preferences().ReduceMotion {
		scale = 1
	}
	g.row().lift.rise(scale)
	b.pocket.open(l.places.tops[g.from], l.places.heights[g.from])
	l.zone.Repaint()
	b.hold.beginDrag()
	b.dragging.Set(true)
}

// follow has the account stay under the pointer, and the others make room.
func (g *accountGrip) follow(at ui.Point) {
	g.at = at
	l := g.line
	_, y, _ := l.zone.WindowToLocal(at.X, at.Y)
	up, down := l.places.ends(g.from)
	off := ui.Rubberband(y-g.hold, up, down, accountGive)
	g.row().off.Jump(off)
	to := g.from // where it goes back to from outside
	if l.takes(at) {
		to = l.places.nearest(g.from, l.places.tops[g.from]+off)
	}
	g.part(to)
}

// part has the others make room at another place.
func (g *accountGrip) part(to int) {
	if to == g.to {
		return
	}
	g.to = to
	l := g.line
	for i, row := range l.moves {
		if i != g.from {
			row.off.Animate(l.places.shift(i, g.from, to), accountParts)
		}
	}
	l.board.pocket.y.Set(l.places.of(g.from, to))
	l.zone.Repaint()
}

// land lets go of the account at a place. If the window is made anew there, each
// row goes on from where it shows, as fast as it goes.
func (g *accountGrip) land(to int, speed float32) {
	l := g.line
	g.part(to)
	for _, row := range l.moves {
		row.by = &accountParts
	}
	g.row().land(l.places.of(g.from, to)-l.places.tops[g.from], speed)
	l.board.pocket.shows.Animate(0, accountFades)
	l.zone.Repaint()
}

// thrown is the speed of the account as the pointer lets go. It comes to nothing
// toward the ends, which would hold the account anyway.
func (g *accountGrip) thrown() float32 {
	speed := g.speed.at(g.line.board.window.Now())
	off := g.row().off.Peek()
	up, down := g.line.places.ends(g.from)
	room := down - off
	if speed < 0 {
		room = off - up
	}
	return speed * min(max(room/gripSlows, 0), 1)
}

// scroll scrolls a frame's way while the pointer is close to an edge, as far as
// there are more accounts, and reports whether it did.
func (g *accountGrip) scroll(frame time.Duration) bool {
	l, view := g.line, g.line.board.view
	if !l.takes(g.at) {
		return false
	}
	box := view.el.Bounds()
	edge := min(gripEdge, box.H/3)
	dir, deep, hidden := scrollEdge(g.at.Y, box, l.zone.Bounds(), edge)
	if dir == 0 {
		return false
	}
	if frame <= 0 {
		return true
	}
	step := gripScroll * float32(min(frame, gripStepMost).Seconds()) / edge
	was := view.place.Y()
	next := min(max(was+dir*min(step*deep, hidden), 0), view.place.MaxY())
	if max(next-was, was-next) < gripScrollLeast {
		return false
	}
	view.el.ScrollTo(0, next)
	return true
}

func scrollEdge(y float32, box, area ui.Rect, edge float32) (dir, deep, hidden float32) {
	if d := edge - (y - box.Y); d > 0 {
		if h := min(box.Y+gripClear, y) - area.Y; h > 0 {
			return -1, d, h
		}
	}
	if d := edge - (box.Y + box.H - y); d > 0 {
		if h := area.Y + area.H - max(box.Y+box.H-gripClear, y+1); h > 0 {
			return 1, d, h
		}
	}
	return 0, 0, 0
}

// pointerSpeed tells how fast the pointer goes, by its last moves.
type pointerSpeed struct{ moves []pointerMove }

type pointerMove struct {
	at time.Time
	y  float32
}

func (p *pointerSpeed) note(now time.Time, y float32) {
	for len(p.moves) > 0 && now.Sub(p.moves[0].at) > gripSpeedFor {
		p.moves = p.moves[1:]
	}
	p.moves = append(p.moves, pointerMove{now, y})
}

func (p *pointerSpeed) at(now time.Time) float32 {
	if len(p.moves) == 0 {
		return 0
	}
	first, last := p.moves[0], p.moves[len(p.moves)-1]
	lasts := last.at.Sub(first.at)
	if lasts <= 0 || now.Sub(last.at) > gripRests {
		return 0
	}
	return min(max((last.y-first.y)/float32(lasts.Seconds()), -gripFastest), gripFastest)
}
