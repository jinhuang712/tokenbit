package pages

import (
	"strconv"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// How the window moves. A page rises into place when it opens, and after that
// a figure moves only when it changes. New figures make every element of the
// page anew, so what moves is kept here, outside the elements.

const (
	pnMoveTime = 420 * time.Millisecond // of a figure, a bar or a block to its place
	pnMoveWave = 220 * time.Millisecond // until the last column of a chart sets off
	pnDrawTime = 640 * time.Millisecond // of a line from the first day to the last
	pnTurnTime = 200 * time.Millisecond // of a page coming in
	pnSoftTime = 130 * time.Millisecond // of a color under the pointer, and of a panel
	pnMoveRate = 60                     // frames a second of what is drawn
	pnTurnRise = 6                      // how far a page comes up
	rowStands  = .001                   // a row that is no further from its place is there
)

// What the pointer comes to is lit at once, also when new figures make it anew
// under the pointer, and fades when the pointer leaves.
var (
	pnLitAtOnce = ui.Animate(&ui.Transition{Opacity: true}) // which leaves the colors out
	pnFadesAway = ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: pnSoftTime}, Colors: true})
)

// pnHover is the ground of what the pointer is on.
func pnHover(ground s.Color) s.Attr {
	return s.Of(s.Hover(s.Background(ground), pnLitAtOnce), pnFadesAway)
}

const (
	pnLitStep  = .05 // of the way to pnMarkInk, for what has a ground at rest
	pnDownStep = .12 // and from the ground under the pointer to the one of a press
)

// pnTouch is the ground of what a click does something to: lit under the
// pointer, and a step brighter while the pointer or Space holds it down. What
// only shows a tip has pnHover, and what does nothing has neither.
func pnTouch(lit s.Color) s.Attr {
	return s.Of(pnHover(lit), s.Pressed(s.Background(lit.Mix(pnMarkInk, pnDownStep)), pnLitAtOnce))
}

// pnTouchOn is pnTouch for what has a ground at rest.
func pnTouchOn(ground s.Color) s.Attr {
	return s.Of(s.Background(ground), pnTouch(ground.Mix(pnMarkInk, pnLitStep)))
}

// pnGroupInk is the ink of a part that lights up with the group around it.
func pnGroupInk(rests, lit s.Color) s.Attr {
	return s.Of(s.TextColor(rests), s.GroupHover(s.TextColor(lit), pnLitAtOnce), pnFadesAway)
}

// pnTouchInk is pnGroupInk for a group without a ground, whose ink also tells
// of a press.
func pnTouchInk(rests, lit, down s.Color) s.Attr {
	return s.Of(pnGroupInk(rests, lit), s.GroupPressed(s.TextColor(down), pnLitAtOnce))
}

// pnPanelIn has a panel come out from under what opened it, and fade away.
var pnPanelIn = s.Of(
	ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: pnSoftTime}, Opacity: true, Pose: true}),
	s.Enter(s.Opacity(0), s.Y(-pnTurnRise)), s.Exit(s.Opacity(0)),
)

// moves are the figures of one window that move, by name.
type moves struct {
	window *ui.Context
	page   string
	at     map[string]*move
	said   map[string]saying // the figures that are written
	tables map[string]map[string]*rowMove
	in     *ui.Animated // how much of the page shows
	rise   *ui.Animated // how far below its place it is
}

var pnMoves, glanceMoves = &moves{}, &moves{}

// turn begins to draw a page. Another page, or the same in a new window, comes
// in anew; the same one goes on from where it is.
func (m *moves) turn(page string) {
	in, rise := float32(0), float32(pnTurnRise)
	if c := ui.Current(); m.window == c && m.page == page {
		in, rise = m.in.Peek(), m.rise.Peek()
	} else {
		m.window, m.page, m.at, m.said, m.tables = c, page, map[string]*move{}, map[string]saying{}, nil
	}
	m.in = ui.NewAnimated(in, ui.Animation{Duration: pnTurnTime, NonMotion: true})
	m.rise = ui.NewAnimated(rise, ui.Animation{Duration: pnTurnTime})
	m.in.Set(1)
	m.rise.Set(0)
}

// enter is the look of what comes in with the page.
func (m *moves) enter() s.Attr {
	return s.Of(ui.LiveOpacity(m.in), ui.LivePose(ui.AnimatedPose{Y: m.rise}))
}

