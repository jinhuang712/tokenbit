package pages

import (
	"bytes"
	"image"
	"math"
	"strings"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/tokenbit/src/index"
	"github.com/jinhuang712/tokenbit/src/meter"
	"github.com/jinhuang712/tokenbit/src/quota"
)

// These tests see the sidebar as the user does, with a logo that ripples by
// itself.

// head is a window with a backend that notes what it is asked for.
type head struct {
	*gatedWindow
	asked int
}

func openHead(t *testing.T) *head {
	t.Helper()
	w := openWindow(t)
	pnIdleMark = true // stillLogo puts it back
	h := &head{gatedWindow: w}
	h.tell(Selection{}, 1, false)
	h.Advance(2 * time.Second) // the page has come in, and the logo rests after its first ripple
	return h
}

// tell brings a screen from the background.
func (h *head) tell(sel Selection, requests int64, refreshing bool) {
	h.gate.Arrive(&Screen{
		Select: sel, Found: found("chatgpt", "claude"), Now: overviewNow, From: index.Midnight(overviewNow), Until: overviewNow,
		Days: overviewDays(), Total: stats{Requests: requests}, Refreshing: refreshing, Refresh: func() { h.asked++ },
	})
	h.Frame()
}

// drawn is a part of the window.
func (h *head) drawn(box ui.Rect) []byte {
	part, ok := h.Image().SubImage(image.Rect(int(box.X)-1, int(box.Y)-1, int(box.X+box.W)+1, int(box.Y+box.H)+1)).(*image.RGBA)
	if !ok {
		return nil
	}
	var out bytes.Buffer
	for y := part.Rect.Min.Y; y < part.Rect.Max.Y; y++ {
		out.Write(part.Pix[part.PixOffset(part.Rect.Min.X, y):part.PixOffset(part.Rect.Max.X, y)])
	}
	return out.Bytes()
}

func (h *head) logo() []byte { return h.drawn(pnSide.logo.LayoutBounds()) }
func (h *head) icon() []byte { return h.drawn(pnSide.button.LayoutBounds()) }

func (h *head) click(t *testing.T, name string) {
	t.Helper()
	if err := h.Click(name); err != nil {
		t.Fatal(name, err)
	}
}

// highest is how far a square rises within a time, and fails where one jumps.
func (h *head) highest(t *testing.T, within time.Duration) float32 {
	t.Helper()
	var top float32
	last := h.squares()
	for range int(within / (16 * time.Millisecond)) {
		h.Frame()
		now := h.squares()
		for line, at := range now {
			if by := at.rise - last[line].rise; max(by, -by) > 1.4 {
				t.Fatalf("diagonal %d jumps by %.2f", line, by)
			}
			top = max(top, at.rise)
		}
		last = now
	}
	return top
}

func (h *head) squares() (out [pnMarkLines]hop) {
	for line := range out {
		out[line] = pnSide.hops.at(line, pnSide.window.Now())
	}
	return out
}

func TestTheHeadOfTheSidebarIsInLine(t *testing.T) {
	h := openHead(t)
	logo, button := pnSide.logo.LayoutBounds(), h.box(t, "刷新")
	if logo.X != LightsLeft || logo.Center().Y != Band/2 {
		t.Error("the logo is out of line", logo)
	}
	if want := (ui.Rect{X: 172, Y: 10, W: pnBarHeight, H: pnBarHeight}); button != want {
		t.Error("the button is at", button)
	}
	row, ok := h.AccessByRole(ui.RoleButton, "总览")
	if !ok || button.X+button.W != row.Bounds.X+row.Bounds.W {
		t.Error("the button does not end where the rows do", button, row.Bounds)
	}
	checkTexts(t, "the head", h.Tester, ui.TitleBar{})
	h.SetTitleBar(macButtons.room())
	checkTexts(t, "the head on a Mac", h.Tester, macButtons.room())
}

func (h *head) box(t *testing.T, name string) ui.Rect {
	t.Helper()
	box, ok := h.Find(name)
	if !ok {
		t.Fatal("no", name)
	}
	return box
}

