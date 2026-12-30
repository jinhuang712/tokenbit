package pages

import (
	"bytes"
	"image"
	"image/color"
	"slices"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/tokenbit/src/index"
)

func TestOverviewClickReturnsFromPlanDetails(t *testing.T) {
	base := func(sel Selection) *Screen {
		return &Screen{
			Select: sel, Found: found("chatgpt", "claude", "google-ai-ultra", "opencode-go"),
			Now: overviewNow, From: index.Midnight(overviewNow), Until: overviewNow, Days: overviewDays(),
		}
	}
	for _, tc := range []struct {
		name  string
		from  Selection
		click string
		want  Selection
	}{
		{"provider returns to all", Selection{Subscription: "google-ai-ultra", Period: "7d"}, "总览", Selection{Period: "7d"}},
		{"provider is cleared", Selection{Subscription: "google-ai-ultra", Period: "7d"}, "清除", Selection{Period: "7d"}},
		{"provider second click clears", Selection{Subscription: "google-ai-ultra", Period: "7d"}, "Google AI Ultra", Selection{Period: "7d"}},
		{"models keeps filter into provider", Selection{Page: "models", Subscription: "google-ai-ultra", Period: periodMonth}, "总览", Selection{Subscription: "google-ai-ultra", Period: periodMonth}},
		{"models active sub click clears filter", Selection{Page: "models", Subscription: "google-ai-ultra", Period: "7d"}, "Google AI Ultra", Selection{Page: "models", Period: "7d"}},
		{"ledger keeps filter into provider", Selection{Page: "economics", Subscription: "claude"}, "总览", Selection{Subscription: "claude"}},
		{"report keeps filter into provider", Selection{Page: "report", Subscription: "claude"}, "总览", Selection{Subscription: "claude"}},
		{"settings opens provider", Selection{Page: "config"}, "Claude", Selection{Subscription: "claude"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := openOverview(t, base(tc.from))
			if err := p.Click(tc.click); err != nil {
				t.Fatal(err)
			}
			if len(p.went) != 1 || p.went[0] != tc.want {
				t.Fatalf("got %+v, want %+v", p.went, tc.want)
			}
		})
	}
}

const sidebarScale = 3 // at which the middle of a letter shows its plain ink

// sidebarRow is what a row of the sidebar looks like.
type sidebarRow struct {
	img *image.RGBA
	box ui.Rect
}

func rowIn(t *testing.T, tt *ui.Tester, name string) sidebarRow {
	t.Helper()
	text, ok := tt.Find(name)
	if !ok {
		t.Fatal("no row of", name, tt.Texts())
	}
	const side = 12 // of the sidebar beside its rows
	return sidebarRow{tt.Image(), ui.Rect{X: side, Y: text.Center().Y - pnNavHeight/2, W: pnSideWidth - 2*side, H: pnNavHeight}}
}

func plain(c s.Color) color.RGBA { return color.RGBA{R: c.R, G: c.G, B: c.B, A: c.A} }

// inks counts the pixels of each color between two places across the row, away
// from its corners.
func (r sidebarRow) inks(from, until float32) map[color.RGBA]int {
	const corner = 4
	out := map[color.RGBA]int{}
	for y := int((r.box.Y + corner) * sidebarScale); y < int((r.box.Y+r.box.H-corner)*sidebarScale); y++ {
		for x := int((r.box.X + from) * sidebarScale); x < int((r.box.X+until)*sidebarScale); x++ {
			out[r.img.RGBAAt(x, y)]++
		}
	}
	return out
}

// planLogo is where the logo of a subscription begins, after its square.
const planLogo = pnNavPad + pnSubBox + pnSubLead

func (r sidebarRow) mark() map[color.RGBA]int { return r.inks(pnNavPad, pnNavPad+pnSubBox) }
func (r sidebarRow) logo() map[color.RGBA]int { return r.inks(planLogo, planLogo+pnNavIcon) }

// name begins after the icon of a page, or the logo of a subscription.
func (r sidebarRow) name() map[color.RGBA]int { return r.inks(planLogo+pnNavIcon, r.box.W-24) }
func (r sidebarRow) end() map[color.RGBA]int  { return r.inks(r.box.W-20, r.box.W-4) }

// lies tells that the row has this ground, with nothing at its left edge.
func (r sidebarRow) lies(on s.Color) bool {
	for ink := range r.inks(0, pnNavPad-1) {
		if !near(ink, plain(on)) {
			return false
		}
	}
	return true
}

