package pages

import (
	"time"

	"github.com/egoist/mygo/ui"
)

// What an account has left leads from the panel to the main window. Such a row
// takes a click and the keyboard, and a press on it that goes further drags the
// account, as one on its name does.

// GlanceWays is where the panel of the menu bar leads.
type GlanceWays struct {
	Open func()            // to the main window as it is
	Lead func(Destination) // to what a row is about, nil where the rows lead nowhere
}

// glanceList are the accounts of the panel.
type glanceList struct {
	view  *Screen
	board *accountBoard // nil where they stand still
	lead  func(Destination)
	now   time.Time
}

func (l glanceList) draw(stands []accountStand, rows *tableRows) {
	l.board.rows(l.view, stands, glanceReach, rows, func(a accountStand, h accountHandle) {
		glanceAccount(a.pnAccount, whyOld(l.view, a.pnAccount), &glanceWay{list: l, accountHandle: h})
	})
}

// glanceWay leads from the rows of one account.
type glanceWay struct {
	list glanceList
	accountHandle
	dragged bool // the press has become a drag, whose end clicks nothing
}

// from has a row lead to what it is about. The name keeps the focus on it.
func (w *glanceWay) from(row ui.Element, name string, to Destination) ui.Element {
	if w.list.lead == nil {
		return row
	}
	row.Role(ui.RoleButton).Focusable().Style(pnTouch(pnCard)).OnClick(func() {
		if !w.dragged {
			w.list.lead(to)
		}
	})
	switch b := w.list.board; {
	case w.line != nil:
		row.OnPointer(w.pointer)
	case b != nil:
		// Keep the row under the pointer when fresh readings arrive.
		row.OnPress(func(down bool) {
			if down {
				b.hold.beginPress()
			} else {
				b.hold.endPress(b.window)
			}
		})
	}
	return glancePage.keep(name, row)
}

// pointer hands a press on a row to the board, which would not hear of it.
func (w *glanceWay) pointer(ev ui.PointerEvent) {
	b := w.line.board
	b.pointer(w.line, w.place, ev)
	if b.grip != nil && b.grip.lifted {
		w.dragged = true
	}
	if ev.Kind == ui.PointerRelease || ev.Kind == ui.PointerCancel {
		b.window.Post(func() { w.dragged = false }) // after the click that this release may be
	}
}

// glanceReadingRow is a reading that is no window. It leads to its account.
func glanceReadingRow(r quotaReading, way *glanceWay) {
	now := way.list.now
	if way.list.lead == nil {
		glanceReading(r, now)
		return
	}
	row := ui.Column().Label(r.about(now)).Style(glanceGround)
	way.from(row, r.limit.name(), Destination{Subscription: r.Subscription, Account: r.Account}).Children(func() { glanceReading(r, now) })
}