func TestTheLogoRipplesNowAndThen(t *testing.T) {
	h := openHead(t)
	rests := h.logo()
	pnSide.hops = hops{since: h.now()}
	h.Repaint()
	if top := h.highest(t, pnIdleTime); top < pnIdleRise-.1 || top > pnIdleRise {
		t.Error("a ripple goes up by", top)
	}
	h.Advance(50 * time.Millisecond)
	drawn := h.Stats().Frames
	for range 3 {
		h.Advance(400 * time.Millisecond)
		if h.FrameRequested() || h.Animating() || !bytes.Equal(rests, h.logo()) {
			t.Fatal("the logo does not rest between two ripples")
		}
	}
	if n := h.Stats().Frames - drawn; n > 0 {
		t.Error("the window draws while the logo rests:", n)
	}
	h.Advance(700 * time.Millisecond)
	if bytes.Equal(rests, h.logo()) {
		t.Error("there is no second ripple")
	}
}

func (h *head) now() time.Time { return pnSide.window.Now() }

// Repaint has the logo take in a motion that a test gave it.
func (h *head) Repaint() {
	pnSide.logo.Repaint()
	h.Frame()
}

func TestALogoStandsStillWithLessMotion(t *testing.T) {
	h := openHead(t)
	h.SetReduceMotion(true)
	h.Advance(pnIdleEvery) // when the next ripple was due
	rests := h.logo()
	still := func(when string) {
		t.Helper()
		for range 40 {
			h.Advance(100 * time.Millisecond)
			if !bytes.Equal(rests, h.logo()) {
				t.Fatal("the logo moves", when)
			}
		}
		if h.FrameRequested() || h.Animating() {
			t.Error("the window draws", when)
		}
	}
	drawn := h.Stats().Frames
	still("with nothing to do")
	if n := h.Stats().Frames - drawn; n > 0 {
		t.Error("the window draws while nothing happens:", n)
	}
	h.click(t, "Tokenbit")
	still("after a click")
	h.tell(Selection{}, 2, false)
	still("with new figures")
	h.tell(Selection{}, 2, true)
	still("while it refreshes")
}

func TestTheLogoHopsOnceWhenClicked(t *testing.T) {
	h := openHead(t)
	rests := h.logo()
	before := h.WindowDrags()
	h.click(t, "Tokenbit")
	if pnSide.hops.pace != paceOnce {
		t.Fatal("the logo takes no click")
	}
	if top := h.highest(t, pnOnceTime); top < pnOnceRise-.2 {
		t.Error("a hop goes up by only", top)
	}
	h.Advance(pnHopFade + 100*time.Millisecond)
	if pnSide.hops.pace != paceIdle || !bytes.Equal(rests, h.logo()) {
		t.Error("the logo does not come to rest", pnSide.hops.pace)
	}
	if h.WindowDrags() != before || h.asked != 0 || len(h.went) != 0 {
		t.Error("the click did something else too", h.WindowDrags(), h.asked, h.went)
	}
	if h.Key(0, ui.KeyTab); h.focused() != "刷新" {
		t.Error("the logo takes the keyboard", h.focused())
	}
}

func TestTheLogoHopsForNewFiguresOnly(t *testing.T) {
	h := openWindow(t)
	pnIdleMark = true
	w := &head{gatedWindow: h}
	at := func(what string, want pace) {
		t.Helper()
		if got := pnSide.hops.pace; got != want {
			t.Fatalf("%s: the pace is %d, not %d", what, got, want)
		}
		w.Advance(4 * time.Second)
	}
	at("the window opened", paceIdle)
	w.tell(Selection{}, 1, false)
	at("the same figures", paceIdle)
	w.tell(Selection{}, 2, false)
	at("new figures", paceOnce)
	models := Selection{Page: "models"}
	w.gate.Open(models)
	w.Frame()
	at("on the way to another page", paceIdle)
	w.tell(models, 9, false)
	at("another page", paceIdle)
	w.gate.Open(Selection{})
	w.Frame()
	at("back on the first page", paceIdle)
	w.tell(models, 10, false)
	at("figures of a page that was left", paceIdle)
	w.tell(Selection{}, 2, false)
	at("the same figures as before", paceIdle)
}

