package pages

import (
	"slices"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// chartTip is the small table by the pointer on a chart. It tells a colour
// apart by name, and holds the exact figures that a drawing rounds away.
type chartTip struct {
	head, sum string
	columns   [2]string // names of the two figures of each row, instead of a sum
	width     float32   // of the last column, when its figures have to line up
	rows      []tipRow
	more      string // stands for the rows that were left out
}

type tipRow struct {
	tone        s.Color
	name, value string
	aside       string // a second figure, quieter
}

// text is the tip in words, for a reader that does not see it.
func (t chartTip) text() string {
	lines := []string{joinWords(t.head, t.columns[0], t.columns[1], t.sum)}
	for _, r := range t.rows {
		lines = append(lines, joinWords(r.name, r.aside, r.value))
	}
	if t.more != "" {
		lines = append(lines, t.more)
	}
	return strings.Join(lines, "\n")
}

func joinWords(words ...string) string {
	return strings.Join(slices.DeleteFunc(words, func(s string) bool { return s == "" }), "  ")
}

// Keep the focused and pinned readings by time, not column number. When
// today's chart rolls forward, a column can belong to a different hour.
type chartReader struct {
	tool   *ui.Signal[string]
	window *ui.Context
	scope  Selection
	focus  *ui.Signal[time.Time]
	pinned time.Time
	open   *ui.Signal[bool]
}

var pnReader chartReader

func (r *chartReader) show(scope Selection) {
	if c := ui.Current(); r.window != c || r.scope != scope {
		*r = chartReader{window: c, scope: scope, tool: ui.NewSignal(""), focus: ui.NewSignal(time.Time{})}
	}
}

// isolate closes a pinned reading before its series can disappear.
func (r *chartReader) isolate(filter *ui.Signal[string], name string) {
	if r.open != nil {
		r.open.Set(false)
	}
	if filter.Peek() == name {
		name = ""
	}
	filter.Set(name)
}

func (r *chartReader) pin(at time.Time) *ui.Signal[bool] {
	if r.pinned.Equal(at) && r.open != nil {
		return r.open
	}
	return ui.NewSignal(false)
}

const chartHintSize = 11

// Each chart is one Tab stop. Arrows move the focus between its readings.
// A pinned reading stays beside its date while the pointer moves away.
func (t chartTip) inspect(anchor ui.Element, at time.Time, place ui.Placement) {
	pin := pnReader.pin(at)
	toggle := func() {
		if pnReader.open != nil && pnReader.open != pin {
			pnReader.open.Set(false)
		}
		pnReader.pinned, pnReader.open = at, pin
		pin.Set(!pin.Peek())
	}
	anchor.FocusBind(pnReader.focus, at).Label(Say("查看 ", "Inspect ")+t.head).OnShortcut(0, ui.KeySpace, toggle).
		OnPointer(func(ev ui.PointerEvent) {
			if ev.Button == 1 && ev.Kind == ui.PointerRelease {
				toggle()
			}
		})
	ui.TooltipBase(anchor, t.text(), func(box ui.Element) {
		t.draw(box)
		pnText(Say("空格或右键固定", "Space or right-click to pin"), chartHintSize, pnMute)
	})
	ui.PopoverBase(anchor, pin, func(box ui.Element) {
		t.draw(box)
		pnText(Say("Esc 收起", "Esc to close"), chartHintSize, pnMute)
	}, place)
}

func (t chartTip) draw(box ui.Element) {
	box.Style(pnTipGround, s.Shadow(pnTipShade), s.Padding(8, 12), s.Gap(3), s.MinWidth(120))
	if t.columns[1] == "" {
		t.line(func() { pnText(t.head, 12, pnMute) }, "", t.sum)
	} else {
		t.line(func() { pnText(t.head, 12, pnMute) }, t.columns[0], t.columns[1])
	}
	for _, r := range t.rows {
		t.line(func() {
			ui.Box().Style(s.Width(8), s.Height(8), s.Radius(1), s.Background(r.tone))
			pnText(r.name, 12, pnSub).Style(s.NoWrap(true))
		}, r.aside, r.value)
	}
	if t.more != "" {
		t.line(func() { pnText(t.more, 12, pnMute) }, "", "")
	}
}

func (t chartTip) line(name func(), aside, value string) {
	ui.Row().Style(s.Width(s.Fill), s.Height(19), s.Align(s.Center), s.Gap(8)).Children(func() {
		name()
		if value == "" {
			return
		}
		ui.Spacer()
		pnSpaceAside(10)
		if aside != "" {
			pnDigitsText(aside, 12, pnMute, s.Regular)
		}
		ui.Row().Style(s.MinWidth(t.width), s.Justify(s.End)).Children(func() { pnDigitsText(value, 12, pnInk, s.Medium) })
	})
}

// Enter follows the same path as clicking a day, including the way back.
func chartEnter(strip ui.Element, brush *dayBrush, day int) {
	if brush == nil || !brush.clicks(day) {
		return
	}
	strip.OnShortcut(0, ui.KeyEnter, func() {
		if !brush.press && !pnTime.turning() {
			brush.follow(stretch{day, day + 1})
		}
	})
}

func (t chartTip) over(anchor ui.Element) { ui.TooltipBase(anchor, t.text(), t.draw) }
