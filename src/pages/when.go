package pages

import (
	"fmt"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/jinhuang712/tokenbit/src/index"
)

// Times of the quota windows, as a person reads them.

const (
	soonMinutes = 120
)

// whenText is a moment and what happens then. Chinese says what happens after
// the time, and English before it. day is 今天 or 明天, apart from the time so
// that it can stay quieter.
type whenText struct {
	what    words
	day, at string
	left    bool // at is the time that is left until then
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
	parts := slices.DeleteFunc([]string{w.before(), w.day, w.at}, func(part string) bool { return part == "" })
	return strings.Join(parts, " ") + w.after()
}

var (
	pnResets = words{"重置", "resets"}
	pnEmpty  = words{"可能用完", "may end"}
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
	if when.day == "" && end.After(index.Midnight(now.Local()).AddDate(0, 0, 2)) {
		when.at = end.Local().Format(dayLayout())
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

// pnMomentText names a time by its day, 今天 and 明天 in words.
func pnMomentText(at, now time.Time, what words) whenText {
	at, now = at.Local(), now.Local()
	switch {
	case pnSameDay(at, now):
		return whenText{what: what, day: Say("今天", "today"), at: at.Format("15:04")}
	case pnSameDay(at, now.AddDate(0, 0, 1)):
		return whenText{what: what, day: Say("明天", "tomorrow"), at: at.Format("15:04")}
	}
	return whenText{what: what, at: at.Format(minuteLayout())}
}

func pnMoment(at, now time.Time) string { return pnMomentText(at, now, words{}).String() }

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
		return a.Status + " " + pnHasReset() + fmt.Sprintf(Say("，%s读过", ", read %s"), pnAgo(a.AsOf, now))
	}
	parts := []string{fmt.Sprintf(Say("%s 剩余 %.0f%%", "%s: %.0f%% left"), a.Status, *a.Remaining)}
	if a.Stale {
		return parts[0] + fmt.Sprintf(Say("，%s的读数", ", read %s"), pnAgo(a.AsOf, now))
	}
	if a.Risk && !a.Exhaust.IsZero() {
		parts = append(parts, pnExhaustText(a.Exhaust, now).String())
	}
	if when := pnResetText(a.Reset, now); when.at != "" {
		parts = append(parts, when.String())
	}
	return strings.Join(parts, Say("，", ", "))
}

// pnWindowTip is where a reading comes from and when it was taken.
func pnWindowTip(a Allowance, now time.Time) string {
	parts := []string{a.Status, a.Origin, fmt.Sprintf(Say("%s 读到", "read %s"), pnMoment(a.AsOf, now))}
	if a.Risk && a.Exhaust.After(now) {
		parts = append(parts, fmt.Sprintf(Say("预计 %s 用完", "may run out %s"), pnMoment(a.Exhaust, now)))
	}
	if a.Risk && !a.Reset.IsZero() {
		parts = append(parts, fmt.Sprintf(Say("%s 重置", "resets %s"), pnMoment(a.Reset, now)))
	}
	return strings.Join(parts, " · ")
}
