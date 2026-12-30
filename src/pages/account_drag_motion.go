package pages

import (
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// How an account moves that is dragged. It comes off the page a little, the
// others make room, and a pocket shows where it would land. The places of the
// rows stay the same throughout, so none of this can sway back and forth.

const (
	accountGive  = 12    // the most that an account goes past the first or the last place
	accountGrown = 1.014 // the scale of one that is dragged
	accountRound = 4.8   // the corners of its card, and of the pocket
	accountRim   = 1
)

// What is above the other rows. An account that was let go passes under one
// that is held.
const (
	rowFalls = 9
	rowHeld  = 10
)

var (
	accountParts  = ui.Animation{Spring: ui.SpringOptions{Duration: 260 * time.Millisecond, Precision: .02}}
	accountLands  = ui.Animation{Spring: ui.SpringOptions{Duration: 260 * time.Millisecond, Bounce: .04, Precision: .02}}
	accountGrows  = ui.Animation{Spring: ui.SpringOptions{Duration: 200 * time.Millisecond, Bounce: .05, Precision: .0001}}
	accountShows  = ui.Animation{Duration: 110 * time.Millisecond, NonMotion: true}
	accountFades  = ui.Animation{Duration: 200 * time.Millisecond, NonMotion: true} // about as long as it takes to land
	pocketFollows = ui.Animation{Spring: ui.SpringOptions{Duration: 240 * time.Millisecond, Precision: .02}}
)

// rowLift is how far a row is off the page.
type rowLift struct {
	level *ui.Signal[int] // rowHeld, rowFalls, or zero on the page
	card  *ui.Animated    // how much of its card shows
	scale *ui.Animated
}

// falling is the lift of a row that is made anew, which goes on down from where
// it was.
func (r *rowMove) falling() *rowLift {
	if r == nil || r.lift == nil || ui.Untrack(r.level) == 0 {
		return &rowLift{ui.NewSignal(0), ui.NewAnimated(0, accountShows), ui.NewAnimated(1, accountGrows)}
	}
	was := r.lift
	now := &rowLift{ui.NewSignal(rowFalls), ui.NewAnimated(was.card.Peek(), accountFades), ui.NewAnimated(was.scale.Peek(), accountGrows)}
	now.card.Set(0)
	grows := accountGrows
	grows.Spring.Velocity = was.scale.Velocity()
	now.scale.Animate(1, grows)
	return now
}

// level is where the row is among the others, until it has landed.
func (r *rowMove) level() int {
	if r == nil || r.lift == nil {
		return 0
	}
	level := r.lift.level.Get()
	if level == rowFalls && (r.off == nil || r.off.Settled()) && r.lift.card.Settled() && r.lift.scale.Settled() {
		return 0
	}
	return level
}

func (l *rowLift) cursor() s.CursorShape {
	if l.level.Get() == rowHeld {
		return s.CursorGrabbing
	}
	return 0 // whatever it is on the page
}

// rise takes the row off the page, where it is a little larger.
func (l *rowLift) rise(scale float32) {
	l.level.Set(rowHeld)
	l.card.Animate(1, accountShows)
	l.scale.Animate(scale, accountGrows)
}

// land has the row go to where it is off its place by that much, at the speed
// that the pointer threw it.
func (r *rowMove) land(off, speed float32) {
	by := accountLands
	by.Spring.Velocity = speed
	r.by = &accountLands
	r.off.Stop() // or it would keep a speed of its own
	r.off.Animate(off, by)
	r.lift.level.Set(rowFalls)
	r.lift.card.Animate(0, accountFades)
	r.lift.scale.Animate(1, accountGrows)
}

// ground is the card under a row that is dragged, which reaches past it by over.
func (l *rowLift) ground(over float32) {
	ui.Box().IgnoreInput(true).Style(
		s.Position(s.Absolute), s.Top(-over), s.Bottom(-over), s.Left(-glanceLitX), s.Right(-glanceLitX),
		s.Background(pnCard), s.Radius(accountRound), s.BorderWidth(accountRim), s.BorderColor(pnBright.Alpha(.10)),
		s.Shadow(
			s.BoxShadow{Y: 3, Blur: 8, Color: s.Hex("#000000").Alpha(.36)},
			s.BoxShadow{Y: 1, Blur: 2, Color: s.Hex("#000000").Alpha(.24)},
		),
		ui.LiveOpacity(l.card),
	)
}

// accountPocket shows where an account that is dragged would land. It stays as
// the window is made anew.
type accountPocket struct {
	y, shows *ui.Animated
	height   float32
}

func newAccountPocket() accountPocket {
	return accountPocket{y: ui.NewAnimated(0, pocketFollows), shows: ui.NewAnimated(0, accountShows)}
}

func (k *accountPocket) open(y, height float32) {
	k.height = height
	k.y.Jump(y)
	k.shows.Set(1)
}

// drawRules paints quiet dividers between accounts while resting, and fades them
// out as a drag pocket appears.
func (k *accountPocket) drawRules(p *ui.Painter, area ui.Rect, places accountPlaces) {
	alpha := 1 - k.shows.Peek()
	if alpha <= 0 || len(places.tops) < 2 {
		return
	}
	gap := places.tops[1] - places.tops[0] - places.heights[0]
	mid := float32(int((gap - 1) / 2))
	ink := pnRule.Alpha(alpha)
	for _, top := range places.tops[1:] {
		p.Fill(ui.Rect{X: area.X, Y: area.Y + top - gap + mid, W: area.W, H: 1}, ink, 0)
	}
}

// draw paints the pocket behind the rows of an area.
func (k *accountPocket) draw(p *ui.Painter, area ui.Rect, over float32) {
	if !resting(k.y) || !resting(k.shows) {
		p.AnimationFrame()
	}
	shows := k.shows.Peek()
	if shows == 0 {
		return
	}
	box := ui.Rect{X: area.X - glanceLitX, Y: area.Y + k.y.Peek() - over, W: area.W + 2*glanceLitX, H: k.height + 2*over}
	p.Fill(box, pnTrack.Alpha(.65*shows), accountRound)
	p.Border(box, pnRule.Alpha(.85*shows), accountRim, accountRound)
}

// accountPlaces is where the rows of accounts stand that can be dragged among
// each other. Taller ones take more room wherever they go.
type accountPlaces struct{ tops, heights []float32 }

func placesOf(rows []accountStand) accountPlaces {
	var out accountPlaces
	for _, a := range rows {
		out.tops, out.heights = append(out.tops, a.y), append(out.heights, a.height)
	}
	return out
}

// of is where a row stands once it is the one of that number and the others have
// made room.
func (p accountPlaces) of(from, to int) float32 {
	if to <= from {
		return p.tops[to]
	}
	return p.tops[to] + p.heights[to] - p.heights[from]
}

// nearest is the number of the place whose middle is closest to that of a row
// which shows at y. A row is as tall in every place, so their tops tell.
func (p accountPlaces) nearest(from int, y float32) int {
	last := len(p.tops) - 1
	for to := range last {
		if y < (p.of(from, to)+p.of(from, to+1))/2 {
			return to
		}
	}
	return last
}

// shift is how far another row makes room for the one that goes to that place.
func (p accountPlaces) shift(row, from, to int) float32 {
	room := p.heights[from] + p.tops[1] - p.tops[0] - p.heights[0]
	switch {
	case from < row && row <= to:
		return -room
	case to <= row && row < from:
		return room
	}
	return 0
}

// ends is how far a row can go up and down from where it stands.
func (p accountPlaces) ends(from int) (up, down float32) {
	at := p.tops[from]
	return p.of(from, 0) - at, p.of(from, len(p.tops)-1) - at
}
