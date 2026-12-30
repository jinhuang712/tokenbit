package pages

import (
	"cmp"
	"encoding/json"
	"math"
	"slices"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/tokenbit/src/index"
	"github.com/jinhuang712/tokenbit/src/quota"
)

// How the head of the sidebar moves: the logo hops, and the button beside it
// turns while a refresh runs. New figures make both anew, so all of it is kept
// here, outside the elements.

const (
	pnSyncIcon  = 15
	pnSyncTurn  = 800 * time.Millisecond // of a whole turn
	pnSyncStart = 160 * time.Millisecond // until it turns that fast
	pnSyncLand  = 360 * time.Millisecond // of the last stretch
	pnSyncLast  = 54                     // degrees of the last stretch, which ui.EaseOut begins at the speed of the turn
	pnSyncHalf  = 180                    // degrees from upright to upright, since the icon is the same upside down
	pnSyncWhole = 360
	pnSyncWait  = 1200 * time.Millisecond // how long a click turns it that nothing answers
	pnSyncPress = .93
	pnPressTime = 80 * time.Millisecond

	degreesPerNano = pnSyncWhole / float64(pnSyncTurn)
)

// sideMotion is what moves in the sidebar of one window.
type sideMotion struct {
	window       *ui.Context
	page         Selection
	said         string // the figures of the page, to tell new ones by
	came         string // what the last checks came to, see refreshFacts
	refreshing   bool
	ask          func() // for a refresh, nil where nothing answers
	sync         spin
	hops         hops
	tones        moves // of the icon of the button
	logo, button ui.Element
}

var pnSide = &sideMotion{}

// pnRefreshing has the tip of the button tell of a refresh, also while the page
// around it has to wait.
var pnRefreshing = ui.NewSignal(false)

// in begins anew in another window, and tells the time there.
func (m *sideMotion) in(window *ui.Context) time.Time {
	now := window.Now()
	if m.window != window {
		*m = sideMotion{window: window, tones: moves{at: map[string]*move{}}, hops: hops{since: now}}
	}
	return now
}

// turn takes in a screen: whether a refresh runs, and figures that nobody
// asked for.
func (m *sideMotion) turn(v *Screen) {
	now, said := m.in(ui.Current()), figuresOf(v)
	news := m.page == v.Select && m.said != "" && said != "" && m.said != said && !m.refreshing
	m.follow(v, now)
	switch {
	case m.sync.turns(now):
	case m.hops.pace == paceBusy && m.hops.ends.IsZero(): // the app has woken up
		m.hops.run(now, now, pnMoveRate)
	case news:
		m.hops.once(now)
	}
	m.page, m.said = v.Select, said
}

// follow has the button and the logo move while a refresh runs. Where nothing
// answers, a click does not turn the button on either.
func (m *sideMotion) follow(v *Screen, now time.Time) {
	switch {
	case v.Refreshing:
		m.sync.start(now)
	case m.refreshing, v.Refresh == nil && m.sync.turns(now):
		m.sync.land(now)
	}
	if m.sync.turns(now) {
		m.hops.run(now, m.sync.lands, pnMoveRate)
	}
	m.refreshing, m.ask, m.came = v.Refreshing, v.Refresh, refreshFactsOf(v).lines(pnNow(v))
	if pnRefreshing.Peek() != v.Refreshing {
		pnRefreshing.Set(v.Refreshing)
	}
}

// catchUp follows a screen that the page does not show yet.
func (m *sideMotion) catchUp(v *Screen) {
	if m.window != nil {
		m.follow(v, m.window.Now())
		m.repaint()
	}
}

func (m *sideMotion) repaint() {
	if m.button.Valid() {
		m.button.Repaint()
	}
	if m.logo.Valid() {
		m.logo.Repaint()
	}
}

// refresh turns the button at once, and asks for a refresh unless one runs. The
// button may still be on its way to its place from the last one.
func (m *sideMotion) refresh() {
	now := m.window.Now()
	if m.ask == nil || m.refreshing || m.sync.turns(now) {
		return
	}
	m.sync.start(now)
	m.sync.land(now.Add(pnSyncWait))
	m.hops.run(now, m.sync.lands, pnMoveRate)
	m.repaint()
	m.ask()
}

