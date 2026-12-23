package pages

import (
	"math"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const (
	pnSideWidth   = 212
	pnNavHeight   = 36
	pnNavIcon     = 17
	pnNavGap      = 12
	pnSideSection = 26
)

// pnSidebar lists the pages, then the subscriptions that filter them, with
// the configuration at its foot.
func pnSidebar(v *Screen, nav func(Selection)) {
	sel := v.at()
	ui.Column().DragWindow().Style(s.Width(pnSideWidth), s.Shrink(0), s.Height(s.Fill), s.Padding(0, 12, 16, 12)).Children(func() {
		pnButtonRoom()
		ui.Row().Style(s.Align(s.Center), s.Height(Band), s.Shrink(0), s.Gap(10), s.Margin(0, 10, 8, 10)).Children(func() {
			pnMark()
			pnBold("Tokenbit", 18, pnInk, true)
		})
		pnNav("overview", navName{Say("总览", "Overview"), sel.Page == ""}, func() {
			nav(Selection{Subscription: sel.Subscription, timeRange: sel.carried("")})
		})
		pnNav("model", navName{Say("模型分析", "Models"), sel.Page == "models"}, func() {
			nav(Selection{Page: "models", Subscription: sel.Subscription, timeRange: sel.carried("models")})
		})
		pnNav("book", navName{Say("周期账本", "Billing cycles"), sel.Page == "economics"}, func() {
			nav(Selection{Page: "economics", Subscription: sel.Subscription})
		})
		pnNav("report", navName{Say("报告", "Report"), sel.Page == "report"}, func() {
			nav(Selection{Page: "report", Week: sel.Week, Subscription: sel.Subscription})
		})
		ui.Box().Style(s.Height(pnSideSection), s.Shrink(0))
		for _, it := range pnSubs(v) {
			pnSubRow(it, sel, nav)
		}
		ui.Spacer()
		pnConfigNav(v, sel, nav)
	})
}

// MarkLight is how bright the squares of the logo are, row by row.
var MarkLight = [...]float32{.25, .45, 1, .25, .7, 1, .7, 1, 1}

// pnMark is the logo: nine squares that light toward the lower right.
func pnMark() {
	const side, pitch = 5.5, 7
	ui.Box().Style(s.Width(2*pitch+side), s.Height(2*pitch+side), s.Shrink(0)).Draw(func(p *ui.Painter, r ui.Rect) {
		for i, a := range MarkLight {
			box := ui.Rect{X: r.X + float32(i%3)*pitch, Y: r.Y + float32(i/3)*pitch, W: side, H: side}
			p.Fill(box, pnMarkInk.Alpha(a), .7)
		}
	})
}

// pnMarkWaking is the logo while there is nothing to show yet: the light runs
// over its squares toward the lower right.
func pnMarkWaking() {
	const side, pitch, every, frames = 5.5, 7, 1600 * time.Millisecond, 30
	ui.Box().Style(s.Width(2*pitch+side), s.Height(2*pitch+side), s.Shrink(0)).Draw(func(p *ui.Painter, r ui.Rect) {
		if !p.ReduceMotion() {
			p.AnimationFrameRate(frames)
		}
		at := float64(p.Now().UnixMilli()%every.Milliseconds()) / float64(every.Milliseconds())
		for i := range MarkLight {
			wave := math.Sin(2 * math.Pi * (at - float64(i%3+i/3)/8))
			box := ui.Rect{X: r.X + float32(i%3)*pitch, Y: r.Y + float32(i/3)*pitch, W: side, H: side}
			p.Fill(box, pnMarkInk.Alpha(float32(.55+.4*wave)), .7)
		}
	})
}

// navName is the name of a sidebar row, brighter while the row is on.
type navName struct {
	text string
	on   bool
}

func (n navName) ink() s.Color {
	if n.on {
		return pnInk
	}
	return pnSub
}

func (n navName) draw() {
	if n.on {
		pnBold(n.text, 14, pnInk, false)
		return
	}
	pnText(n.text, 14, pnSub)
}

// pnConfigNav leads to the configuration page. A small mark tells that there
// are new subscriptions, until the page has shown them.
func pnConfigNav(v *Screen, sel Selection, nav func(Selection)) {
	name := navName{Say("配置", "Settings"), sel.Page == "config"}
	pnNav("settings", name, func() { nav(Selection{Page: "config"}) }, func() {
		if n := len(v.Fresh); n > 0 && !name.on {
			ui.Spacer()
			pnSpot(pnSwitchOn, Say("新发现 ", "Found ")+Amount(int64(n), "份订阅", "plan")+Say("，额度查询还没打开", " without a quota check"))
		}
	})
}

// pnSpot is the small square that points at a row.
func pnSpot(ink s.Color, why string) {
	ui.Box().Style(s.Width(6), s.Height(6), s.Shrink(0), s.Radius(1), s.Background(ink)).Label(why).Tooltip(why)
}

func pnNav(icon string, name navName, tap func(), after ...func()) {
	tint := pnIcon
	if name.on {
		tint = pnInk
	}
	pnNavRow(tap, func() {
		glyph(icon, pnNavIcon, tint)
		name.draw()
		for _, draw := range after {
			draw()
		}
	})
}

func pnNavRow(tap, body func()) {
	pnPressFill(tap, func() {
		ui.Row().Style(s.Width(s.Fill), s.Height(pnNavHeight), s.Padding(0, 10), s.Gap(pnNavGap), s.Align(s.Center), s.Radius(pnRadius), pnHover(pnCard)).Children(body)
	})
}

// pnSubRow filters every page to one subscription; a second click lifts it.
func pnSubRow(it pnSubItem, sel Selection, nav func(Selection)) {
	name := navName{SubscriptionName(it.sub), sel.Subscription == it.sub}
	pnNavRow(func() {
		n := sel
		if n.Page == "config" {
			n = Selection{} // it has nothing to filter
		}
		n.Subscription = it.sub
		if name.on {
			n.Subscription = ""
		}
		nav(n)
	}, func() {
		brandTint(it.sub, pnNavIcon, name.ink())
		name.draw()
		if it.risk {
			ui.Spacer()
			ui.Box().Style(s.Width(6), s.Height(6), s.Radius(1), s.Background(pnWarn)).Label(Say("额度有风险", "Quota at risk")).Tooltip(Say("额度可能提前用完", "The quota may run out early"))
		}
	})
}

type pnSubItem struct {
	sub  string
	risk bool
}

// pnSubs lists the subscriptions that were found, then any other that has a
// reading or is the current filter.
func pnSubs(v *Screen) []pnSubItem {
	at := map[string]int{}
	var out []pnSubItem
	add := func(sub string, risk bool) {
		if sub == "" {
			return
		}
		i, ok := at[sub]
		if !ok {
			i = len(out)
			at[sub] = i
			out = append(out, pnSubItem{sub: sub})
		}
		out[i].risk = out[i].risk || risk
	}
	for _, one := range v.Found {
		add(one.Subscription, false)
	}
	for _, w := range v.Windows {
		add(w.Subscription, w.Risk)
	}
	add(v.Select.Subscription, false)
	return out
}