// changedFigures are those of a page with a figure of every kind, after a
// change.
func changedFigures(change func(*Screen)) string {
	week := index.Change{Before: new(1.), Now: new(2.)}
	v := &Screen{
		Now: overviewNow, Checked: overviewNow, Days: overviewDays(), Total: stats{Token: 9, USD: new(3.), Hit: new(.5)},
		Windows: []Allowance{left("codex", "chatgpt", "one", 300, 84), left("claude", "claude", "two", 300, 62)},
		Models:  []index.ModelRow{{}, {}},
		Ledger:  []index.LedgerEntry{{Subscription: "claude", Paid: new(20.), Value: &index.ExpectedValue{PeriodUSD: new(7.)}}},
		Weekly:  &index.Weekly{Speed: week, Quota: week, Refusals: week},
		Quota:   []quota.State{{Client: "claude", Enabled: true, Code: "ok", LastAttempt: overviewNow}},

		Observations: []index.ObservationView{balanceOf(12, "USD"), inventoryOf(3)},
	}
	change(v)
	return figuresOf(v)
}

// Only figures count as news: not the time, how old a reading is, nor new
// addresses of the same ones.
func TestWhatIsNews(t *testing.T) {
	first, later := changedFigures(func(*Screen) {}), overviewNow.Add(time.Minute)
	for name, change := range map[string]func(*Screen){
		"nothing":              func(*Screen) {},
		"the time":             func(v *Screen) { v.Now, v.Checked = v.Now.Add(time.Hour), v.Checked.Add(time.Hour) },
		"the week before":      func(v *Screen) { v.Weekly.Baseline.Count++; v.Previous.Token++; v.Weekly.Speed.Before = new(5.) },
		"a refresh":            func(v *Screen) { v.Refreshing = true },
		"the settings":         func(v *Screen) { v.Settings = meter.Preferences{} },
		"where the user goes":  func(v *Screen) { v.Going = &Selection{Page: "models"} },
		"what can be done now": func(v *Screen) { v.Refresh = func() {} },
		"a routine attempt":    func(v *Screen) { v.Quota[0].LastAttempt = later },
		"a routine answer":     func(v *Screen) { v.Quota[0].LastSuccess, v.Quota[0].LocalAsOf = later, later },
		"the same reading":     func(v *Screen) { v.Windows[0].AsOf = later },
		"an old reading":       func(v *Screen) { v.Windows[0].Stale = true },
		"reordered readings":   func(v *Screen) { v.Windows[0], v.Windows[1] = v.Windows[1], v.Windows[0] },
		"the same balance":     func(v *Screen) { v.Observations[0].AsOf = later },
		"an old balance":       func(v *Screen) { v.Observations[0].Stale, v.Observations[0].Reason = true, "expired" },
		"a stale relay":        func(v *Screen) { v.Quota[0].Code = "relay_stale" },
		"a stale cache":        func(v *Screen) { v.Quota[0].Code = "claude_cache_stale" },
		"another source":       func(v *Screen) { v.Windows[0].Origin = "Codex 查询" },
		"a quota that ended":   func(v *Screen) { v.Windows[0].Ended, v.Windows[0].Stale = true, true },
	} {
		if changedFigures(change) != first {
			t.Error(name, "is no news")
		}
	}
	for name, change := range map[string]func(*Screen){
		"tokens":              func(v *Screen) { v.Total.Token++ },
		"a sum":               func(v *Screen) { *v.Total.USD++ },
		"an estimate":         func(v *Screen) { v.Total.USD = nil },
		"a day":               func(v *Screen) { v.Days = append(v.Days, point{}) },
		"today":               func(v *Screen) { v.Days[len(v.Days)-1].Total++ },
		"a quota":             func(v *Screen) { *v.Windows[0].Remaining-- },
		"a balance":           func(v *Screen) { *v.Observations[0].RemainingAmount-- },
		"an earned reset":     func(v *Screen) { *v.Observations[1].Available++ },
		"an unknown quota":    func(v *Screen) { v.Windows[0].Remaining = nil },
		"a model":             func(v *Screen) { v.Models[1].Output++ },
		"a billing cycle":     func(v *Screen) { v.Ledger[0].Value.Used.Count++ },
		"a speed":             func(v *Screen) { *v.Weekly.Speed.Now++ },
		"a check that is off": func(v *Screen) { v.Quota[0].Enabled = false },
		"a query that failed": func(v *Screen) { v.Quota[0].Code = "network_error" },
	} {
		if changedFigures(change) == first {
			t.Error(name, "is news")
		}
	}
}