// wave has the logo hop once.
func (m *sideMotion) wave() {
	m.hops.once(m.window.Now())
	if m.logo.Valid() {
		m.logo.Repaint()
	}
}

// figuresOf writes out what a page tells, to compare it with the next screen.
// What moves with the clock alone is left out: how old a reading is, the order
// that age gives them, when a quota was asked for, and the part of the week
// before that a week is compared with.
func figuresOf(v *Screen) string {
	said := []any{v.Total, len(v.Days)}
	if n := len(v.Days); n > 0 {
		said = append(said, v.Days[n-1].Total)
	}
	said = append(said, windowFigures(v.Windows), readingFigures(v.Observations), quotaFigures(v.Quota))
	for _, m := range v.Models {
		said = append(said, m.RouteKey, m.Total, m.Output, m.Count)
	}
	for _, e := range v.Ledger {
		said = append(said, e.Subscription, e.Paid, e.Unnamed)
		if e.Value != nil {
			said = append(said, e.Value.Used)
		}
	}
	if w := v.Weekly; w != nil {
		said = append(said, w.Speed.Now, w.Quota.Now, w.Refusals.Now)
	}
	out, _ := json.Marshal(said) // empty for a figure that is no number, which then brings no news
	return string(out)
}

func windowFigures(all []Allowance) []any {
	var windows []Allowance
	for _, w := range all {
		if w.Length != "" {
			windows = append(windows, w)
		}
	}
	slices.SortFunc(windows, func(a, b Allowance) int {
		return cmp.Or(
			cmp.Compare(a.Subscription, b.Subscription),
			cmp.Compare(a.Account, b.Account),
			cmp.Compare(a.Pool, b.Pool),
			cmp.Compare(a.Length, b.Length),
			cmp.Compare(a.Client, b.Client),
			cmp.Compare(a.Origin, b.Origin),
		)
	})
	var out []any
	for _, w := range windows {
		out = append(out, w.Subscription, w.Account, w.Pool, w.Length, w.Remaining)
	}
	return out
}

// readingFigures are in the order of the quotas already.
func readingFigures(all []index.ObservationView) []any {
	var out []any
	for _, o := range all {
		out = append(out, o.Kind, o.Subscription, o.Account, o.Pool, o.Currency, o.ResetType, o.Minutes)
		out = append(out, o.RemainingAmount, o.TotalAmount, o.UsedAmount, o.LimitAmount, o.UsedPercent, o.Available)
	}
	return out
}

func quotaFigures(all []quota.State) []any {
	quotas := slices.Clone(all)
	slices.SortFunc(quotas, func(a, b quota.State) int { return cmp.Compare(a.ID(), b.ID()) })
	var out []any
	for _, q := range quotas {
		code := q.Code
		if quotaWaits(code) {
			code = "ok"
		}
		out = append(out, q.ID(), q.Enabled, code)
	}
	return out
}

// spin is the turning of the button: it sets off softly, goes on at one speed
// and glides into its place. All of it follows from the time.
type spin struct {
	from  float64   // the angle that it set off from
	began time.Time // zero before the first turn
	lands time.Time // when the last stretch begins, zero while nobody knows
}

// start has it turn until it is told to land. One that is about to come to its
// place goes on from there, as fast as it still is.
func (t *spin) start(now time.Time) {
	switch {
	case t.rests(now):
		*t = spin{began: now}
	case t.turns(now):
		t.lands = time.Time{}
	default:
		left := 1 - float64(now.Sub(t.lands))/float64(pnSyncLand)
		next := spin{began: now.Add(-time.Duration(left * left * float64(pnSyncStart)))}
		next.from = math.Mod(t.angle(now), pnSyncWhole) - next.steady(now)
		*t = next
	}
}