// rests tells that the picked row ends in the warning of its quota, or in
// nothing.
func (r sidebarRow) rests(risk bool) bool {
	end := r.end()
	return end[plain(pnSub)] == 0 && (end[plain(pnWarn)] > 0) == risk && (risk || len(end) == 1)
}

// near allows for how a color is rounded when one lies on another.
func near(a, b color.RGBA) bool {
	same := func(a, b uint8) bool { return max(a, b)-min(a, b) <= 1 }
	return same(a.R, b.R) && same(a.G, b.G) && same(a.B, b.B)
}

// forgetFocus keeps the focus of one test out of the others.
func forgetFocus(t *testing.T) {
	pnFocus = focusKeeper{at: -1}
	t.Cleanup(func() { pnFocus = focusKeeper{at: -1} })
}

func openSidebar(t *testing.T, sel Selection) refreshed {
	t.Helper()
	forgetFocus(t)
	w := openPage(t, sidebarScreen(sel))
	w.SetScale(sidebarScale)
	settle(t, w.Tester)
	return w
}

// Exercise the plan filters, including a warning without a named account.
// The account navigation is covered independently in pace_test.go.
func sidebarScreen(sel Selection) *Screen {
	risk := left("antigravity-cli", "google-ai-ultra", "", 300, 8)
	risk.Risk = true
	return &Screen{
		Select: sel, Found: found("chatgpt", "claude", "google-ai-ultra", "opencode-go"),
		Now: overviewNow, From: index.Midnight(overviewNow), Until: overviewNow, Days: overviewDays(),
		Windows: []Allowance{risk},
	}
}

func TestSidebarTellsThePageFromTheFilter(t *testing.T) {
	for _, tc := range []struct {
		sel          Selection
		page, picked string
	}{
		{Selection{}, "总览", ""},
		{Selection{Subscription: "chatgpt"}, "总览", "ChatGPT"},
		{Selection{Subscription: "claude"}, "总览", "Claude"},
		{Selection{Page: "models"}, "模型分析", ""},
		{Selection{Page: "models", Subscription: "chatgpt"}, "模型分析", "ChatGPT"},
		{Selection{Page: "economics", Subscription: "opencode-go"}, "订阅账本", "OpenCode Go"},
		{Selection{Page: "report", Subscription: "google-ai-ultra"}, "报告", "Google AI Ultra"},
	} {
		w := openSidebar(t, tc.sel)
		for _, name := range []string{"总览", "模型分析", "订阅账本", "报告"} {
			row, ink := rowIn(t, w.Tester, name), pnSub
			if name == tc.page {
				ink = pnInk
			}
			if !row.lies(pnBase) || row.name()[plain(ink)] == 0 || (ink == pnSub && row.name()[plain(pnInk)] > 0) {
				t.Errorf("%+v: the page %s does not look as it should", tc.sel, name)
			}
		}
		for _, name := range []string{"ChatGPT", "Claude", "Google AI Ultra", "OpenCode Go"} {
			row := rowIn(t, w.Tester, name)
			ground, ink, logo := pnBase, pnSub, pnClaude
			switch {
			case name == tc.picked:
				ground, ink = pnSelect, pnInk
			case tc.picked != "":
				ink, logo = pnMute, pnClaude.Mix(pnBase, 1-pnSubAside)
			}
			if name != "Claude" {
				logo = ink
			}
			if !row.lies(ground) || row.name()[plain(ink)] == 0 {
				t.Errorf("%+v: the subscription %s does not look as it should", tc.sel, name)
			}
			if !hasNear(row.logo(), plain(logo)) {
				t.Errorf("%+v: the logo of %s has another ink than %v", tc.sel, name, plain(logo))
			}
		}
	}
}

func hasNear(inks map[color.RGBA]int, want color.RGBA) bool {
	for ink := range inks {
		if near(ink, want) {
			return true
		}
	}
	return false
}

func TestQuietRowComesBackUnderThePointer(t *testing.T) {
	w := openSidebar(t, Selection{Subscription: "chatgpt"})
	for name, logo := range map[string]s.Color{"Claude": pnClaude, "OpenCode Go": pnSub} {
		if err := w.Hover(name); err != nil {
			t.Fatal(err)
		}
		row := rowIn(t, w.Tester, name)
		if !row.lies(pnCard) || row.name()[plain(pnSub)] == 0 || row.logo()[plain(logo)] == 0 {
			t.Error(name, "stays quiet under the pointer")
		}
	}
}