// Claude readings from two clients and an aged statusline relay produce the
// same fingerprint through NewScreen, so clock-only updates do not hop.
func TestClaudeClockChangesAreNoNews(t *testing.T) {
	rem70, rem80 := 70., 80.
	code := meter.Window{Client: "claude", Subscription: "claude", Account: "acct", Profile: "default", Origin: "claude_statusline", Pool: "claude", Minutes: 300, Remaining: &rem70, AsOf: overviewNow}
	desk := meter.Window{Client: "claude-desktop", Subscription: "claude", Account: "acct", Profile: "default", Origin: "claude_history", Pool: "claude", Minutes: 300, Remaining: &rem80, AsOf: overviewNow}
	q := quota.State{Enabled: true, Code: "ok"}
	q.Client, q.Subscription, q.Account, q.Profile = "claude", "claude", "claude-default", "default"
	fresh := NewScreen(Selection{}, index.Report{Windows: []meter.Window{code, desk}, Quota: []quota.State{q}}, overviewNow)
	qStale := q
	qStale.Code = "relay_stale"
	codeStale := code
	codeStale.Stale = true
	aged := NewScreen(Selection{}, index.Report{Windows: []meter.Window{desk, codeStale}, Quota: []quota.State{qStale}}, overviewNow.Add(20*time.Minute))
	if figuresOf(fresh) != figuresOf(aged) {
		t.Fatal("clock-only Claude changes counted as news")
	}
}

// A figure that cannot be written out is no news, neither as it comes nor as
// it goes.
func TestAFigureThatIsNoNumberIsNoNews(t *testing.T) {
	h := openHead(t)
	for _, odd := range []float64{math.NaN(), 3, math.Inf(1)} {
		h.gate.Arrive(&Screen{Now: overviewNow, Days: overviewDays(), Total: stats{USD: &odd}})
		if h.Frame(); pnSide.hops.pace != paceIdle {
			t.Fatal("the logo hops for", odd)
		}
	}
}

func TestTheButtonRefreshes(t *testing.T) {
	h := openHead(t)
	icon, logo, before := h.icon(), h.logo(), h.WindowDrags()
	h.click(t, "刷新")
	h.MoveTo(ui.Point{X: 700, Y: 740})
	if h.asked != 1 || h.WindowDrags() != before {
		t.Fatal("the click is lost, or moves the window", h.asked, h.WindowDrags())
	}
	if pnSide.sync.angle(h.now()) <= 0 || pnSide.hops.pace != paceBusy {
		t.Fatal("nothing moves before the answer")
	}
	h.Advance(100 * time.Millisecond)
	if bytes.Equal(icon, h.icon()) {
		t.Fatal("the button does not turn")
	}
	h.tell(Selection{}, 1, true)
	if top := h.highest(t, 2*pnHopEvery); top < pnHopRise-.1 {
		t.Error("the logo hops up by only", top)
	}
	h.click(t, "刷新")
	h.click(t, "刷新")
	h.MoveTo(ui.Point{X: 700, Y: 740})
	if h.asked != 1 {
		t.Error("a refresh that runs is asked for again", h.asked)
	}
	h.Advance(5 * time.Second)
	if n := h.frames(); n < pnMoveRate-10 {
		t.Error("a refresh does not move smoothly:", n)
	}
	if !pnSide.sync.turns(h.now()) || pnSide.hops.pace != paceBusy {
		t.Fatal("it stops before the refresh does")
	}

	h.tell(Selection{}, 2, false)
	if pnSide.hops.pace == paceOnce {
		t.Error("the logo hops for figures that were asked for")
	}
	h.glides(t)
	h.highest(t, pnHopFade)
	pnIdleMark = false
	settle(t, h.Tester)
	if !bytes.Equal(icon, h.icon()) || !bytes.Equal(logo, h.logo()) {
		t.Error("the sidebar does not look as before")
	}
	if h.click(t, "刷新"); h.asked != 2 {
		t.Error("the button works only once")
	}
}

