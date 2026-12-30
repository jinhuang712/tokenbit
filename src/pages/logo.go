package pages

import (
	"math"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// The logo is nine squares that light toward the lower right. They hop the
// same way, one diagonal after the other: all the time while a refresh runs,
// once as new figures come in, and softly now and then while nothing happens.

const (
	pnMarkSide  = 5.5
	pnMarkPitch = 7
	pnMarkRound = .7
	pnMarkRoom  = 4 // above and below the squares, for their hops
	pnMarkLines = 5 // diagonals

	pnHopEvery  = 760 * time.Millisecond // from one hop of a square to the next
	pnHopWave   = 68 * time.Millisecond  // from one diagonal to the next
	pnHopUp     = .56                    // of that time a square is in the air
	pnHopDown   = .74                    // until then it settles
	pnHopRise   = 3.3
	pnHopSink   = .12 // of the rise, as it settles
	pnHopSwell  = .12
	pnHopGlow   = .55
	pnHopFade   = 260 * time.Millisecond // of what was in the air as the logo changes its pace
	pnOnceRise  = 3.2
	pnOnceGlow  = .7
	pnOnceTime  = 840 * time.Millisecond // until the last diagonal has settled
	pnIdleEvery = 2800 * time.Millisecond
	pnIdleTime  = 1050 * time.Millisecond // of a ripple
	pnIdleWave  = 110 * time.Millisecond
	pnIdleRise  = 1.35
	pnIdleGlow  = .22
	pnIdleRate  = 30 // frames a second, enough for so little
)

// pnIdleMark has the logo ripple while nothing happens. Tests of what else
// moves switch it off.
var pnIdleMark = true

// MarkLight is how bright the squares of the logo are, row by row.
var MarkLight = [...]float32{.25, .45, 1, .25, .7, 1, .7, 1, 1}

// pnMark is the logo.
func pnMark() {
	const wide = 2*pnMarkPitch + pnMarkSide
	pnSide.logo = ui.Box().Style(s.Width(wide), s.Height(wide+2*pnMarkRoom), s.Shrink(0)).Draw(pnSide.hops.draw)
}

// pnMarkWaking is the logo while there is nothing to show yet. It hops on as
// the first page comes in.
func pnMarkWaking() {
	now := pnSide.in(ui.Current())
	pnSide.hops.run(now, time.Time{}, pnIdleRate) // the logs are read meanwhile, which is work enough
	pnMark()
}

// hop is how far a square is from its rest.
type hop struct{ rise, swell, glow float32 }

func (h hop) add(o hop, part float32) hop {
	return hop{h.rise + o.rise*part, h.swell + o.swell*part, h.glow + o.glow*part}
}

// pace is what the logo hops for.
type pace int

const (
	paceIdle pace = iota
	paceOnce
	paceBusy
)

// hops is the motion of the logo. All of it follows from the time, so that it
// goes on over new elements.
type hops struct {
	pace  pace
	since time.Time // of the first hop at this pace
	ends  time.Time // of the busy pace, zero while nobody knows
	rate  float32   // frames a second of the busy pace
	left  [pnMarkLines]hop
	from  time.Time // when the squares were left there
}

// run has the logo hop on and on, until ends if that is known.
func (h *hops) run(now, ends time.Time, rate float32) {
	h.pass(now)
	if h.pace != paceBusy {
		h.turn(paceBusy, now)
	}
	h.ends, h.rate = ends, rate
}

// once sends one wave over the logo, unless one is under way.
func (h *hops) once(now time.Time) {
	if h.pass(now); h.pace == paceIdle {
		h.turn(paceOnce, now)
	}
}

// pass goes over to the idle pace once another one is done.
func (h *hops) pass(now time.Time) {
	switch {
	case h.pace == paceBusy && !h.ends.IsZero() && !now.Before(h.ends):
		h.turn(paceIdle, h.ends)
	case h.pace == paceOnce && now.Sub(h.since) >= pnOnceTime:
		h.turn(paceIdle, h.since.Add(pnOnceTime))
	}
}

// turn changes the pace. What is in the air comes down from where it is.
func (h *hops) turn(to pace, now time.Time) {
	var left [pnMarkLines]hop
	for line := range left {
		left[line] = h.at(line, now)
	}
	*h = hops{pace: to, since: now, left: left, from: now}
	if to == paceIdle {
		h.since = now.Add(pnIdleEvery - pnIdleTime) // the logo rests first
	}
}

// at is where the squares of a diagonal are.
func (h *hops) at(line int, now time.Time) hop {
	gone := now.Sub(h.since)
	behind := func(wave time.Duration) time.Duration { return time.Duration(line) * wave }
	var to hop
	switch h.pace {
	case paceBusy:
		if gone -= behind(pnHopWave); gone > 0 {
			to = highHop(gone%pnHopEvery, pnHopRise, pnHopGlow)
		}
	case paceOnce:
		to = highHop(gone-behind(pnHopWave), pnOnceRise, pnOnceGlow)
	case paceIdle:
		if pnIdleMark && gone > 0 {
			to = softHop(gone%pnIdleEvery - behind(pnIdleWave))
		}
	}
	if fades := now.Sub(h.from); fades < pnHopFade {
		to = to.add(h.left[line], 1-ui.EaseInOut(max(float32(fades)/float32(pnHopFade), 0)))
	}
	to.rise = min(to.rise, pnHopRise)
	return to
}

// highHop throws a square up, a little larger and brighter, and has it sink in
// as it lands.
func highHop(gone time.Duration, rise, glow float32) hop {
	at := float64(gone) / float64(pnHopEvery)
	switch {
	case at <= 0 || at >= pnHopDown:
		return hop{}
	case at < pnHopUp:
		up := math.Sin(at / pnHopUp * math.Pi)
		lift := float32(math.Pow(up, .85))
		return hop{rise * lift, pnHopSwell * float32(up), glow * lift}
	}
	return hop{rise: -pnHopSink * rise * float32(math.Sin((at-pnHopUp)/(pnHopDown-pnHopUp)*math.Pi))}
}

// softHop lifts a square a little.
func softHop(gone time.Duration) hop {
	const takes = pnIdleTime - (pnMarkLines-1)*pnIdleWave
	if gone <= 0 || gone >= takes {
		return hop{}
	}
	up := float32(math.Sin(float64(gone) / float64(takes) * math.Pi))
	return hop{rise: pnIdleRise * up * up, glow: pnIdleGlow * up * up}
}

// next asks for the next frame. Between two ripples there is none.
func (h *hops) next(p *ui.Painter, now time.Time) {
	gone := now.Sub(h.since)
	switch {
	case h.pace == paceBusy:
		p.AnimationFrameRate(h.rate)
	case h.pace == paceOnce || now.Sub(h.from) < pnHopFade:
		p.AnimationFrameRate(pnMoveRate)
	case !pnIdleMark:
	case gone < 0:
		p.RepaintAfter(-gone)
	case gone%pnIdleEvery < pnIdleTime:
		p.AnimationFrameRate(pnIdleRate)
	default:
		p.RepaintAfter(pnIdleEvery - gone%pnIdleEvery)
	}
}

func (h *hops) draw(p *ui.Painter, r ui.Rect) {
	now, moves := p.Now(), !p.ReduceMotion()
	if h.pass(now); moves {
		h.next(p, now)
	}
	for i, light := range MarkLight {
		col, row := i%3, i/3
		box := ui.Rect{X: r.X + float32(col)*pnMarkPitch, Y: r.Y + pnMarkRoom + float32(row)*pnMarkPitch, W: pnMarkSide, H: pnMarkSide}
		var to hop
		if moves {
			to = h.at(col+row, now)
		}
		to.fill(p, box, light)
	}
}

func (h hop) fill(p *ui.Painter, box ui.Rect, light float32) {
	square := func() { p.Fill(box, pnMarkInk.Alpha(min(light+h.glow, 1)), pnMarkRound) }
	if h == (hop{}) {
		square()
		return
	}
	at := box.Center()
	p.Transform(ui.Scaling(1+h.swell, 1+h.swell).Around(at.X, at.Y).Then(ui.Translation(0, -h.rise)), square)
}