// land has it glide into place from now on. It turns until the last stretch
// leads to upright, so that it never speeds up to get there, and has then gone
// half a turn at the least.
func (t *spin) land(now time.Time) {
	at := max(t.steady(now), t.from+pnSyncHalf-pnSyncLast)
	upright := math.Ceil((at+pnSyncLast)/pnSyncHalf) * pnSyncHalf
	way := (upright - pnSyncLast - t.from) / degreesPerNano
	t.lands = t.began.Add(time.Duration(way) + pnSyncStart/2)
}

// steady is the angle before it lands.
func (t *spin) steady(now time.Time) float64 {
	gone := max(now.Sub(t.began), 0)
	if gone < pnSyncStart {
		return t.from + degreesPerNano*float64(gone)*float64(gone)/float64(2*pnSyncStart)
	}
	return t.from + degreesPerNano*float64(gone-pnSyncStart/2)
}

func (t *spin) angle(now time.Time) float64 {
	if t.turns(now) {
		return t.steady(now)
	}
	gone := min(float32(now.Sub(t.lands))/float32(pnSyncLand), 1)
	return t.steady(t.lands) + pnSyncLast*float64(ui.EaseOut(gone))
}

// turns reports that it does not come to its place yet.
func (t *spin) turns(now time.Time) bool {
	return !t.began.IsZero() && (t.lands.IsZero() || now.Before(t.lands))
}

// rests reports that it stands upright.
func (t *spin) rests(now time.Time) bool {
	return !t.turns(now) && now.Sub(t.lands) >= pnSyncLand
}

// pnRefresh is the button that reads the logs and asks for the quotas anew.
func pnRefresh() {
	tip := func() string {
		does := Say("刷新本机用量与额度", "Refresh local usage and quotas")
		if pnRefreshing.Get() {
			does = Say("正在刷新…", "Refreshing…")
		}
		return joinLines(does, pnSide.came)
	}
	size := s.Of(s.Width(pnBarHeight), s.Height(pnBarHeight), s.Shrink(0), s.Radius(pnRadius))
	press := ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: pnPressTime}, Pose: true})
	pnTap(ui.Box().Style(size, pnNoHandle), pnSide.refresh).Group().Label(Say("刷新", "Refresh")).Tooltip(tip).Children(func() {
		ui.Box().Style(size, s.GroupPressed(s.Scale(pnSyncPress)), press).Children(func() {
			pnSide.button = ui.Box().Style(size, pnHover(pnCard)).Draw(pnSide.drawSync)
		})
	})
}

func (m *sideMotion) drawSync(p *ui.Painter, r ui.Rect) {
	now := p.Now()
	var pointed, busy float32
	var degrees float64
	if p.Hovered() {
		pointed = 1
	}
	if !m.sync.rests(now) {
		busy = 1
		if !p.ReduceMotion() {
			p.AnimationFrameRate(pnMoveRate)
			degrees = m.sync.angle(now)
		} else if !m.sync.lands.IsZero() {
			p.RepaintAfter(m.sync.lands.Add(pnSyncLand).Sub(now))
		}
	}
	syncIcon(p, r, pnIcon.Mix(pnInk, m.tone("pointer", pointed).now(p)).Mix(pnBright, m.tone("refresh", busy).now(p)), degrees)
}

// tone is a part of the color of the icon on its way to a value.
func (m *sideMotion) tone(name string, to float32) *move {
	return m.tones.to(name, to, to).over(pnSoftTime)
}

// syncIcon draws the icon in the middle of a box, turned clockwise. The arrows
// of the file point the other way, so it is drawn as in a mirror. It stands on
// whole pixels, or it would not turn around its own middle.
func syncIcon(p *ui.Painter, r ui.Rect, ink s.Color, degrees float64) {
	whole := func(v float32) float32 { return float32(math.Round(float64(v*p.Scale()))) / p.Scale() }
	side := whole(pnSyncIcon)
	box := centred(r, side, side)
	box.X, box.Y = whole(box.X), whole(box.Y)
	at := box.Center()
	turned := ui.Scaling(-1, 1).Then(ui.Rotation(float32(math.Mod(degrees, pnSyncWhole))))
	p.Transform(turned.Around(at.X, at.Y), func() { p.Icon(iconFile("ui/sync"), box, ink) })
}
