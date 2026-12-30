package pages

import (
	"fmt"
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// modelPage is what the reader has picked and opened, kept across refreshes.
type modelPage struct {
	picked *ui.Signal[[]string] // in the order of the clicks
	beside *ui.Signal[bool]     // two that are picked stand side by side
	alone  *ui.Signal[legendEntry]
	lit    *ui.Signal[legendEntry] // under the pointer
	open   *ui.Signal[bool]
	usage  *ui.Signal[modelOrder]
	speed  *ui.Signal[modelOrder]
	follow string // the row that the keyboard goes along with to its new place
}

var pnModelState = &modelPage{
	picked: ui.NewSignalFunc[[]string](nil, slices.Equal), beside: ui.NewSignal(false), open: ui.NewSignal(false),
	alone: ui.NewSignal(legendEntry{}), lit: ui.NewSignal(legendEntry{}),
	usage: ui.NewSignal(modelOrder{}), speed: ui.NewSignal(modelOrder{}),
}

// legendEntry is a colour of a chart, known by its first model.
type legendEntry struct{ view, model string }

// modelChoice is what is picked, as far as the page has it.
type modelChoice struct {
	rows   []string     // of the table
	beside bool         // two of them are to stand side by side
	lit    []modelShade // what stands out in the chart, nothing for all of it
	notes  []string     // on what is picked and not drawn
}

func (c modelChoice) compares() bool { return c.beside && len(c.rows) == 2 }

func (c modelChoice) some() bool { return len(c.rows)+len(c.lit)+len(c.notes) > 0 }

// choose is a click on a row. It picks one model more, or lets go of it. What
// was picked and the range does not have is let go of as well.
func (p *modelPage) choose(c modelChoice, model string) {
	p.follow = model
	rows := slices.DeleteFunc(slices.Clone(c.rows), func(row string) bool { return row == model })
	if len(rows) == len(c.rows) {
		rows = append(rows, model)
	}
	p.pick(rows...)
}

// pick has these models picked and no others.
func (p *modelPage) pick(models ...string) {
	p.picked.Set(models)
	p.beside.Set(false)
	p.alone.Set(legendEntry{})
	p.lit.Set(legendEntry{})
}

// all brings every model back.
func (p *modelPage) all() { p.pick() }

// isolate is a click on a colour of the legend. A model with a row is picked
// there as well, and the others have only the chart to show it.
func (p *modelPage) isolate(entry legendEntry, row string) {
	if row != "" {
		p.pick(row)
		return
	}
	p.all()
	p.alone.Set(entry)
}

// ---- the line between the chart and the table ----

const (
	pnModelNote  = 22 // as much with a note as without, so that no pick moves the rows
	pnActionSide = 8
)

// pnNoNote is the room between the chart and the table with nothing to say. It
// keeps the places of the actions in the order of the keyboard.
func pnNoNote() {
	pnSpace(pnModelNote)
	pnFocus.skip()
	pnFocus.skip()
}

// pnModelNoteLine says what is picked or missing in the chart, and leads to a
// comparison and back. Both of its actions keep their place in the order of the
// keyboard.
func pnModelNoteLine(page *modelPage, c modelChoice, note string) {
	if note == "" && !c.some() {
		pnNoNote()
		return
	}
	ui.Row().Style(s.Width(s.Fill), s.Height(pnModelNote), s.Shrink(0), s.Align(s.Center), s.Gap(4)).Children(func() {
		pnText(note, 12, pnMute).Style(pnFit, s.FontFeatures(pnDigits)).TooltipTruncated()
		ui.Spacer()
		ui.Row().Style(s.Gap(4), s.Shrink(0), s.Margin(0, -pnActionSide, 0, 0)).Children(func() { pnModelActions(page, c) })
	})
}

// litNote says how many models stand out in a chart.
func litNote(lit, gray int) string {
	return Say("图中突出 ", "") + Amount(int64(lit), "个模型", "model") + fmt.Sprintf(Say("，其余 %d 个为灰色", " in color, the other %d in gray"), gray)
}

func joinNotes(notes []string) string { return strings.Join(notes, Say("；", "; ")) }

func pnModelActions(page *modelPage, c modelChoice) {
	switch {
	case c.compares():
		pnModelAction("close", Say("结束对比", "End comparison"), func() { page.beside.Set(false) })
	case len(c.rows) == 2:
		pnModelAction("split", Say("对比这两个", "Compare these two"), func() { page.beside.Set(true) })
	default:
		pnFocus.skip()
	}
	var back ui.Element
	all := func() {
		if back.FocusVisible() {
			pnFocus.pass() // the way back goes with what it ends
		}
		page.all()
	}
	if c.some() {
		back = pnModelAction("", Say("显示全部", "Show all"), all)
	} else {
		pnFocus.skip()
	}
}

func pnModelAction(icon, label string, tap func()) ui.Element {
	button := ui.Row().Group().Style(s.Height(pnModelNote), s.Padding(0, pnActionSide), s.Gap(5), s.Shrink(0), s.Align(s.Center), s.Radius(pnRadius)).Label(label)
	return pnTap(button, tap).Style(pnTouch(pnCard)).Children(func() {
		if icon != "" {
			glyph(icon, 13, pnIcon)
		}
		pnText(label, 12, pnAccent).Style(s.NoWrap(true), pnTouchInk(pnAccent, pnMarkInk, pnBright))
	})
}
