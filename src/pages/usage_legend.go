package pages

import (
	"slices"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// The legend belongs to the chart. A tool is not a subscription: focusing
// Codex here must not change the totals or assume which account paid for it.
type usageLegend struct {
	tools []toolUse
	over  *ui.Signal[int]
	only  *ui.Signal[string]
}

func newUsageLegend(days []point) usageLegend {
	sum := point{Others: map[string]int64{}}
	for _, d := range days {
		for k, n := range d.Tools {
			sum.Tools[k] += n
		}
		for client, n := range d.Others {
			sum.Others[client] += n
		}
	}
	return usageLegend{tools: sum.uses(), over: ui.NewSignal(-1), only: pnReader.tool}
}

const (
	legendHint      = 12
	legendKeyHeight = 24
	legendPad       = 6
	legendMark      = 8
	legendLogo      = 14
)

func (l usageLegend) draw(v *Screen) {
	if v.Line.litFrom > 0 {
		pnText(Say("近 24 小时", "Last 24h"), legendHint, pnMute).Style(s.NoWrap(true)).Tooltip(Say("昨日的用量淡显，合计从今天零点开始", "Yesterday is dimmed. Totals start at midnight today."))
	}
	if v.Select.Subscription.One() != "" {
		return
	}
	ui.Row().FocusGroup(ui.Horizontal).Style(s.Align(s.Center), s.Gap(4), s.Shrink(1), s.MinWidth(0)).Children(func() {
		for i, tool := range l.tools {
			if tool.total > 0 {
				l.key(i, tool, v.plotName())
			}
		}
	})
}

func (l usageLegend) key(i int, tool toolUse, period string) {
	name := tool.name + "  " + period + " " + pnTotal(tool.total)
	active := func() bool { return l.only.Get() == tool.logo }
	tap := func() {
		pnReader.isolate(l.only, tool.logo)
	}
	key := pnTap(ui.Row().Label(name), tap).Selected(active)
	key.OnHover(func(in bool) {
		if in {
			l.over.Set(i)
		} else if l.over.Peek() == i {
			l.over.Set(-1)
		}
	}).Tooltip(func() string {
		if active() {
			return name + "\n" + Say("再次点击显示全部工具", "Click again to show all tools")
		}
		return name + "\n" + Say("仅在图中查看此工具", "Show only this tool in the chart")
	})
	key.Style(s.Height(legendKeyHeight), s.Padding(0, legendPad), s.Gap(legendPad), s.Align(s.Center), s.Radius(pnRadius), pnTouch(pnCard), l.look(i)).Children(func() {
		ui.Box().Style(s.Width(legendMark), s.Height(legendMark), s.Radius(1), s.Background(tool.tone))
		brandTint(tool.logo, legendLogo, pnSub)
	})
}

func (l usageLegend) look(i int) s.Attr {
	return s.Dynamic(func() s.Attr {
		if l.only.Get() == l.tools[i].logo {
			return s.Background(pnRaise)
		}
		if l.only.Get() != "" && l.over.Get() != i {
			return s.Opacity(.6)
		}
		return s.Opacity(1)
	})
}

func (l usageLegend) plot(days []point, height float32) dailyPlot {
	tones, parts := toolBands(days)
	only := l.only.Get()
	at := slices.IndexFunc(l.tools, func(t toolUse) bool { return only != "" && t.logo == only && t.total > 0 })
	if at >= 0 {
		selected := isolateUsage(days, parts, at, only)
		days, tones = selected, tones[at:at+1]
	} else if over := l.over.Get(); over >= 0 {
		for i := range tones {
			if i != over {
				tones[i] = pnUnpicked
			}
		}
	}
	return dailyPlot{days: days, height: height, ink: pnLine, tones: tones,
		split: func(i int) []int64 { return parts[i] },
	}
}

// parts belongs to the plot. Leave the original readings untouched.
func isolateUsage(days []point, parts [][]int64, at int, only string) []point {
	selected := make([]point, len(days))
	for i, d := range days {
		selected[i].At = d.At
		n := parts[i][at]
		selected[i].Total = n
		if at < toolKinds {
			selected[i].Tools[at] = n
		} else {
			selected[i].Others = map[string]int64{only: n}
		}
		parts[i] = []int64{n}
	}
	return selected
}