// away is where the pointer is on nothing.
var away = ui.Point{X: 600, Y: 5}

// pickedPlans are a plan without a warning and a plan with one.
var pickedPlans = []struct {
	sub, name string
	risk      bool
	tabs      int // until the keyboard is there, after the refresh button and the four pages
}{{"chatgpt", "ChatGPT", false, 6}, {"google-ai-ultra", "Google AI Ultra", true, 8}}

func TestPickedPlanKeepsItsWarningOnHoverAndFocus(t *testing.T) {
	for _, plan := range pickedPlans {
		sel := Selection{Subscription: Subs(plan.sub)}
		w := openSidebar(t, sel)
		row := func() sidebarRow { return rowIn(t, w.Tester, plan.name) }
		if !row().rests(plan.risk) {
			t.Error(plan.name, "is not calm at rest")
		}
		at := row().box.Center()
		w.MoveTo(at)
		w.Frame()
		w.Advance(2 * pnSoftTime)
		if !row().lies(pnRaise) || !row().rests(plan.risk) {
			t.Error(plan.name, "changes its warning under the pointer")
		}

		lit := w.Image()
		w.view.Set(sidebarScreen(sel))
		for range 4 {
			w.Frame()
			if !bytes.Equal(lit.Pix, w.Image().Pix) {
				t.Fatal(plan.name, "blinks as new figures come")
			}
		}
		w.MoveTo(away)
		settle(t, w.Tester)
		if !row().rests(plan.risk) {
			t.Error(plan.name, "is not calm once the pointer left")
		}

		w = openSidebar(t, sel)
		for range plan.tabs + 1 { // past what clears the filter
			w.Key(0, ui.KeyTab)
		}
		w.Advance(2 * pnSoftTime)
		if !row().lies(pnSelect) || !row().rests(plan.risk) {
			t.Error(plan.name, "changes its warning under keyboard focus")
		}
	}
}

// sidebarWindow is the window of the app, where a page marks where it is going
// until its figures arrive.
type sidebarWindow struct {
	*gatedWindow
	t *testing.T
}

func openSidebarWindow(t *testing.T) sidebarWindow {
	t.Helper()
	forgetFocus(t)
	w := sidebarWindow{openWindow(t), t}
	w.SetScale(sidebarScale)
	w.bring(Selection{})
	settle(t, w.Tester)
	return w
}

func (w sidebarWindow) row(name string) sidebarRow { return rowIn(w.t, w.Tester, name) }

func (w sidebarWindow) bring(sel Selection) {
	w.gate.Arrive(sidebarScreen(sel))
	w.Frame() // which lays the new page out
}

// press clicks a row and tells where that leads. The figures are not there yet.
func (w sidebarWindow) press(name string) Selection {
	w.t.Helper()
	before := len(w.went)
	w.ClickAt(w.row(name).box.Center())
	if len(w.went) != before+1 {
		w.t.Fatal("a click on", name, "led to", w.went[before:])
	}
	return w.went[before]
}

// open clicks a row, waits for its figures and for all that moves.
func (w sidebarWindow) open(name string) {
	w.t.Helper()
	sel := w.press(name)
	w.Advance(2 * pnSoftTime)
	w.bring(sel)
	w.Advance(2 * pnSoftTime)
}

func TestPlanRiskStaysAsTheFiguresOfAPlanArrive(t *testing.T) {
	for _, plan := range pickedPlans {
		for how, pick := range map[string]func(sidebarWindow) Selection{
			"a click": func(w sidebarWindow) Selection { return w.press(plan.name) },
			"a click where the keyboard was": func(w sidebarWindow) Selection {
				for range plan.tabs {
					w.Key(0, ui.KeyTab)
				}
				return w.press(plan.name)
			},
			"the keyboard": func(w sidebarWindow) Selection {
				for range plan.tabs {
					w.Key(0, ui.KeyTab)
				}
				w.Key(0, ui.KeyEnter)
				return w.went[len(w.went)-1]
			},
		} {

			w := openSidebarWindow(t)
			sel := pick(w)
			if sel != (Selection{Subscription: Subs(plan.sub)}) {
				t.Fatalf("%s on %s led to %+v", how, plan.name, sel)
			}
			if !w.row(plan.name).rests(plan.risk) {
				t.Errorf("%s changes the warning of %s before the figures arrive", how, plan.name)
			}
			w.bring(sel)
			if !w.row(plan.name).rests(plan.risk) {
				t.Errorf("%s changes the warning of %s after the figures arrive", how, plan.name)
			}
		}
	}
}

