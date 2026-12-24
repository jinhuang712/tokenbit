// Package pages draws what the window and the panel of the menu bar show. It
// never opens a file: a Screen holds all that a page needs.
package pages

import (
	"fmt"
	"strings"
	"sync"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// The palette is a quiet indigo ground with one color for each tool. Contrast
// between surfaces is deliberately low; hierarchy comes from type size and
// weight, and risk always pairs text with pnWarn.
var (
	pnBase         = s.Hex("#1f2632")
	pnTrack        = s.Hex("#1a202b") // under the time bar and the switches
	pnCard         = s.Hex("#242c39")
	pnRaise        = s.Hex("#2c3647")
	pnRule         = s.Hex("#2c3647")
	pnInk          = s.Hex("#cdd2d9")
	pnSub          = s.Hex("#9da5b1")
	pnMute         = s.Hex("#8891a0")
	pnOld          = s.Hex("#667080") // readings that are out of date
	pnAccent       = s.Hex("#93a4ba")
	pnBright       = s.Hex("#dfe4ea")
	pnOff          = s.Hex("#2a3240") // blocks that are not lit
	pnUnpicked     = s.Hex("#364153") // blocks beside those of the picked model
	pnUnpickedLine = s.Hex("#465163")
	pnQuotaInk     = s.Hex("#93a4ba")
	pnLine         = s.Hex("#b7c0cc")
	pnIcon         = s.Hex("#74849a")
	pnIconLit      = s.Hex("#8fa0b6")
	pnArrow        = s.Hex("#6b788b")
	pnClock        = s.Hex("#7d8da4")
	pnMarkInk      = s.Hex("#b0bdcd")
	pnClaude       = s.Hex("#d97757") // the logo's own orange
	pnWarn         = s.Hex("#cfa77c")
	pnTools        = [toolKinds]s.Color{s.Hex("#a06f5b"), s.Hex("#a5c4b3"), s.Hex("#6a80b0"), s.Hex("#cfc19c")}
	pnHeat         = [...]s.Color{s.Hex("#343f4e"), s.Hex("#475567"), s.Hex("#607086"), s.Hex("#8393a8"), s.Hex("#b5c2d1")}
)

const (
	pnRadius = 3.2 // corners stay small
	pnDigits = "tnum"
)

func pnInit() {
	ui.Current().SetTooltipStyle(s.Of(s.Background(pnRaise), s.TextColor(pnInk), s.Radius(pnRadius), s.FontFeatures(pnDigits)))
}

// panel renders the full window body for one screen snapshot.
// pnTheme colors what the toolkit draws itself, whatever the appearance of the
// desktop: scroll bars, the ring around the focus and selected text.
var pnTheme = sync.OnceValue(func() *ui.Theme {
	t := ui.DarkTheme()
	t.Background, t.Text = pnBase, pnInk
	t.Scrollbar, t.Focus, t.Selection = pnBright.Alpha(.14), pnMarkInk.Alpha(.7), pnMarkInk.Alpha(.3)
	t.FocusRingWidth = 1.5
	return t
})

func panel(v *Screen, selectView func(Selection), mute func(string)) {
	pnInit()
	pnScroll.page = v.Select
	pnMoves.turn(v.Select.moving())
	pnStanding.next(ui.Themed(pnTheme())).Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() { pnShell(v, selectView, mute) })
}

// pnStanding is the page in the window.
var pnStanding standing

// standing is what new figures make anew every few seconds, under a pointer
// that may rest.
type standing struct{ now ui.Element }

// next has the page that stands let go of the pointer. The tip that shows then
// goes at once, and comes back on the next page. Otherwise MyGo closes it a turn
// later, when it is the one of the next page already (egoist/mygo#4291).
func (p *standing) next(page ui.Element) ui.Element {
	if p.now.Valid() {
		day := heatDay.Peek() // the pointer stays where it is
		p.now.IgnoreInput(true)
		heatDay.Set(day)
	}
	p.now = page
	return page
}

