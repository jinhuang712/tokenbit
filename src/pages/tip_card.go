package pages

import (
	"fmt"
	"slices"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/tokenbit/src/index"
)

// tipCard is the small card by the pointer that says what a figure of a page
// rests on: names at the left behind an icon each, and their values in line at
// the right. A reader that does not see it hears about instead.
type tipCard struct {
	about string
	width float32
	parts [][]tipLine // with a rule between two of them
	fit   int         // of tipFits
	snug  bool        // stays on its side even where it has to be smaller for that
}

// tipLine is a name and its value, or a text that may take several lines, or a
// pair of figures side by side.
type tipLine struct {
	icon      string
	tint      s.Color // of the icon, where it has one of its own
	name      string
	value, at string // at is the time of a day, in line with the one above it
	lead      string // how a text begins, a little stronger
	text      string
	warns     bool
	quiet     bool // the value is no stronger than the name
	inset     bool // it belongs to the line above it
	long      bool // the value is a name, which is cut where the line is full
	pair      []tipLine
	rank      tipRank
}

// tipRank is how long a line stays on a card that has too little room.
type tipRank int

const (
	tipSpare tipRank = iota - 1 // goes first
	tipPlain
	tipKept // never goes
)

// tipFit is how close together a card is. One without room about its rules has
// no rules.
type tipFit struct{ padY, row, text, gap, rule float32 }

// tipFits go from the usual one to the closest. In that, three lines fit below
// the last row of the panel, and in the one before it two and a rule.
var tipFits = []tipFit{
	{padY: 10, row: 17, text: 16, gap: 4, rule: 7},
	{padY: 6, row: 15, text: 15, gap: 2, rule: 4},
	{padY: 3, row: 15, text: 15},
}

const (
	tipText     = 12
	tipFigure   = 16 // the two on top
	tipIcon     = 14
	tipIconGap  = 6
	tipFigureUp = 21 // the height of one
	tipHair     = 1  // a rule
	tipPadX     = 13
	tipApart    = 12 // from a name to its value
	tipDayApart = 10 // from a day to its time
	tipAway     = 6  // from what it is about
	tipEdge     = 4  // that the toolkit keeps free inside the window
)

var (
	pnTipGround = s.Of(s.Radius(pnRadius), s.Background(pnRaise))
	pnTipShade  = s.BoxShadow{Y: 6, Blur: 20, Color: s.RGBA(8, 12, 18, .4)}
	pnTipEdge   = s.BoxShadow{Spread: 1, Color: pnUnpickedLine}
	pnTipRule   = pnUnpickedLine.Alpha(.7)
	pnTipBelow  = ui.Placement{Side: ui.SideBottom, Align: s.Center, Offset: tipAway}
	pnTipAbove  = ui.Placement{Side: ui.SideTop, Align: s.Start, Offset: tipAway}
	pnTipEnd    = ui.Placement{Side: ui.SideBottom, Align: s.End, Offset: tipAway}
)

// over shows the card by an element, at a place that keeps the values beside it
// in view where the window has the room. A card with nothing on it leaves what
// there is to hear in a plain tip.
func (c tipCard) over(anchor ui.Element, place ui.Placement) ui.Element {
	if len(c.parts) == 0 {
		return anchor.Tooltip(c.about)
	}
	window := ui.Current().Size()
	ui.TooltipBase(anchor, c.about, func(box ui.Element) {
		at := anchor.LayoutBounds()
		near, far := window.Peek().Height-at.Y-at.H, at.Y
		if place.Side == ui.SideTop {
			near, far = far, near
		}
		away := place.Offset + tipEdge
		c.beside(near-away, far-away).draw(box)
	})
	return anchor.TooltipPlacement(place)
}

// beside is the card for the side of an element that it is meant for, or for the
// other one where that has more room. The toolkit takes that side then.
func (c tipCard) beside(near, far float32) tipCard {
	if near < far {
		if small := c.within(near); !c.snug || small.height() > near {
			return c.within(far)
		}
	}
	return c.within(near)
}

