package pages

import (
	"cmp"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"
	"unicode"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/tokenbit/src/index"
)

// Times of the quota windows, as a person reads them.

const (
	soonMinutes   = 120
	fullRemaining = 100
	pnWhenSize    = 11.5 // of a time below a window
	pnWhenWords   = 10.5 // and of what happens then
	pnWhenIcon    = 12
	pnWhenGap     = 5 // from the icon
	pnWhenApart   = 4 // between the words
)

// whenText is a moment and what happens then. Chinese says what happens after
// the time, and English before it. day is 今天, 明天 or the day of the week,
// apart from the time so that it can stay quieter.
type whenText struct {
	what          words
	day, date, at string
	week          bool // the day of the week alone tells the date
	left          bool // at is the time that is left until then
}

func (w whenText) before() string {
	switch {
	case !inEnglish.Load() || w.what.en == "":
		return ""
	case w.left:
		return w.what.en + " in"
	}
	return w.what.en
}

func (w whenText) after() string {
	if w.left && w.what.zh != "" {
		return Say("后"+w.what.zh, "")
	}
	return Say(w.what.zh, "")
}

func (w whenText) String() string {
	date := w.date
	if date != "" && w.at != "" {
		date += Say("", ",")
	}
	parts := slices.DeleteFunc([]string{w.before(), w.day, date, w.at}, func(part string) bool { return part == "" })
	return strings.Join(parts, " ") + w.after()
}

// short leaves out what the column of a window has no room for: the date
// within a week, and beyond that the time, where the date is long. What a
// window says of itself, and its tip, have the whole of it.
func (w whenText) short() whenText {
	switch {
	case w.date == "" || w.at == "":
	case w.week:
		w.date = ""
	case inEnglish.Load():
		w.at = ""
	}
	return w
}

var (
	pnResets = words{"重置", "resets"}
	pnEmpty  = words{"可能用完", "may run out"}
)

// pnResetText says when a window comes back. A reset that has passed or was
// not reported has no text.
func pnResetText(reset, now time.Time) whenText {
	if reset.IsZero() || !reset.After(now) {
		return whenText{}
	}
	return pnUntil(reset, now, pnResets)
}

// pnExhaustText says when a window may run out. Past tomorrow it names only
// the day: a forecast that far ahead has no minutes.
func pnExhaustText(end, now time.Time) whenText {
	if !end.After(now) {
		return whenText{what: pnEmpty, at: Say("随时", "any time")}
	}
	when := pnUntil(end, now, pnEmpty)
	if when.date != "" {
		when.at = ""
	}
	return when
}

// pnUntil counts down within two hours and names the time beyond that.
func pnUntil(at, now time.Time, what words) whenText {
	left := int(math.Ceil(at.Sub(now).Minutes()))
	if left > soonMinutes {
		return pnMomentText(at, now, what)
	}
	hours, minutes := left/minutesPerHour, left%minutesPerHour
	text := fmt.Sprintf(Say("%d 小时 %d 分", "%dh %dm"), hours, minutes)
	switch {
	case hours == 0:
		text = fmt.Sprintf(Say("%d 分钟", "%d min"), minutes)
	case minutes == 0:
		text = fmt.Sprintf(Say("%d 小时", "%d h"), hours)
	}
	return whenText{what: what, at: text, left: true}
}

// pnMomentText names a time by its day, 今天 and 明天 in words. A day further
// on has the day of the week too.
func pnMomentText(at, now time.Time, what words) whenText {
	at, now = at.Local(), now.Local()
	when := whenText{what: what, at: at.Format("15:04")}
	switch days := daysBetween(index.Midnight(now), index.Midnight(at)); {
	case days == 0:
		when.day = Say("今天", "today")
	case days == 1:
		when.day = Say("明天", "tomorrow")
	case days > 1:
		when.day, when.week = pnWeekdayName(at), days < pnDaysInWeek
		fallthrough
	default:
		when.date = at.Format(dayLayout())
	}
	return when
}

// QuotaMoment names a local day and clock time in a reading or notice.
func QuotaMoment(at, now time.Time) string { return pnMomentText(at, now, words{}).String() }

// pnAgo says how old a reading is, in its largest whole unit.
func pnAgo(at, now time.Time) string {
	minutes := int64(now.Sub(at).Minutes())
	ago := func(n int64, zh, en string) string { return fmt.Sprintf(Say("%d "+zh+"前", "%d"+en+" ago"), n) }
	switch {
	case minutes < 1:
		return Say("刚刚", "just now")
	case minutes < minutesPerHour:
		return ago(minutes, "分钟", "m")
	case minutes < minutesPerHour*hoursPerDay:
		return ago(minutes/minutesPerHour, "小时", "h")
	}
	return ago(minutes/minutesPerHour/hoursPerDay, "天", "d")
}