// moving names the page for its motion. Another time or another cycle is the
// same page with other figures.
func (sel Selection) moving() string {
	switch sel.Page {
	case "", "overview":
		return "overview/" + sel.Subscription
	case "models":
		return "models/" + sel.View
	}
	return sel.Page
}

func pnShell(v *Screen, selectView func(Selection), mute func(string)) {
	pnFocus.next = 0
	ui.Row().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(pnBase)).Children(func() {
		pnSidebar(v, selectView)
		switch v.Select.Page {
		case "models":
			pnModelPage(v, selectView)
		case "economics":
			pnLedgerPage(v, selectView)
		case "report":
			pnReport(v, selectView)
		case "config":
			pnConfig(v)
		default:
			pnOverview(v, selectView, mute)
		}
	})
}

// pnIsOverview reports the page that every unknown name falls back to.
func pnIsOverview(page string) bool {
	switch page {
	case "models", "economics", "report", "config":
		return false
	}
	return true
}

// ---- activation (the only place click binding is used) ----

// pnTap has an element answer a click, the Tab, Enter and Space keys, and a
// screen reader.
func pnTap(el ui.Element, tap func()) ui.Element {
	return pnFocus.keep(el.Role(ui.RoleButton).OnClick(tap).Focusable())
}

func pnPress(tap func(), body func()) {
	pnTap(ui.Column().Style(s.Radius(pnRadius)), tap).Children(body)
}

func pnPressFill(tap func(), body func()) {
	pnTap(ui.Column().Style(s.Width(s.Fill), s.Radius(pnRadius)), tap).Children(body)
}

// ---- shared pieces ----

func pnText(v string, size float32, c s.Color) ui.Element {
	return ui.Text(v).Style(s.FontSize(size), s.TextColor(c))
}

func pnBold(v string, size float32, c s.Color, semi bool) ui.Element {
	weight := s.Medium
	if semi {
		weight = s.Semibold
	}
	return ui.Text(v).Style(s.FontSize(size), s.TextColor(c), s.FontWeight(weight))
}

func pnLink(label string, tap func()) {
	pnPress(tap, func() {
		ui.Row().Style(s.Height(24), s.Align(s.Center)).Children(func() { pnText(label, 12, pnAccent) })
	})
}

func pnSegment(items []named, cur string, pick func(string)) {
	pnIconSegment(items, nil, cur, pick)
}

// pnIconSegment is a switch whose items also have an icon each.
func pnIconSegment(items []named, icons []string, cur string, pick func(string)) {
	ui.Row().Style(s.Height(pnBarHeight), s.Shrink(0), s.Padding(0, 2), s.Gap(2), s.Radius(pnRadius), s.Background(pnTrack), s.Align(s.Center)).Children(func() {
		for i, it := range items {
			look, tap := segmentLook{"", pnMute, pnIcon}, func() { pick(it.key) }
			if it.key == cur {
				look, tap = segmentLook{"of " + items[0].key + items[0].name.zh, pnInk, pnInk}, func() {}
			}
			icon := ""
			if len(icons) > 0 {
				icon = icons[i]
			}
			pnTap(ui.Column().Style(s.Radius(pnRadius), s.ZIndex(look.above())), tap).Children(func() { look.draw(icon, it.name.String()) })
		}
	})
}

type segmentLook struct {
	pill      string // names the ground of the one that is on
	ink, tint s.Color
}

// above keeps the other names in view while the ground slides past them.
func (l segmentLook) above() int {
	if l.pill == "" {
		return 1
	}
	return 0
}

func (l segmentLook) draw(icon, label string) {
	ui.ZStack().Children(func() {
		if l.pill != "" {
			ui.Box().Style(s.Width(s.Fill), s.Height(24), s.Radius(2.4), s.Background(pnRaise), pnMoves.pill(l.pill))
		}
		ui.Row().Style(s.Height(24), s.Padding(0, 12), s.Gap(6), s.Align(s.Center)).Children(func() {
			if icon != "" {
				glyph(icon, 15, l.tint)
			}
			pnText(label, 13, l.ink).Style(s.NoWrap(true))
		})
	})
}