// within is the card for only so much room: closer together, and where that is
// not enough without the lines that matter least, since what does not fit would
// run over the row or out of the window. They are still in about.
func (c tipCard) within(room float32) tipCard {
	for {
		for c.fit = range tipFits {
			if c.height() <= room {
				return c
			}
		}
		less := c.less()
		if len(less.parts) == 0 {
			return c
		}
		c = less
	}
}

// less is the card without the last of the lines that matter least, or an empty
// one where all have to stay. The very first always does.
func (c tipCard) less() tipCard {
	part, line, least := 0, 0, tipKept
	for p, lines := range c.parts {
		for i, l := range lines {
			if p+i > 0 && l.rank < tipKept && l.rank <= least {
				part, line, least = p, i, l.rank
			}
		}
	}
	if least == tipKept {
		return tipCard{}
	}
	c.parts = slices.Clone(c.parts)
	c.parts[part] = slices.Delete(slices.Clone(c.parts[part]), line, line+1)
	c.parts = slices.DeleteFunc(c.parts, func(lines []tipLine) bool { return len(lines) == 0 })
	return c
}

// add puts a part below the others, unless there is nothing in it.
func (c *tipCard) add(lines ...tipLine) {
	if len(lines) > 0 {
		c.parts = append(c.parts, lines)
	}
}

func (c tipCard) draw(box ui.Element) {
	fit := tipFits[c.fit]
	box.Style(pnTipGround, s.Shadow(pnTipShade, pnTipEdge), s.Width(c.width), s.Padding(fit.padY, tipPadX))
	for i, part := range c.parts {
		if i > 0 && fit.rule > 0 {
			ui.Box().Style(s.Width(s.Fill), s.Height(tipHair), s.Shrink(0), s.Margin(fit.rule, 0), s.Background(pnTipRule))
		}
		ui.Column().Style(s.Width(s.Fill), s.Shrink(0), s.Gap(fit.gap)).Children(func() {
			for _, line := range part {
				line.draw(fit)
			}
		})
	}
}

// height is how tall the card is, which tells whether there is room for it.
func (c tipCard) height() float32 {
	fit := tipFits[c.fit]
	tall := 2 * fit.padY
	for i, part := range c.parts {
		if i > 0 && fit.rule > 0 {
			tall += 2*fit.rule + tipHair
		}
		tall += float32(len(part)-1) * fit.gap
		for _, line := range part {
			tall += line.height(fit, c.width-2*tipPadX)
		}
	}
	return tall
}

func (l tipLine) height(fit tipFit, width float32) float32 {
	switch {
	case len(l.pair) > 0:
		return fit.row + tipFigureUp
	case l.text == "":
		return fit.row
	}
	if l.icon != "" {
		width -= tipIcon + tipIconGap
	}
	weight := s.Regular
	if l.lead != "" {
		weight = s.Medium // for all of it, which is no shorter
	}
	return ui.ShapeText(l.lead+l.text, tipTextStyle(fit, weight), width).Height
}

func tipTextStyle(fit tipFit, w s.Weight) s.Attr {
	return s.Of(s.FontSize(tipText), s.FontWeight(w), s.FixedLineHeight(fit.text), s.FontFeatures(pnDigits))
}

func tipFigureText(v string, size float32, ink s.Color, w s.Weight) {
	pnText(v, size, ink).Style(s.FontWeight(w), s.FontFeatures(pnDigits), s.NoWrap(true), s.Shrink(0))
}

func (l tipLine) draw(fit tipFit) {
	switch {
	case len(l.pair) > 0:
		l.drawPair(fit)
	case l.text != "":
		l.drawText(fit)
	default:
		l.drawValue(fit)
	}
}

func (l tipLine) drawPair(fit tipFit) {
	ui.Row().Style(s.Width(s.Fill), s.Shrink(0)).Children(func() {
		for i, one := range l.pair {
			if i > 0 {
				ui.Box().Style(s.Width(tipHair), s.Height(fit.row+tipFigureUp), s.Shrink(0), s.Margin(0, tipApart, 0, 0), s.Background(pnTipRule))
			}
			ui.Column().Style(pnShare(1)).Children(func() {
				one.drawName(fit, pnSub)
				ui.Row().Style(s.Height(tipFigureUp), s.Align(s.End)).Children(func() { tipFigureText(one.value, tipFigure, pnBright, s.Semibold) })
			})
		}
	})
}