// pillID is the ground of what is on in a switch of a page.
type pillID struct{ page, name string }

// pill has that ground slide over from what was on before.
func (m *moves) pill(name string) s.Attr {
	return ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: pnTurnTime}, Match: pillID{m.page, name}})
}

// saying is a figure as it is written, and what it was before.
type saying struct {
	before, now string
	since       time.Time
}

// text is a figure whose digits roll to their new values. A page that is made
// anew as they set off has them set off again.
func (m *moves) text(name, value string) ui.Element {
	last, now := m.said[name], ui.Current().Now()
	if last.now != value {
		last = saying{last.now, value, now}
		m.said[name] = last
	}
	if last.before == "" || now.Sub(last.since) > pnSoftTime {
		return ui.Text(value)
	}
	shown := ui.NewSignal(last.before)
	ui.AfterFrame(func() { shown.Set(value) }) // it rolls from what a frame has shown
	return ui.Text(shown).ContentTransition(ui.ContentTransition{Numeric: true, Animation: ui.Animation{Duration: pnMoveTime}})
}

// figureLine is a line of figures that is being made. A figure is known by its
// line and its place there, so that it finds what it was in the page before.
type figureLine struct {
	in    *moves // nil where figures stand still
	name  string
	count int
}

var pnWritten = &figureLine{}

// line has the figures that body makes roll to their new values.
func (m *moves) line(name string, body func()) {
	outer := *pnWritten
	*pnWritten = figureLine{in: m, name: name}
	body()
	*pnWritten = outer
}

// figure is the next one of the line.
func (l *figureLine) figure(value string) ui.Element {
	if l.in == nil {
		return ui.Text(value)
	}
	l.count++
	return l.in.text(l.name+" "+strconv.Itoa(l.count), value)
}

// rowMove is where a row stands in its table, and how far off it still shows.
type rowMove struct {
	y     float32
	off   *ui.Animated  // nil when it does not move
	until time.Time     // a glide ends
	by    *ui.Animation // the spring that it goes by instead, since the user let go
	lift  *rowLift      // of a row that the user can drag
}

// tableRows are the rows of a table that is being made.
type tableRows struct {
	in         *moves
	last, next map[string]*rowMove
	now        time.Time
}

// table is a table that may scroll. The rows that body makes glide to their
// places when the order changes. Each tells how far down the table it stands,
// which stays the same however far the page is scrolled.
func (m *moves) table(table string, body func(rows *tableRows)) {
	rows := &tableRows{in: m, last: m.tables[table], next: map[string]*rowMove{}, now: ui.Current().Now()}
	body(rows)
	if m.tables == nil {
		m.tables = map[string]map[string]*rowMove{}
	}
	m.tables[table] = rows.next // without the rows that are gone, which come back in place
}

// row is a row that nobody drags.
func (t *tableRows) row(name string, y float32, draw func()) {
	at := t.last[name].to(y, t.now)
	var look s.Attr
	if at.off != nil {
		look = ui.LivePose(ui.AnimatedPose{Y: at.off})
	}
	t.stand(name, at, look, draw)
}

// still is a row that cannot be dragged now, though it may still be landing
// from a drag that just ended.
func (t *tableRows) still(name string, y, card float32, draw func()) {
	last := t.last[name]
	if last == nil || last.lift == nil || ui.Untrack(last.level) == 0 {
		t.row(name, y, draw)
		return
	}
	t.loose(name, y, func(at *rowMove) {
		at.lift.ground(card)
		draw()
	})
}

// loose is a row that the user can drag, which moves it by what this returns.
// Nothing else moves it.
func (t *tableRows) loose(name string, y float32, draw func(at *rowMove)) *rowMove {
	last := t.last[name]
	at := last.to(y, t.now)
	if at.off == nil {
		at.off = ui.NewAnimated(0, accountParts)
	}
	at.lift = last.falling()
	look := s.Of(ui.LivePose(ui.AnimatedPose{Y: at.off, Scale: at.lift.scale}), s.ZIndex(at.level), s.Cursor(at.lift.cursor))
	t.stand(name, at, look, func() { draw(at) })
	return at
}

func (t *tableRows) stand(name string, at *rowMove, look s.Attr, draw func()) {
	t.next[name] = at
	ui.Column().Style(s.Width(s.Fill), s.Shrink(0), look).Children(func() { t.in.line(name, draw) })
}