// glides follows the button into its place: always on, never faster than it
// turns, slower with every frame once it lands, and upright at the end.
func (h *head) glides(t *testing.T) {
	t.Helper()
	const pace, same = 360. * 16 / 800, 1e-3
	last, step := pnSide.sync.angle(h.now()), float64(pace)
	for frame := range 80 {
		h.Frame()
		if pnSide.sync.rests(h.now()) {
			end := pnSide.sync.angle(h.now())
			if off := math.Mod(end, pnSyncHalf); min(off, pnSyncHalf-off) > .01 {
				t.Errorf("it stops at %.2f degrees", end)
			}
			if step > pace/2 {
				t.Errorf("it stops at once, at %.1f degrees a frame", step)
			}
			return
		}
		now, before := pnSide.sync.angle(h.now()), step
		if step = now - last; step <= 0 || step > 1.05*pace {
			t.Fatalf("frame %d turns it by %.2f degrees", frame, step)
		}
		if !pnSide.sync.turns(h.now()) && step > before+same {
			t.Fatalf("frame %d speeds up as it lands, from %.2f to %.2f degrees", frame, before, step)
		}
		last = now
	}
	t.Fatal("the button never stops")
}

// A refresh that is over in no time turns the button by half, in full view.
func TestAShortRefreshIsSeen(t *testing.T) {
	h := openHead(t)
	h.click(t, "刷新")
	began := h.now()
	h.tell(Selection{}, 1, true)
	h.tell(Selection{}, 1, false)
	h.glides(t)
	if angle := pnSide.sync.angle(h.now()); math.Round(angle) != pnSyncHalf {
		t.Errorf("it turned by %.1f degrees", angle)
	}
	if took := h.now().Sub(began); took < 650*time.Millisecond || took > 780*time.Millisecond {
		t.Error("it took", took)
	}
}

// A backend that never answers does not leave the button turning.
func TestAClickThatNothingAnswers(t *testing.T) {
	h := openHead(t)
	pnIdleMark = false
	icon := h.icon()
	h.click(t, "刷新")
	h.tell(Selection{}, 1, false) // figures that were on their way before the click
	if h.Advance(time.Second); !pnSide.sync.turns(h.now()) {
		t.Error("figures from before the click stop it")
	}
	h.MoveTo(ui.Point{X: 700, Y: 740})
	settle(t, h.Tester)
	if !bytes.Equal(icon, h.icon()) {
		t.Error("the button does not come to rest")
	}
}

// A refresh that begins as the button comes to its place takes it on from
// there, neither with a jump nor with a halt.
func TestTheButtonSetsOffAgainOnItsWay(t *testing.T) {
	const moment = time.Millisecond
	for _, late := range []time.Duration{0, 100 * time.Millisecond, 200 * time.Millisecond, 350 * time.Millisecond} {
		turn := spin{began: overviewNow}
		turn.land(overviewNow)
		at := turn.lands.Add(late)
		was := turn.angle(at)
		slowed := turn.angle(at.Add(moment)) - was
		turn.start(at)
		now := turn.angle(at)
		if math.Abs(math.Remainder(now-was, pnSyncWhole)) > .01 {
			t.Errorf("%v late it jumps from %.1f to %.1f", late, was, now)
		}
		if step := turn.angle(at.Add(moment)) - now; math.Abs(step-slowed) > .01 {
			t.Errorf("%v late its speed goes from %.3f to %.3f degrees", late, slowed, step)
		}
		turn.land(at)
		if end := turn.angle(turn.lands.Add(pnSyncLand)); math.Abs(math.Remainder(end, pnSyncHalf)) > .01 || end-turn.from < pnSyncHalf {
			t.Errorf("%v late it stops at %.2f after %.2f", late, end, turn.from)
		}
	}
}

