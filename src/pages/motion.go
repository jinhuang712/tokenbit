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
	in     *ui.Animated      // how much of the page shows
	rise   *ui.Animated      // how far below its place it is
}

var pnMoves, glanceMoves = &moves{}, &moves{}

// turn begins to draw a page. Another page, or the same in a new window, comes
// in anew; the same one goes on from where it is.
func (m *moves) turn(page string) {
	in, rise := float32(0), float32(pnTurnRise)
	if c := ui.Current(); m.window == c && m.page == page {
		in, rise = m.in.Peek(), m.rise.Peek()
	} else {
		m.window, m.page, m.at, m.said = c, page, map[string]*move{}, map[string]saying{}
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

// rowID is a row of a table on a page.
type rowID struct{ page, name string }

// tableRow is a row that glides to its place when the order changes.
func (m *moves) tableRow(name string, body func()) {
	glide := &ui.Transition{Animation: ui.Animation{Duration: pnMoveTime}, Position: true, Match: rowID{m.page, name}}
	ui.Column().Style(s.Width(s.Fill), s.Shrink(0), ui.Animate(glide)).Children(func() { m.line(name, body) })
}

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

// row has the columns of a chart go to their heights, one after the other
// when they rise for the first time.
func (m *moves) row(name string, heights []float32) []*move {
	out := make([]*move, len(heights))
	for i, height := range heights {
		out[i] = m.to(name+strconv.Itoa(i), 0, height)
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