// to has a row that was at r, or nowhere, go to y from where it shows. One that
// is on its way there already arrives when it was going to, and one that the
// user let go of keeps its speed.
func (r *rowMove) to(y float32, now time.Time) *rowMove {
	at := &rowMove{y: y}
	if r == nil {
		return at
	}
	start, lasts := r.y-y, pnMoveTime
	if r.off != nil {
		start += r.off.Peek()
	}
	if r.by != nil && (max(start, -start) > rowStands || !resting(r.off)) {
		by := *r.by
		by.Spring.Velocity = r.off.Velocity()
		if at.goes(start, by) {
			at.by = r.by
		}
		return at
	}
	if y == r.y {
		lasts = min(r.until.Sub(now), pnMoveTime)
	}
	if max(start, -start) > rowStands && lasts > 0 && at.goes(start, ui.Animation{Duration: lasts}) {
		at.until = now.Add(lasts)
	}
	return at
}

// goes has the row go to its place from as far off as start, and reports
// whether it has any way to go.
func (r *rowMove) goes(start float32, by ui.Animation) bool {
	off := ui.NewAnimated(start, by)
	off.Set(0)
	if resting(off) {
		return false
	}
	r.off = off
	return true
}

// resting reports that a value has arrived. It is only peeked at, or each frame
// would make the page anew.
func resting(value *ui.Animated) bool { return ui.Untrack(value.Settled) }

// move is a figure on its way from what the window showed last.
type move struct {
	from, to, shown float32
	began           time.Time // zero until it shows
	wait, lasts     time.Duration
}

// to has the figure of that name go to a value, the first time from start.
func (m *moves) to(name string, start, value float32) *move {
	last := m.at[name]
	switch {
	case last == nil:
		last = &move{from: start, to: value, shown: start, lasts: pnMoveTime}
	case last.to != value:
		last = &move{from: last.shown, to: value, shown: last.shown, lasts: pnMoveTime}
	}
	m.at[name] = last
	return last
}

// beat goes from 0 to 1 each time that a figure is another one, the first
// time after a wait.
func (m *moves) beat(name, value string, wait time.Duration) *move {
	last, known := m.said[name]
	if known && last.now == value {
		return m.to(name, 0, 1)
	}
	m.said[name] = saying{now: value}
	delete(m.at, name)
	beat := m.to(name, 0, 1)
	if !known {
		beat.wait = wait
	}
	return beat
}

// jump has the figure at a value at once, as what the pointer moves itself.
func (m *moves) jump(name string, value float32) *move { return m.to(name, value, value).rest() }

func (m *move) rest() *move {
	m.from, m.shown = m.to, m.to
	return m
}

// over has the figure take its own time.
func (m *move) over(lasts time.Duration) *move {
	m.lasts = lasts
	return m
}

// row has the columns of a chart go to their heights, each known by its place.
func (m *moves) row(name string, heights []float32) []*move {
	keys := make([]string, len(heights))
	for i := range keys {
		keys[i] = name + strconv.Itoa(i)
	}
	return m.columns(keys, heights)
}

// columns has the columns of a chart go to their heights, one after the other
// when they rise for the first time.
func (m *moves) columns(keys []string, heights []float32) []*move {
	out := make([]*move, len(heights))
	for i, height := range heights {
		out[i] = m.to(keys[i], 0, height)
		if out[i].began.IsZero() && out[i].from == 0 {
			out[i].wait = pnMoveWave * time.Duration(i) / time.Duration(len(heights))
		}
	}
	return out
}

// nowAll are the figures of a row in this frame.
func nowAll(p *ui.Painter, row []*move) []float32 {
	out := make([]float32, len(row))
	for i, m := range row {
		out[i] = m.now(p)
	}
	return out
}

// now is the figure in this frame. It asks for the next one until it arrived.
func (m *move) now(p *ui.Painter) float32 {
	if m.from == m.to || p.ReduceMotion() {
		return m.rest().to
	}
	if m.began.IsZero() {
		m.began = p.Now()
	}
	gone := float32(p.Now().Sub(m.began)-m.wait) / float32(m.lasts)
	if gone >= 1 {
		return m.rest().to
	}
	p.AnimationFrameRate(pnMoveRate)
	m.shown = m.from + (m.to-m.from)*ui.EaseOut(max(gone, 0))
	return m.shown
}
