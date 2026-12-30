package pages

import (
	"slices"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/tokenbit/src/index"
)

// ledgerFocus is the plan that the chart brings forward: the one under the
// pointer for as long as it is there, and the one that was clicked until the
// next click on it. The rows stay as they are, and so does the filter of the
// sidebar.
type ledgerFocus struct {
	subs []string // that there are
	over *ui.Signal[string]
	only *ui.Signal[string]
}

func newLedgerFocus(entries []index.LedgerEntry) ledgerFocus {
	f := ledgerFocus{over: ui.NewSignal(""), only: pnReader.tool}
	for _, e := range entries {
		f.subs = append(f.subs, e.Subscription)
	}
	return f
}

// alone is the plan that was clicked, unless it is no longer here.
func (f ledgerFocus) alone() string {
	if only := f.only.Get(); slices.Contains(f.subs, only) {
		return only
	}
	return ""
}

// about says what the chart shows, and how to have all of it back.
func (f ledgerFocus) about() string {
	if only := f.alone(); only != "" {
		return Say("仅 ", "Only ") + SubscriptionName(only) + Say(" · 再次点按显示全部", " · click again for all")
	}
	return Say("各订阅的使用比例", "share of each plan")
}

func ledgerTapHint() string {
	return Say("点按仅在图中查看，再次点按恢复；不改变侧栏筛选", "Click to chart only this plan, again for all; the sidebar filter stays")
}

// bind has an element bring its plan forward.
func (f ledgerFocus) bind(el ui.Element, sub string) ui.Element {
	return pnTap(el, func() {
		pnReader.isolate(f.only, sub)
	}).Checked(func() bool { return f.alone() == sub }).OnHover(func(in bool) {
		if in {
			f.over.Set(sub)
		} else if f.over.Peek() == sub {
			f.over.Set("")
		}
	})
}

// legend names the lines. Each name does what the row of its plan does.
func (f ledgerFocus) legend(lines []dayLine) {
	ui.Row().FocusGroup(ui.Horizontal).Style(s.Align(s.Center), s.Gap(4), s.Shrink(0)).Children(func() {
		for _, l := range lines {
			key := f.bind(ui.Row().Label(SubscriptionName(l.name)), l.name).Tooltip(SubscriptionName(l.name) + "\n" + ledgerTapHint())
			key.Style(s.Height(legendKeyHeight), s.Padding(0, legendPad), s.Gap(legendPad), s.Align(s.Center), s.Radius(pnRadius), f.ground(l.name)).Children(func() {
				ui.Box().Style(s.Width(legendMark), s.Height(legendMark), s.Radius(1), s.Background(l.tone))
				brandTint(l.name, legendLogo, pnSub)
			})
		}
	})
}

// ground is that of a row or a key, which a click can leave on.
func (f ledgerFocus) ground(sub string) s.Attr {
	return s.Dynamic(func() s.Attr {
		if f.alone() == sub {
			return s.Of(s.Background(pnCard), pnHover(pnSelect), s.Pressed(s.Background(pnRaise)))
		}
		return pnTouch(pnCard)
	})
}

// mark is the line beside a row that is on, as pnPickedRow has it.
func (f ledgerFocus) mark(sub string) {
	ui.Box().IgnoreInput(true).Style(s.Position(s.Absolute), s.Left(pnPickLeft), s.Top((pnLedgerRow-pnPickTall)/2), s.Width(pnPickWide), s.Height(pnPickTall), s.Radius(pnPickWide/2), s.Dynamic(func() s.Attr {
		if f.alone() == sub {
			return s.Background(pnAccent)
		}
		return s.Background(s.Transparent)
	}))
}

// bringForward puts a line on top, and quiets the others. Without that line they
// stay as they are.
func bringForward(lines []dayLine, sub string) []dayLine {
	at := slices.IndexFunc(lines, func(l dayLine) bool { return l.name == sub })
	if at < 0 {
		return lines
	}
	top := lines[at]
	out := slices.Delete(slices.Clone(lines), at, at+1)
	for i := range out {
		out[i].tone = pnUnpickedLine
	}
	return append(out, top)
}
