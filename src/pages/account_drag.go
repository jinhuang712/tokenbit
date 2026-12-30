package pages

import (
	"slices"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// The user drags an account to where it should stand. New figures make every
// element of a window anew, which would end the press and the drag, so they wait
// while the pointer holds an account.

const accountsToMove = 2 // fewer have no order

// accountHold keeps a window as it is while the pointer holds an account.
type accountHold struct {
	pinned     bool // the window stands still
	pressing   bool
	dragging   bool
	releaseGen int    // a release that was posted before the last change is off
	free       func() // shows what came in meanwhile
}

func (h *accountHold) beginPress() {
	h.pinned, h.pressing, h.dragging = true, true, false
	h.releaseGen++
}

func (h *accountHold) endPress(ctx *ui.Context) {
	h.pressing = false
	h.release(ctx)
}

// beginDrag goes on from a press.
func (h *accountHold) beginDrag() {
	h.pinned, h.pressing, h.dragging = true, false, true
	h.releaseGen++
}

func (h *accountHold) endDrag(ctx *ui.Context) {
	h.dragging = false
	h.release(ctx)
}

// release lets go a moment later, once MyGo is done with the end of the press.
func (h *accountHold) release(ctx *ui.Context) {
	h.releaseGen++
	gen := h.releaseGen
	ctx.Post(func() {
		if h.releaseGen == gen && !h.pressing && !h.dragging {
			h.pinned = false
			h.free()
		}
	})
}

// leaving reports that the window is about to be made anew, which would end a
// press that begins now.
func (h *accountHold) leaving() bool { return h.pinned && !h.pressing && !h.dragging }

// drop forgets the pointer.
func (h *accountHold) drop() {
	h.pinned, h.pressing, h.dragging = false, false, false
	h.releaseGen++
}

// accountBoard is where the accounts of one window are put in order. It stays as
// new figures make the window anew. Without one, the accounts stand still.
type accountBoard struct {
	order    *AccountOrder
	keys     []AccountKey // the order that the window shows
	window   *ui.Context
	hold     accountHold
	grip     *accountGrip // nil while the pointer holds no account
	dragging *ui.Signal[bool]
	pocket   accountPocket
	view     scrollView // what the accounts scroll in
	scrolls  *ui.FrameLoop
}

func newAccountBoard(order *AccountOrder) *accountBoard {
	if order == nil {
		return nil
	}
	b := &accountBoard{order: order, window: ui.Current(), dragging: ui.NewSignal(false), pocket: newAccountPocket()}
	b.scrolls = ui.OnFrame(b.scroll)
	return b
}

// showHeld draws what live reads, and draws it anew when that changes, though not
// while the pointer holds an account of the board.
func showHeld[T comparable](b *accountBoard, live func() T, draw func(T)) {
	if b == nil {
		ui.Dynamic(func() { draw(live()) })
		return
	}
	shown := ui.NewSignal(ui.Untrack(live))
	b.hold.free = func() { shown.Set(ui.Untrack(live)) }
	ui.Watch(live, func(now, _ T) {
		if !b.hold.pinned {
			shown.Set(now)
		}
	})
	ui.OnCleanup(b.leave)
	ui.Dynamic(func() { draw(shown.Get()) })
}

// leave lets go of everything as the window closes.
func (b *accountBoard) leave() {
	b.hold.drop()
	b.grip = nil
	b.dragging.Set(false)
}

// within tells what the accounts scroll in.
func (b *accountBoard) within(view scrollView) {
	if b != nil {
		b.view = view
	}
}

// show has the board draw the accounts in this order from now on.
func (b *accountBoard) show(order *accountOrderState) {
	if b != nil {
		b.keys = order.list()
	}
}

func (b *accountBoard) accounts(v *Screen) []pnAccount {
	if b == nil {
		return pnAccounts(v)
	}
	return pnAccountsWithOrder(v, b.keys)
}

// offerReset has a right click on the accounts lead back to the default order.
func (b *accountBoard) offerReset(area ui.Element) ui.Element {
	if b == nil {
		return area
	}
	return area.ContextMenu(func(m *ui.Menu) {
		b.giveUp() // the menu of the system can keep the end of the press
		m.Item(Say("恢复默认排序", "Reset to default order")).Disabled(!b.order.HasCustom()).OnClick(func() { _ = b.order.Reset() })
	})
}

// accountStand is an account at its place in a table.
type accountStand struct {
	pnAccount
	above, y, height float32 // the space over it, and where it stands in the table
}

// accountReach is how far around the rows an account can be dropped, over space
// that is empty anyway, and how far its card reaches past its row meanwhile.
type accountReach struct {
	top, side, foot, card float32
	ruled                 bool // draws a quiet rule in the gap between accounts
}

// accountHandle carries the same drag position to the account and any
// clickable children that take its pointer events.
type accountHandle struct {
	line  *accountLine
	place int
	grab  s.Attr
}

// rows draws the accounts of a table, one below the other. Those with a current
// reading can be dragged among each other.
func (b *accountBoard) rows(v *Screen, stands []accountStand, reach accountReach, rows *tableRows, draw func(accountStand, accountHandle)) {
	active, old := splitActiveStands(stands)
	if b == nil || len(active) < accountsToMove {
		active, old = nil, stands
	}
	if len(active) > 0 {
		if len(old) > 0 {
			reach.foot = old[0].above
		}
		b.line(activeKeys(pnAllAccounts(v)), active, reach).draw(rows, active, draw)
	}
	for _, a := range old {
		drawAccountGap(a, reach)
		rows.still(a.name(), a.y, reach.card, func() { draw(a, accountHandle{}) })
	}
}

func drawAccountGap(a accountStand, reach accountReach) {
	if a.above <= 0 {
		return
	}
	if !reach.ruled {
		pnSpace(a.above)
		return
	}
	ui.Column().Style(s.Width(s.Fill), s.Height(a.above), s.Shrink(0), s.Justify(s.Center)).Children(glanceRule)
}

func splitActiveStands(stands []accountStand) (active, old []accountStand) {
	if i := slices.IndexFunc(stands, func(a accountStand) bool { return a.old() }); i >= 0 {
		return stands[:i], stands[i:]
	}
	return stands, nil
}

func pnSpaceOver(a accountStand) {
	if a.above > 0 {
		pnSpace(a.above)
	}
}

func (a accountStand) name() string { return "account " + a.sub + "\x00" + a.id }

// accountLine are the accounts of a table that can be dragged among each other.
type accountLine struct {
	board   *accountBoard
	all     []AccountKey // also those that the window does not show
	visible []AccountKey
	places  accountPlaces
	reach   accountReach
	zone    ui.Element // the rows, and right around them
	moves   []*rowMove
}

func (b *accountBoard) line(all []AccountKey, active []accountStand, reach accountReach) *accountLine {
	l := &accountLine{board: b, all: all, places: placesOf(active), reach: reach}
	for _, a := range active {
		l.visible = append(l.visible, a.key())
	}
	l.zone = ui.Column().Style(s.Shrink(0), s.AlignSelf(s.Stretch),
		s.Margin(-reach.top, -reach.side, -reach.foot), s.Padding(reach.top, reach.side, reach.foot)).
		Draw(func(p *ui.Painter, r ui.Rect) {
			area := ui.Rect{X: r.X + reach.side, Y: r.Y + reach.top, W: r.W - 2*reach.side}
			if reach.ruled {
				b.pocket.drawRules(p, area, l.places)
			}
			b.pocket.draw(p, area, reach.card)
		})
	// The accounts can scroll under a pointer that rests, as with a wheel.
	ui.Watch(b.view.place.Y, func(float32, float32) {
		if b.dragging.Peek() {
			b.scrolls.Start()
		}
	})
	return l
}

func (l *accountLine) draw(rows *tableRows, active []accountStand, draw func(accountStand, accountHandle)) {
	b := l.board
	l.zone.Children(func() {
		for i, a := range active {
			pnSpaceOver(a)
			l.place(rows, i, a, draw)
		}
		ui.Show(b.dragging.Get, func() {
			ui.Box().Style(s.Position(s.Absolute)).IgnoreInput(true).OverlayShortcut(0, ui.KeyEscape, b.giveUp)
		})
	}).Style(s.ZIndex(l.level))
}

// place draws an account that can be dragged.
func (l *accountLine) place(rows *tableRows, i int, a accountStand, draw func(accountStand, accountHandle)) {
	l.moves = append(l.moves, rows.loose(a.name(), a.y, func(at *rowMove) {
		at.lift.ground(l.reach.card)
		ui.Column().Role(ui.RoleNone).Style(s.Width(s.Fill), s.Shrink(0)).
			OnPointer(func(ev ui.PointerEvent) { l.board.pointer(l, i, ev) }).
			Children(func() { draw(a, accountHandle{l, i, s.Cursor(l.board.cursor)}) })
	}))
}

// level has an account that is dragged pass over the ones below the line too.
func (l *accountLine) level() int {
	level := 0
	for _, row := range l.moves {
		level = max(level, row.level())
	}
	return level
}

// takes reports whether an account can be dropped where the pointer is: on the
// rows or right around them, as far as they are in sight.
func (l *accountLine) takes(at ui.Point) bool {
	return l.zone.Bounds().Contains(at) && l.board.view.el.Bounds().Contains(at)
}

func (b *accountBoard) cursor() s.CursorShape {
	if b.dragging.Get() {
		return s.CursorGrabbing
	}
	return s.CursorGrab
}

// pointer follows the pointer on an account. A button in it has presses of its
// own, which do not come here.
func (b *accountBoard) pointer(l *accountLine, row int, ev ui.PointerEvent) {
	switch {
	case ev.Button != 0 || ev.Kind == ui.PointerCancel:
		b.giveUp()
	case ev.Kind == ui.PointerPress:
		if ev.Mods&ui.Ctrl == 0 && !b.hold.leaving() {
			b.giveUp()
			b.hold.beginPress()
			b.grip = newAccountGrip(l, row, ev.Window)
		}
	case b.grip == nil: // Escape has ended the drag, and not the press
	case ev.Kind == ui.PointerMove:
		b.grip.move(ev.Window)
	case ev.Kind == ui.PointerRelease:
		if b.grip.lifted {
			b.grip.follow(ev.Window)
		}
		b.drop()
	}
}

func newAccountGrip(l *accountLine, row int, down ui.Point) *accountGrip {
	if at := l.moves[row]; !resting(at.off) {
		at.off.Jump(at.off.Peek()) // hold it where it shows while the press waits
		at.by = &accountParts
	}
	return &accountGrip{line: l, from: row, to: row, down: down}
}

// drop puts the account where the others made room for it. Where the order
// cannot be saved, it goes back.
func (b *accountBoard) drop() {
	g := b.grip
	speed := float32(0)
	if g.lifted && g.line.takes(g.at) {
		speed = g.thrown()
	}
	if g.to != g.from {
		before := g.to
		if g.to > g.from {
			before++ // it is taken out first
		}
		if b.order.Reorder(g.line.all, g.line.visible, g.from, before) != nil {
			g.part(g.from)
		}
	}
	b.letGo(g.to, speed)
}

// giveUp ends a press or a drag that changes nothing.
func (b *accountBoard) giveUp() {
	if b.grip != nil {
		b.letGo(b.grip.from, 0)
	}
}

func (b *accountBoard) letGo(to int, speed float32) {
	g := b.grip
	b.grip = nil
	if !g.lifted {
		if at := g.row(); at.off.Peek() != 0 {
			at.off.Animate(0, accountParts)
			at.by = &accountParts
		}
		b.hold.endPress(b.window)
		return
	}
	g.land(to, speed)
	b.dragging.Set(false)
	b.hold.endDrag(b.window)
}

// scroll goes on while the accounts move under the pointer that drags one, and
// keeps that one with it.
func (b *accountBoard) scroll(f ui.Frame) bool {
	g := b.grip
	if g == nil || !g.lifted {
		return false
	}
	scrolls := g.scroll(f.Delta)
	top := g.line.zone.Bounds().Y
	if !scrolls && top == g.top {
		return false
	}
	g.top = top
	g.follow(g.at)
	return true
}