// The button takes a click again as soon as it slows down.
func TestAClickAsTheButtonLands(t *testing.T) {
	h := openHead(t)
	h.click(t, "刷新")
	h.tell(Selection{}, 1, true)
	h.tell(Selection{}, 1, false)
	if h.click(t, "刷新"); h.asked != 1 {
		t.Fatal("a click counts while the button turns", h.asked)
	}
	for pnSide.sync.turns(h.now()) {
		h.Frame()
	}
	h.Advance(pnSyncLand / 3)
	before := pnSide.sync.angle(h.now())
	if pnSide.sync.rests(h.now()) {
		t.Fatal("the button is in its place already")
	}
	h.click(t, "刷新")
	if h.asked != 2 || !pnSide.sync.turns(h.now()) {
		t.Fatal("the click is lost as the button lands", h.asked)
	}
	if by := math.Remainder(pnSide.sync.angle(h.now())-before, pnSyncWhole); by <= 0 || by > 30 {
		t.Errorf("it jumps by %.1f degrees", by)
	}
	h.tell(Selection{}, 1, true)
	h.tell(Selection{}, 1, false)
	h.glides(t)
}

// drawIcon draws one icon in a box of the button's size.
func drawIcon(t *testing.T, scale float32, draw func(*ui.Painter, ui.Rect)) *image.RGBA {
	t.Helper()
	tt := ui.NewTester(func() { ui.Box().Style(s.Width(pnBarHeight), s.Height(pnBarHeight)).Draw(draw) }, pnBarHeight, pnBarHeight)
	defer tt.Close()
	tt.SetScale(scale)
	tt.Frame()
	return tt.Image()
}

// Upside down the button looks as upright, so that it can stop there.
func TestTheButtonStopsUpsideDown(t *testing.T) {
	for _, scale := range []float32{1, 1.5, 2} {
		at := func(degrees float64) []byte {
			return drawIcon(t, scale, func(p *ui.Painter, r ui.Rect) { syncIcon(p, r, pnBright, degrees) }).Pix
		}
		upright, turned := at(0), at(pnSyncHalf)
		for i, c := range upright {
			if by := int(c) - int(turned[i]); max(by, -by) > 2 {
				t.Fatalf("at a scale of %v upside down differs by %d", scale, by)
			}
		}
		if bytes.Equal(upright, at(pnSyncHalf/2)) {
			t.Fatal("the icon does not turn")
		}
	}
}

// The arrows of the file point against the turn, so the button mirrors them.
func TestTheArrowsPointWhereTheButtonTurns(t *testing.T) {
	const from = 7 // where the icon stands, on whole pixels
	mirrored := drawIcon(t, 1, func(p *ui.Painter, r ui.Rect) { syncIcon(p, r, pnBright, 0) })
	file := drawIcon(t, 1, func(p *ui.Painter, r ui.Rect) {
		p.Icon(iconFile("ui/sync"), ui.Rect{X: r.X + from, Y: r.Y + from, W: pnSyncIcon, H: pnSyncIcon}, pnBright)
	})
	for y := range pnBarHeight {
		for x := range pnSyncIcon {
			if a, b := mirrored.RGBAAt(from+x, y), file.RGBAAt(from+pnSyncIcon-1-x, y); a != b {
				t.Fatalf("at %d,%d the button is no mirror of the file: %v, %v", x, y, a, b)
			}
		}
	}
	if bytes.Equal(mirrored.Pix, file.Pix) {
		t.Fatal("the arrows point as in the file")
	}
}

func TestTheKeyboardRefreshes(t *testing.T) {
	for name, key := range map[string]ui.Key{"Enter": ui.KeyEnter, "Space": ui.KeySpace} {
		h := openHead(t)
		h.Key(0, ui.KeyTab)
		h.Frame()
		if h.focused() != "刷新" {
			t.Fatal("Tab leads to", h.focused())
		}
		if h.Key(0, key); h.asked != 1 || !pnSide.sync.turns(h.now()) {
			t.Error(name, "does not refresh", h.asked)
		}
		h.tell(Selection{}, 1, true)
		if h.focused() != "刷新" {
			t.Error("the refresh takes the keyboard away", h.focused())
		}
	}
}

func TestTheButtonSaysWhatItDoes(t *testing.T) {
	h := openHead(t)
	says := func(want string) {
		t.Helper()
		if a, ok := h.AccessByRole(ui.RoleButton, "刷新"); !ok || a.Description != want {
			t.Errorf("it says %q, not %q", a.Description, want)
		}
	}
	says("刷新本机用量与额度")
	h.tell(Selection{}, 1, true)
	says("正在刷新…")
	inEnglish.Store(true)
	defer inEnglish.Store(false)
	h.tell(Selection{}, 1, false)
	if a, ok := h.AccessByRole(ui.RoleButton, "Refresh"); !ok || a.Description != "Refresh local usage and quotas" {
		t.Error("it does not speak English", a.Name, a.Description)
	}
}