func (l tipLine) drawValue(fit tipFit) {
	name, value := pnSub, pnBright
	switch {
	case l.warns:
		name, value = pnWarn, pnWarn
	case l.quiet:
		value = pnSub
	}
	ui.Row().Style(s.Width(s.Fill), s.Height(fit.row), s.Shrink(0), s.Align(s.Center)).Children(func() {
		if l.inset {
			pnSpaceAside(tipIcon + tipIconGap)
		}
		l.drawName(fit, name)
		ui.Spacer()
		if l.value == "" {
			return
		}
		pnSpaceAside(tipApart)
		switch {
		case l.long:
			pnText(l.value, tipText, value).Style(s.FontWeight(l.weight()), pnFit)
		case l.at == "":
			tipFigureText(l.value, tipText, value, l.weight())
		default:
			tipFigureText(l.value, tipText, value, s.Regular)
			pnSpaceAside(tipDayApart)
			tipFigureText(l.at, tipText, value, s.Semibold)
		}
	})
}

func (l tipLine) weight() s.Weight {
	if l.quiet {
		return s.Regular
	}
	return s.Medium
}

func (l tipLine) drawIcon(ink s.Color) {
	if l.icon == "" {
		return
	}
	switch {
	case l.tint != s.Color{}:
		ink = l.tint
	case !l.warns:
		ink = pnAccent
	}
	glyph(l.icon, tipIcon, ink)
}

// drawName cuts a name that has no room beside its value. Only a value that is a
// name itself is cut instead.
func (l tipLine) drawName(fit tipFit, ink s.Color) {
	name := ui.Row().Style(s.Height(fit.row), s.MinWidth(0), s.Align(s.Center), s.Gap(tipIconGap))
	if l.long {
		name.Style(s.Shrink(0))
	}
	name.Children(func() {
		l.drawIcon(ink)
		pnText(l.name, tipText, ink).Style(pnFit)
	})
}

func (l tipLine) drawText(fit tipFit) {
	ui.Row().Style(s.Width(s.Fill), s.Shrink(0), s.Align(s.Start), s.Gap(tipIconGap)).Children(func() {
		if l.icon != "" {
			ui.Row().Style(s.Height(fit.text), s.Shrink(0), s.Align(s.Center)).Children(func() { l.drawIcon(pnSub) })
		}
		ui.RichText(func() {
			if l.lead != "" {
				ui.Text(l.lead).Style(s.TextColor(pnBright), s.FontWeight(s.Medium))
			}
			ui.Text(l.text)
		}).Style(tipTextStyle(fit, s.Regular), s.TextColor(pnSub), pnShare(1))
	})
}

func tipNote(text string) tipLine { return tipLine{icon: "info", text: text} }

// tipDay names a day with its date, and today without one.
func tipDay(at, now time.Time) string {
	at, now = at.Local(), now.Local()
	switch days := daysBetween(index.Midnight(now), index.Midnight(at)); {
	case days == 0:
		return Say("今天", "Today")
	case days == 1:
		return Say("明天 ", "Tomorrow, ") + tipDate(at)
	case days > 1:
		return tipWeekday(at)
	}
	return tipDate(at)
}

func tipDate(at time.Time) string { return at.Local().Format(Say("1 月 2 日", "Jan 2")) }

// tipWeekday is a date and its day of the week.
func tipWeekday(at time.Time) string {
	return at.Local().Format(Say("1 月 2 日 ", "Mon, Jan 2")) + Say(pnWeekdayName(at), "")
}

func tipClock(at time.Time) string { return at.Local().Format("15:04") }

// tipMoment is a day and the time in it as one text.
func tipMoment(at, now time.Time) string {
	return fmt.Sprintf(Say("%s %s", "%s at %s"), tipDay(at, now), tipClock(at))
}

// tipRead says when a reading was taken.
func tipRead(at, now time.Time) string {
	if pnSameDay(at, now) {
		return at.Local().Format(Say("今天 15:04 读取", "Read today at 15:04"))
	}
	return fmt.Sprintf(Say("%s %s 读取", "Read %s at %s"), tipDate(at), tipClock(at))
}
