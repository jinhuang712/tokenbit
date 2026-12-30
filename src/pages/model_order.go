package pages

import (
	"cmp"
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/tokenbit/src/index"
)

// The order of a table of models, by any of its columns.

const (
	byModel     = "model" // the column of the names
	pnSortMark  = 11
	pnHeadBleed = 6
	pnHeadPart  = 12 // from the name of the first column to how much is drawn
	pnHeadFont  = 12 // common to the sortable names and the plotted count
)

// modelOrder is the column that rows go by, and which way. The zero value is
// the order that they come in.
type modelOrder struct {
	column string
	up     bool // the smallest first, or the names from A
}

// compare puts a model without the figure last, whichever way the others go.
func (o modelOrder) compare(a, b *float64) int {
	switch {
	case a == nil && b == nil:
		return 0
	case a == nil:
		return 1
	case b == nil:
		return -1
	case o.up:
		return cmp.Compare(*a, *b)
	}
	return cmp.Compare(*b, *a)
}

func (o modelOrder) compareNames(a, b string) int {
	if o.up {
		return strings.Compare(a, b)
	}
	return strings.Compare(b, a)
}

// by compares two rows, or is nil for a column that the table does not have.
func (t modelTable) by(o modelOrder) func(a, b index.ModelRow) int {
	if o.column == byModel {
		return func(a, b index.ModelRow) int { return o.compareNames(a.Model, b.Model) }
	}
	i := slices.IndexFunc(t.columns, func(c modelColumn) bool { return c.key == o.column })
	if i < 0 {
		return nil
	}
	return func(a, b index.ModelRow) int { return o.compare(t.columns[i].value(a), t.columns[i].value(b)) }
}

// sorted has the rows in the picked order. Those that are equal stay as they
// come.
func (t modelTable) sorted() []index.ModelRow {
	by := t.by(t.order)
	if by == nil {
		return t.rows
	}
	rows := slices.Clone(t.rows)
	slices.SortStableFunc(rows, by)
	return rows
}

// goes is the order that the rows are in, also when nobody picked it.
func (t modelTable) goes() modelOrder {
	if t.by(t.order) != nil {
		return t.order
	}
	return t.comes
}

// next is the order after a click on a column: the largest first, then the
// smallest, then as the rows come.
func (t modelTable) next(column string) modelOrder {
	first := modelOrder{column: column, up: column == byModel}
	turned := modelOrder{column: column, up: !first.up}
	switch t.goes() {
	case first:
		return turned
	case turned:
		return modelOrder{}
	}
	return first
}

// orderText says how the rows go by a column, and what a click does.
func (t modelTable) orderText(column string) string {
	now, next := t.goes(), t.next(column)
	does := Say("点按恢复默认顺序", "Click for the default order")
	if next.column == column {
		does = Say("点按改为", "Click for ") + next.way()
	}
	if now.column != column {
		return does
	}
	return Say("当前", "Now ") + now.way() + "\n" + does
}

func (o modelOrder) way() string {
	switch {
	case o.column == byModel && o.up:
		return Say("按名称 A 到 Z", "names from A to Z")
	case o.column == byModel:
		return Say("按名称 Z 到 A", "names from Z to A")
	case o.up:
		return Say("从小到大", "smallest first")
	}
	return Say("从大到小", "largest first")
}

func (o modelOrder) direction() ui.SortDirection {
	switch {
	case o.column == "":
		return ui.SortNone
	case o.up:
		return ui.SortAscending
	}
	return ui.SortDescending
}

// head names the columns. The arrow of the one that the rows go by stands
// inside, so that the names stay over the ends of their figures.
func (t modelTable) head() {
	cells := make([]func(), len(t.columns))
	for i, c := range t.columns {
		cells[i] = func() { t.columnHead(c.key, c.name.String()) }
	}
	pnModelLine(20, func() {
		t.columnHead(byModel, Say("模型", "Model"))
		if t.part != "" {
			pnSpaceAside(pnHeadPart)
			pnText(t.part, pnHeadFont, pnMute).Style(pnFit, s.FontFeatures(pnDigits)).TooltipTruncated()
		}
	}, cells...)
}

func (t modelTable) columnHead(column, name string) {
	if t.reorder == nil {
		pnText(name, pnHeadFont, pnMute)
		return
	}
	now, ink := t.goes(), pnMute
	if now.column != column {
		now = modelOrder{}
	} else {
		ink = pnInk
	}
	head := ui.Row().Group().Style(s.Height(20), s.Gap(3), s.Align(s.Center), s.Radius(pnRadius), s.Margin(0, -pnHeadBleed), s.Padding(0, pnHeadBleed))
	pnTap(head, func() { t.reorder(t.next(column)) }).Role(ui.RoleColumnHeader).Style(pnTouch(pnCard)).
		Label(name).Sort(now.direction()).Tooltip(t.orderText(column)).Children(func() {
		if column != byModel {
			now.mark()
		}
		pnText(name, pnHeadFont, ink).Style(s.NoWrap(true), pnGroupInk(ink, pnMarkInk))
		if column == byModel {
			now.mark()
		}
	})
}

// mark points the way that the figures go down the column.
func (o modelOrder) mark() {
	switch o.direction() {
	case ui.SortNone, ui.SortOther:
		return
	case ui.SortAscending:
		glyph("chevron-up", pnSortMark, pnIconLit)
	case ui.SortDescending:
		glyph("chevron-down", pnSortMark, pnIconLit)
	}
}