func pnClientName(id string) string {
	switch id {
	case "codex":
		return "Codex"
	case "claude-desktop":
		return "Claude Desktop"
	case "claude":
		return "Claude"
	case "opencode":
		return "OpenCode"
	case "gemini":
		return "Gemini"
	case "antigravity":
		return "Antigravity"
	case "antigravity-cli":
		return "Antigravity CLI"
	case "":
		return Say("未知工具", "Unknown tool")
	}
	return id
}

// ---- formatting ----

func pnComma(n int64) string {
	neg := n < 0
	if neg {
		n = -n
	}
	v := fmt.Sprint(n)
	for i := len(v) - 3; i > 0; i -= 3 {
		v = v[:i] + "," + v[i:]
	}
	if neg {
		v = "-" + v
	}
	return v
}

func pnCompact(n int64) string {
	a := n
	if a < 0 {
		a = -a
	}
	switch {
	case a >= 1e9:
		return pnDec(float64(n)/1e9) + "B"
	case a >= 1e6:
		return pnDec(float64(n)/1e6) + "M"
	case a >= 1e4:
		return pnDec(float64(n)/1e3) + "K"
	}
	return pnComma(n)
}

func pnDec(f float64) string {
	return strings.TrimSuffix(fmt.Sprintf("%.1f", f), ".0")
}

func pnUSD(p *float64) string {
	switch {
	case p == nil:
		return "—"
	case *p > 0 && *p < 0.01:
		return "<$0.01"
	}
	return fmt.Sprintf("$%.2f", *p)
}

func pnFrac(p *float64) string {
	if p == nil {
		return "—"
	}
	return fmt.Sprintf("%.1f%%", *p*100)
}

func pnCut(v string, n int) string {
	r := []rune(v)
	if len(r) <= n {
		return v
	}
	return string(r[:n-1]) + "…"
}

func pnTop(ps []point) (top int64, at int) {
	at = -1
	for i, p := range ps {
		if p.Total > top {
			top, at = p.Total, i
		}
	}
	return
}

func pnNow(v *Screen) time.Time {
	if !v.Now.IsZero() {
		return v.Now
	}
	if !v.Checked.IsZero() {
		return v.Checked
	}
	return time.Now()
}

func pnSameDay(a, b time.Time) bool {
	a, b = a.Local(), b.Local()
	return a.Year() == b.Year() && a.YearDay() == b.YearDay()
}

// pnStamp shows time only for today, otherwise month/day and time.
func pnStamp(t, now time.Time) string {
	if t.IsZero() {
		return "—"
	}
	if pnSameDay(t, now) {
		return t.Local().Format("15:04")
	}
	return t.Local().Format(minuteLayout())
}

// pnWeekday names a day of the week: with one letter above a calendar, and in
// full on its own.
func pnWeekday(t time.Time) string { return weekdays[t.Local().Weekday()].String() }

func pnWeekdayName(t time.Time) string {
	return Say("周"+weekdays[t.Local().Weekday()].zh, t.Local().Format("Mon"))
}

var weekdays = [...]words{{"日", "S"}, {"一", "M"}, {"二", "T"}, {"三", "W"}, {"四", "T"}, {"五", "F"}, {"六", "S"}}

// SubscriptionName is the name of a subscription for people.
func SubscriptionName(id string) string {
	if id == "multiple" {
		return Say("多个订阅", "Several plans")
	}
	switch id {
	case "chatgpt":
		return "ChatGPT"
	case "claude":
		return "Claude"
	case "google-ai-ultra":
		return "Google AI Ultra"
	case "opencode-go":
		return "OpenCode Go"
	case "unknown":
		return Say("未归属", "Unassigned")
	}
	return pnCut(id, 16)
}