// pnWindowLabel reads a window out: its length, what is left and when it
// comes back.
func pnWindowLabel(a Allowance, now time.Time) string {
	if a.Ended {
		return a.Status + " " + pnHasReset() + fmt.Sprintf(Say("，%s读取", ", read %s"), pnAgo(a.AsOf, now))
	}
	parts := []string{fmt.Sprintf(Say("%s 剩余 %.0f%%", "%s: %.0f%% left"), a.Status, *a.Remaining)}
	switch {
	case a.Stale:
		parts = append(parts, fmt.Sprintf(Say("%s的数据", "read %s"), pnAgo(a.AsOf, now)))
	case a.Risk && !a.Exhaust.IsZero():
		parts = append(parts, pnExhaustText(a.Exhaust, now).String())
	}
	if a.Reset.IsZero() {
		parts = append(parts, pnNoResetText(a))
	} else if when := pnResetText(a.Reset, now); when != (whenText{}) {
		parts = append(parts, when.String())
	}
	return strings.Join(parts, Say("，", ", "))
}

// pnWindowTip is where a reading comes from and when it was taken, and the
// whole date of what the window says in short.
func pnWindowTip(a Allowance, now time.Time) string {
	parts := []string{a.Status, a.Origin, fmt.Sprintf(Say("%s 读取", "read %s"), QuotaMoment(a.AsOf, now))}
	if a.foresees(now) {
		parts = append(parts, fmt.Sprintf(Say("预计 %s 用完", "may run out %s"), QuotaMoment(a.Exhaust, now)))
	}
	switch {
	case a.Ended:
	case a.Reset.IsZero():
		parts = append(parts, pnNoResetText(a))
	case a.Reset.After(now):
		parts = append(parts, fmt.Sprintf(Say("%s 重置", "resets %s"), QuotaMoment(a.Reset, now)))
	}
	if a.fallsShort() {
		parts = append(parts, pnEarlyText(a, now))
	}
	return strings.Join(slices.DeleteFunc(parts, func(part string) bool { return part == "" }), " · ")
}

// foresees reports a window with a time at which it may run out. An old reading
// has none.
func (a Allowance) foresees(now time.Time) bool { return a.warns() && a.Exhaust.After(now) }

const windowCardWide = 268

// pnWindowCard shows what pnWindowTip says: the whole time of the reset, and of
// the forecast where there is one, over the source of the reading.
func pnWindowCard(a Allowance, now time.Time) tipCard {
	c := tipCard{about: pnWindowTip(a, now), width: windowCardWide}
	reset := tipLine{icon: "history", name: Say("重置", "Resets"), rank: tipKept}
	switch {
	case a.Ended || !a.Reset.IsZero() && !a.Reset.After(now):
		reset.value = Say("已重置", "Has reset")
	case a.Reset.IsZero() && pnNoResetText(a) == pnNotStarted():
		reset.value = pnNotStarted()
	case a.Reset.IsZero():
		reset.value = Say("时间未知", "Unknown")
	case a.foresees(now):
		reset.value, reset.at = tipDay(a.Reset, now), tipClock(a.Reset)
	default:
		reset.value = tipMoment(a.Reset, now)
	}
	lines := []tipLine{reset}
	if a.foresees(now) {
		lines = []tipLine{{icon: "warning", name: Say("预计用完", "May run out"), value: tipDay(a.Exhaust, now), at: tipClock(a.Exhaust), warns: true, rank: tipKept}, reset}
	}
	if a.CycleGroup != "" && a.cycleBack() == 0 {
		lines = append(lines, tipLine{icon: "cycle", name: Say("本轮开始", "Cycle start"), value: tipMoment(a.Start, now), rank: tipSpare})
	}
	if a.fallsShort() {
		lines = append(lines, tipNote(pnEarlyText(a, now)))
	}
	if a.PoolName != "" {
		lines = append(lines, tipLine{icon: "pie", name: Say("额度池", "Quota pool"), value: a.PoolName, long: true, rank: tipSpare})
	}
	if a.Note != "" {
		note := []rune(a.Note) // which goes on where Status begins
		note[0] = unicode.ToUpper(note[0])
		lines = append(lines, tipNote(string(note)))
	}
	c.add(lines...)
	c.add(tipSource(a.Via, a.Origin, tipRead(a.AsOf, now)))
	return c
}

// windowSources are the marks of where a reading comes from, and the names of
// those who were asked for it. The others keep the name of the origin.
var windowSources = map[string]struct{ icon, name string }{
	"codex_log": {"log", ""}, "claude_history": {"log", ""}, "local_import": {"log", ""},
	"claude_statusline": {"local", ""}, "claude_usage_cache": {"local", ""},
	"codex_rpc": {"database", "Codex"}, "go_usage": {"database", "OpenCode Go"},
	"agy_usage": {"database", "Antigravity CLI"}, "claude_sdk": {"database", "Claude Code"},
}