func TestTheButtonDoesNotTurnWithLessMotion(t *testing.T) {
	h := openHead(t)
	h.SetReduceMotion(true)
	h.Frame()
	icon := h.icon()
	h.click(t, "刷新")
	h.MoveTo(ui.Point{X: 700, Y: 740})
	h.tell(Selection{}, 1, true)
	h.Advance(pnSoftTime)
	bright := h.icon()
	if bytes.Equal(icon, bright) {
		t.Error("the button does not light up")
	}
	for range 10 {
		h.Advance(70 * time.Millisecond)
		if h.FrameRequested() || !bytes.Equal(bright, h.icon()) {
			t.Fatal("the button moves")
		}
	}
	h.tell(Selection{}, 1, false)
	settle(t, h.Tester)
	if !bytes.Equal(icon, h.icon()) {
		t.Error("the button stays lit")
	}
}

// New figures come in under a pointer that rests on the button.
func TestTheButtonUnderThePointerStaysLit(t *testing.T) {
	h := openHead(t)
	dark := h.icon()
	h.MoveTo(h.middle(t, "刷新"))
	h.Advance(300 * time.Millisecond)
	lit := h.icon()
	if bytes.Equal(dark, lit) {
		t.Fatal("the pointer does not light it")
	}
	h.gate.Ask()
	h.tell(Selection{}, 1, false)
	for range 4 {
		if h.Frame(); !bytes.Equal(lit, h.icon()) {
			t.Fatal("the button blinks")
		}
	}
	h.Press(h.middle(t, "刷新"), 0)
	h.Advance(2 * pnPressTime)
	if bytes.Equal(lit, h.icon()) {
		t.Error("the button does not give way to a press")
	}
	h.Release(h.middle(t, "刷新"))
	if h.asked != 1 {
		t.Error("the press is lost")
	}
}

func TestTheLogoHopsWhileTheAppWakes(t *testing.T) {
	stillLogo(t)
	pnIdleMark = true
	view, trouble := ui.NewSignal[*Screen](nil), ui.NewSignal("")
	open := func() *head {
		tt := ui.NewTesterWith(func() { Content(view, trouble, func(Selection) {}, func(string) {}) }, WindowWidth, WindowHeight, ui.TesterOptions{Now: overviewNow})
		t.Cleanup(tt.Close)
		return &head{gatedWindow: &gatedWindow{Tester: tt}}
	}
	h := open()
	if text := strings.Join(h.Texts(), " "); !strings.Contains(text, "正在读取本机用量") {
		t.Fatal("this is not the wait:", text)
	}
	if top := h.highest(t, 2*pnHopEvery); top < pnHopRise-.1 || !h.moves() {
		t.Error("the logo hops up by only", top)
	}
	if n := h.frames(); n > pnIdleRate+2 {
		t.Error("the wait draws more than it has to:", n)
	}
	view.Set(&Screen{Now: overviewNow, From: index.Midnight(overviewNow), Until: overviewNow, Days: overviewDays()})
	h.highest(t, pnHopFade+50*time.Millisecond) // on in the sidebar, and to its rest
	if pnSide.hops.pace != paceIdle || !pnSide.sync.rests(h.now()) {
		t.Error("the page came in with a refresh or a hop", pnSide.hops.pace)
	}

	view.Set(nil)
	h = open()
	h.SetReduceMotion(true)
	h.Frame()
	h.Frame()
	drawn, was := h.Stats().Frames, h.logo()
	h.Advance(time.Second)
	if n := h.Stats().Frames - drawn; n > 1 || !bytes.Equal(was, h.logo()) {
		t.Error("the logo moves with less motion", n)
	}
}

// frames is how many the window draws in a second.
func (h *head) frames() int {
	drawn := h.Stats().Frames
	h.Advance(time.Second)
	return h.Stats().Frames - drawn
}

// moves reports that the picture of the logo changes from frame to frame.
func (h *head) moves() bool {
	was := h.logo()
	h.Advance(100 * time.Millisecond)
	return !bytes.Equal(was, h.logo())
}
