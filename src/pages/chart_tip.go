package pages

import (
	"slices"
	"strings"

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

func (t chartTip) over(anchor ui.Element) {
	ui.TooltipBase(anchor, t.text(), func(box ui.Element) {
		box.Style(s.Padding(8, 12), s.Radius(pnRadius), s.Background(pnRaise), s.Gap(3), s.MinWidth(120),
			s.Shadow(s.BoxShadow{Y: 6, Blur: 20, Color: s.RGBA(8, 12, 18, .4)}))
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
	})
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