// tipSource is the line at the foot of a reading. One without a known source
// says only when it was taken.
func tipSource(via, origin, read string) tipLine {
	source := windowSources[via]
	line := tipLine{icon: cmp.Or(source.icon, "database"), name: cmp.Or(source.name, origin), value: read, quiet: true, rank: tipKept}
	if line.name == "" {
		line = tipLine{icon: "latest", name: read, rank: tipKept}
	}
	return line
}

// pnResetSaid stands in for a reset time that there is not.
func pnResetSaid(a Allowance) (string, s.Color) {
	switch {
	case a.Ended:
		return pnHasReset(), pnOld
	case a.Reset.IsZero() && a.Stale:
		return pnNoResetText(a), pnOld
	case a.Reset.IsZero():
		return pnNoResetText(a), pnMute
	}
	return "", pnMute
}

func pnHasReset() string     { return Say("已重置", "has reset") }
func pnResetUnknown() string { return Say("重置时间未知", "Reset unknown") }
func pnNotStarted() string   { return Say("未开始", "Not started") }

// pnNoResetText tells a full, unused rolling window apart from one whose reset
// time is genuinely missing.
func pnNoResetText(a Allowance) string {
	if a.Remaining != nil && *a.Remaining >= fullRemaining {
		return pnNotStarted()
	}
	return pnResetUnknown()
}

// warns reports a window that may run out before it comes back. An old reading
// foresees nothing.
func (a Allowance) warns() bool { return a.Risk && !a.Stale && !a.Exhaust.IsZero() }

// windowMoment is what happens to a window, or to what else an account has left:
// it comes back, or it may run out before that.
type windowMoment struct {
	when  whenText
	early bool // it may run out first
	old   bool // the reading is out of date
}

// look is the icon of a moment, and the ink of its words, its time and the icon.
func (m windowMoment) look() (icon string, ink, strong, tint s.Color) {
	switch {
	case m.early:
		return "hourglass", pnWarn, pnWarn, pnWarn
	case m.old:
		return "clock", pnOld, pnOld, pnOld
	default:
		return "clock", pnMute, pnSub, pnClock
	}
}

// whenPart is a piece of the line that names a moment.
type whenPart struct {
	text   string
	size   float32
	strong bool // a date or a time, and not a word
}

// parts splits a moment into what always shows and what a narrow column leaves
// out. What happens then always shows. English begins with it and can do without
// the time after a day, and Chinese ends with it and can do without the day of
// the week before a date.
func (w whenText) parts() (kept, spare []whenPart) {
	date, at := whenPart{w.date, pnWhenSize, true}, whenPart{w.at, pnWhenSize, true}
	if before := w.before(); before != "" {
		words := whenPart{strings.TrimSpace(before + " " + w.day), pnWhenWords, false}
		if w.day == "" {
			return []whenPart{words, date, at}, nil
		}
		return []whenPart{words, date}, []whenPart{at}
	}
	day, after := whenPart{w.day, pnWhenSize, false}, whenPart{w.after(), pnWhenWords, false}
	if w.date != "" && w.at != "" {
		return []whenPart{date, at, after}, []whenPart{day}
	}
	return []whenPart{day, date, at, after}, nil
}

// draw names the time beside a clock, or beside an hourglass when the window may
// run out first. What a narrow column has no room for goes to a second line,
// which does not show.
func (m windowMoment) draw() {
	if m.when == (whenText{}) {
		return
	}
	icon, ink, strong, tint := m.look()
	kept, spare := m.when.parts()
	side := s.Of(s.Reverse(true), s.Justify(s.End)) // the spare day of the week stands before the date
	if m.when.before() != "" {
		side = s.Justify(s.Start)
	}
	ui.Row().Style(s.Height(pnWhenLine), s.Shrink(0), s.Align(s.Center), s.Gap(pnWhenGap)).Children(func() {
		glyph(icon, pnWhenIcon, tint)
		ui.Row().Style(s.Height(pnWhenLine), s.MinWidth(0), s.Shrink(1), s.Gap(pnWhenApart), s.Wrap(true), s.Overflow(s.ClipY), side).Children(func() {
			drawWhenParts(kept, ink, strong)
			drawWhenParts(spare, ink, strong)
		})
	})
}

func drawWhenParts(parts []whenPart, ink, strong s.Color) {
	parts = slices.DeleteFunc(parts, func(part whenPart) bool { return part.text == "" })
	if len(parts) == 0 {
		return
	}
	ui.Row().Style(s.Height(pnWhenLine), s.Align(s.Center), s.Shrink(0), s.Gap(pnWhenApart)).Children(func() {
		for _, part := range parts {
			if part.strong {
				pnDigitsText(part.text, part.size, strong, s.Medium)
				continue
			}
			pnText(part.text, part.size, ink).Style(s.NoWrap(true))
		}
	})
}