func TestPickedPlanTellsOfItsQuota(t *testing.T) {
	defer inEnglish.Store(false)
	for _, said := range []struct {
		english             bool
		warning, risk, lift string
	}{
		{false, "额度预警", "额度可能提前用完", "已按此订阅筛选，再次点击取消"},
		{true, "Quota at risk", "The quota may run out early", "Filtering by this plan; click again to clear"},
	} {
		inEnglish.Store(said.english)
		for _, plan := range pickedPlans {
			tip := said.lift
			if plan.risk {
				tip = said.risk + "\n" + said.lift
			}
			if got := (pnSubItem{sub: plan.sub, risk: plan.risk}).pickedTip(1); got != tip {
				t.Errorf("%s says %q, not %q", plan.name, got, tip)
			}
			w := openSidebar(t, Selection{Subscription: Subs(plan.sub)})
			heard := plan.name
			if plan.risk {
				heard += " " + said.warning
			}
			hears := func(when string) {
				t.Helper()
				if !slices.ContainsFunc(w.AccessAll(), func(a ui.AccessInfo) bool {
					return a.Role == ui.RoleButton && a.Name == heard && a.Description == tip
				}) {
					t.Errorf("a screen reader does not hear %q and %q %s", heard, tip, when)
				}
			}
			hears("at rest")
			if err := w.Hover(plan.name); err != nil {
				t.Fatal(err)
			}
			w.Advance(time.Second)
			hears("under the pointer")
			if !w.HasExactText(tip) {
				t.Errorf("%s does not say %q under the pointer: %q", plan.name, tip, w.Texts())
			}
		}
	}
}

// spans is where the end of the row shows an ink, in pixels.
func (r sidebarRow) spans(c s.Color) image.Rectangle {
	var out image.Rectangle
	for y := int(r.box.Y * sidebarScale); y < int((r.box.Y+r.box.H)*sidebarScale); y++ {
		for x := int((r.box.X + r.box.W - 24) * sidebarScale); x < int((r.box.X+r.box.W)*sidebarScale); x++ {
			if near(r.img.RGBAAt(x, y), plain(c)) {
				out = out.Union(image.Rect(x, y, x+1, y+1))
			}
		}
	}
	return out
}

func TestTheWarningStaysInPlace(t *testing.T) {
	const name = "Google AI Ultra"
	other := rowIn(t, openSidebar(t, Selection{Subscription: "chatgpt"}).Tester, name).spans(pnWarn)
	w := openSidebar(t, Selection{Subscription: "google-ai-ultra"})
	warning := rowIn(t, w.Tester, name).spans(pnWarn)
	if side := pnSpotSide * sidebarScale; warning != other || warning.Dx() != side || warning.Dy() != side {
		t.Errorf("the warning is at %v on the picked row, and at %v on another", warning, other)
	}
	if err := w.Hover(name); err != nil {
		t.Fatal(err)
	}
	w.Advance(2 * pnSoftTime)
	if got := rowIn(t, w.Tester, name).spans(pnWarn); got != warning {
		t.Errorf("warning moved from %v to %v on hover", warning, got)
	}
}

func TestTheLongestNameFitsBesideItsEnd(t *testing.T) {
	const name = "Google AI Ultra"
	forgetFocus(t)
	p := openOverview(t, sidebarScreen(Selection{Subscription: "google-ai-ultra"}))
	settle(t, p.Tester)
	checkTexts(t, name+" at rest", p.Tester, ui.TitleBar{})
	rests, _ := p.Find(name)
	if end := rowIn(t, p.Tester, name).box; rests.X+rests.W >= end.X+end.W-pnNavPad-pnSpotSide {
		t.Error("the name fills the row", rests)
	}
	if err := p.Hover(name); err != nil {
		t.Fatal(err)
	}
	p.Advance(2 * pnSoftTime)
	checkTexts(t, name+" under the pointer", p.Tester, ui.TitleBar{})
	if now, _ := p.Find(name); now != rests {
		t.Error("the name moves under the pointer", rests, now)
	}
}
