package pages

import (
	"cmp"
	"slices"
	"strings"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/tokenbit/src/index"
)

// The column of a quota window is this wide in the smallest window, without
// the space between two of them, and in one of the usual size.
const (
	quotaCellLeast = (leastWidth-pnSideWidth-2*pnPageSide-pnLeadWidth)/pnQuotaCells - pnQuotaApart
	quotaCellUsual = (WindowWidth-pnSideWidth-2*pnPageSide-pnLeadWidth)/pnQuotaCells - pnQuotaApart
)

// What happens to a window shows in the narrowest column too, whatever else has
// to go.
func TestTheTimesOfAWindowStayInTheirColumn(t *testing.T) {
	now := time.Date(2026, 12, 22, 13, 0, 0, 0, time.Local)
	const day = 24 * time.Hour
	ahead := []time.Duration{119 * time.Minute, 9*time.Hour + 48*time.Minute, 25*time.Hour + 40*time.Minute, 100*time.Hour + 48*time.Minute}
	for _, days := range []int{2, 3, 4, 5, 6, 7, 8, 30} {
		ahead = append(ahead, time.Duration(days)*day+7*time.Hour+48*time.Minute)
	}
	for days := 20; days < 365; days += 23 { // every month, on several days of the week
		ahead = append(ahead, time.Duration(days)*day)
	}
	eachLanguage(t, func(bool) {
		resets, unknown, ends, early := Say("重置", "resets"), Say("重置时间未知", "Reset unknown"), Say("用完", "runs out"), Say("比重置早约", "before reset")
		for _, in := range ahead {
			for _, c := range []struct {
				a     Allowance
				words []string
			}{
				{Allowance{Reset: now.Add(in)}, []string{resets}}, {Allowance{Stale: true, Reset: now.Add(in)}, []string{resets}},
				{Allowance{}, []string{unknown}}, {Allowance{Stale: true}, []string{unknown}},
				{Allowance{Risk: true, Exhaust: now.Add(in), Reset: now.Add(in + 200*time.Hour)}, []string{resets, ends, early}},
				{Allowance{Risk: true, Exhaust: now.Add(in), Reset: now.Add(in + 119*time.Minute)}, []string{resets, ends, early}},
				{Allowance{Risk: true, Exhaust: now.Add(in), Reset: now.Add(in + 35*time.Hour)}, []string{resets, ends, early}},
				{Allowance{Risk: true, Exhaust: now.Add(in)}, []string{unknown, ends}},
				{Allowance{Risk: true, Exhaust: now.Add(-in), Reset: now.Add(in)}, []string{resets, ends, early}},
			} {
				_, seen, end := windowWhenIn(t, quotaCellLeast, c.a, now)
				if end > quotaCellLeast {
					t.Errorf("%q ends at %.0f of %d", seen, end, quotaCellLeast)
				}
				for _, word := range c.words {
					if !namesAny(seen, word) {
						t.Errorf("%q does not say %q", seen, word)
					}
				}
				if all, seen, _ := windowWhenIn(t, quotaCellUsual, c.a, now); len(seen) != len(all) {
					t.Errorf("%q leaves words out where there is room: %q", seen, all)
				}
			}
		}
	})
}

// windowWhenIn draws the lines below a window in a column. It returns their
// texts, those that are in sight, from line to line, and where the last of these
// ends.
func windowWhenIn(t *testing.T, width float32, a Allowance, now time.Time) (all, seen []string, end float32) {
	t.Helper()
	tt := ui.NewTesterWith(func() {
		ui.Column().Style(s.Width(width)).Children(func() { pnLargeWindow.when(a, now) })
	}, 400, 90, ui.TesterOptions{Now: now})
	defer tt.Close()
	const step = pnWhenLine + pnWhenLead
	line := func(box ui.Rect) int { return int(box.Center().Y) / step }
	var shown []ui.AccessInfo
	for _, text := range tt.AccessAll() {
		if text.Role != ui.RoleText {
			continue
		}
		all = append(all, text.Name)
		if within(text.Bounds.Center().Y, float32(line(text.Bounds)*step)+pnWhenLine/2, 1) { // not below its line, which cuts it off
			shown = append(shown, text)
			end = max(end, text.Bounds.X+text.Bounds.W)
		}
	}
	slices.SortStableFunc(shown, func(a, b ui.AccessInfo) int {
		return cmp.Or(cmp.Compare(line(a.Bounds), line(b.Bounds)), cmp.Compare(a.Bounds.X, b.Bounds.X))
	})
	for _, text := range shown {
		seen = append(seen, text.Name)
	}
	return all, seen, end
}

func TestAColumnNamesTheDayOfAReset(t *testing.T) {
	now := time.Date(2026, 12, 22, 13, 0, 0, 0, time.Local) // a Tuesday
	at := func(days, hour int) time.Time { return time.Date(2026, 12, 22+days, hour, 0, 0, 0, time.Local) }
	for _, c := range []struct {
		reset        time.Time
		zh, en       string // in the column
		fullZH, full string // in the label and in the tip
	}{
		{at(0, 14), "今天 14:00 重置", "resets today 14:00", "", ""}, // which the label counts down to
		{at(0, 18), "今天 18:00 重置", "resets today 18:00", "今天 18:00", "today 18:00"},
		{at(1, 10), "明天 10:00 重置", "resets tomorrow 10:00", "明天 10:00", "tomorrow 10:00"},
		{at(2, 10), "周四 10:00 重置", "resets Thu 10:00", "周四 12/24 10:00", "Thu Dec 24, 10:00"},
		{at(6, 23), "周一 23:00 重置", "resets Mon 23:00", "周一 12/28 23:00", "Mon Dec 28, 23:00"},
		{at(7, 0), "周二 12/29 00:00 重置", "resets Tue Dec 29", "周二 12/29 00:00", "Tue Dec 29, 00:00"},
		{at(9, 10), "周四 12/31 10:00 重置", "resets Thu Dec 31", "周四 12/31 10:00", "Thu Dec 31, 10:00"},
		{at(30, 10), "周四 01/21 10:00 重置", "resets Thu Jan 21", "周四 01/21 10:00", "Thu Jan 21, 10:00"},
	} {
		eachLanguage(t, func(bool) {
			remaining := 40.0
			a := Allowance{Status: "W", Remaining: &remaining, AsOf: now.Add(-time.Minute), Reset: c.reset}
			_, seen, _ := windowWhenIn(t, quotaCellUsual, a, now)
			if got, want := strings.Join(seen, " "), Say(c.zh, c.en); got != want {
				t.Errorf("the column says %q, want %q", got, want)
			}
			full := Say(c.fullZH, c.full)
			for _, old := range []bool{false, true} {
				a.Stale = old
				if label, tip := pnWindowLabel(a, now), pnWindowTip(a, now); !strings.Contains(label, full) || !strings.Contains(tip, full) {
					t.Errorf("no %q in %q and %q", full, label, tip)
				}
			}
		})
	}
}

// A window at risk tells its reset like any other, and below that when it may run
// out and how long that is before the reset.
func TestAWindowAtRiskSaysHowMuchEarlierItRunsOut(t *testing.T) {
	now := time.Date(2026, 12, 22, 13, 0, 0, 0, time.Local)
	const day = 24 * time.Hour
	for _, c := range []struct {
		ends, resets time.Duration // zero for a reset that nobody knows
		zh, en       string
		narrow       string // in English, where the smallest column has less room
	}{
		{80 * time.Minute, 3 * time.Hour, "今天 16:00 重置 预计今天 14:20 用完 比重置早约 100 分钟", "resets today 16:00 runs out ~14:20 ~100m before reset", ""},
		{26 * time.Hour, 74 * time.Hour, "周五 15:00 重置 预计明天 15:00 用完 比重置早约 2 天", "resets Fri 15:00 runs out ~tomorrow 15:00 ~2d before reset", "resets Fri 15:00 runs out ~tomorrow ~2d before reset"},
		{50 * time.Hour, 80 * time.Hour, "周五 21:00 重置 预计周四 用完 比重置早约 30 小时", "resets Fri 21:00 runs out ~Thu ~30h before reset", ""},
		{10 * day, 25*day + 13*time.Hour, "周日 01/17 02:00 重置 预计 01/01 用完 比重置早约 15.5 天", "resets Sun Jan 17 runs out ~Jan 1 ~15.5d before reset", ""},
		{-time.Hour, 5 * time.Hour, "今天 18:00 重置 随时 可能用完 比重置早约 5 小时", "resets today 18:00 runs out any time ~5h before reset", ""},
		{5 * time.Hour, 0, "重置时间未知 预计今天 18:00 用完", "Reset unknown runs out ~18:00", ""},
		{5 * time.Hour, 4 * time.Hour, "今天 17:00 重置 预计今天 18:00 用完", "resets today 17:00 runs out ~18:00", ""}, // two sources that disagree
	} {
		a := Allowance{Risk: true, Exhaust: now.Add(c.ends)}
		if c.resets != 0 {
			a.Reset = now.Add(c.resets)
		}
		eachLanguage(t, func(en bool) {
			_, seen, _ := windowWhenIn(t, quotaCellUsual, a, now)
			if got, want := strings.Join(seen, " "), Say(c.zh, c.en); got != want {
				t.Errorf("%q, want %q", got, want)
			}
			if _, seen, _ = windowWhenIn(t, quotaCellLeast, a, now); en && strings.Join(seen, " ") != cmp.Or(c.narrow, c.en) {
				t.Errorf("the smallest column says %q", seen)
			}
		})
		a.Stale = true
		if _, seen, _ := windowWhenIn(t, quotaCellUsual, a, now); namesAny(seen, "用完") || namesAny(seen, "比重置早") {
			t.Errorf("an old reading foresees %q", seen)
		}
	}
}

func TestAWindowWithoutAResetTimeSaysSo(t *testing.T) {
	now, remaining := overviewNow, 40.0
	for _, old := range []bool{false, true} {
		a := Allowance{Status: "W", Remaining: &remaining, AsOf: now.Add(-time.Minute), Stale: old}
		if _, seen, _ := windowWhenIn(t, quotaCellLeast, a, now); !slices.Equal(seen, []string{"重置时间未知"}) {
			t.Error(old, seen)
		}
		if label, tip := pnWindowLabel(a, now), pnWindowTip(a, now); !strings.Contains(label, "重置时间未知") || !strings.Contains(tip, "重置时间未知") {
			t.Error(label, tip)
		}
	}
	ended := Allowance{Status: "W", Remaining: &remaining, AsOf: now.Add(-time.Hour), Stale: true, Ended: true}
	if _, seen, _ := windowWhenIn(t, quotaCellLeast, ended, now); !slices.Equal(seen, []string{"已重置"}) || strings.Contains(pnWindowTip(ended, now), "未知") {
		t.Error(seen, pnWindowTip(ended, now))
	}
	full := 100.0
	was := inEnglish.Load()
	t.Cleanup(func() { inEnglish.Store(was) })
	for english, want := range map[bool]string{false: "未开始", true: "Not started"} {
		inEnglish.Store(english)
		a := Allowance{Status: "W", Remaining: &full, AsOf: now.Add(-time.Minute)}
		if _, seen, _ := windowWhenIn(t, quotaCellLeast, a, now); !slices.Equal(seen, []string{want}) {
			t.Errorf("en=%v: got %v, want %q", english, seen, want)
		}
		if label, tip := pnWindowLabel(a, now), pnWindowTip(a, now); !strings.Contains(label, want) || !strings.Contains(tip, want) {
			t.Errorf("en=%v: label=%q tip=%q", english, label, tip)
		}
	}
}

// An old reading warns of nothing, but the window still comes back when it said.
func TestAnOldReadingKeepsItsReset(t *testing.T) {
	a := stale(left("claude", "claude", "one", 10080, 47), 16*time.Hour)
	a.Reset = overviewNow.Add(3 * 24 * time.Hour)
	a.Risk, a.Exhaust = true, overviewNow.Add(time.Hour)
	if _, seen, _ := windowWhenIn(t, quotaCellLeast, a, overviewNow); !slices.Equal(seen, []string{"周五", "16:15", "重置"}) || a.whenTall() != 0 {
		t.Errorf("below an old reading stands %q", seen)
	}
	if got := pnWindowLabel(a, overviewNow); got != "窗口 剩余 47%，16 小时前的数据，周五 12/25 16:15重置" {
		t.Error(got)
	}
	v := &Screen{Now: overviewNow, From: index.Midnight(overviewNow), Until: overviewNow, Windows: []Allowance{a}}
	for _, sub := range []Subs{"", "claude"} {
		v.Select.Subscription = sub
		p := openOverview(t, v)
		if texts := p.Texts(); !slices.Contains(texts, "周五") || !slices.Contains(texts, "16:15") || !slices.Contains(texts, "16 小时前") || p.HasText("可能用完") {
			t.Error(sub, texts)
		}
	}
}

// Not every source says when a window comes back. The one that does is asked
// less often, and what it said holds for as long as the window is the same.
func TestANewerReadingKeepsTheResetOfAnOlder(t *testing.T) {
	reading := func(origin string, age time.Duration, percent float64, reset time.Duration) Allowance {
		a := stale(left("claude", "claude", "one", 10080, percent), age)
		a.Stale, a.Origin, a.Reset = age > time.Hour, origin, time.Time{}
		if reset != 0 {
			a.Reset = overviewNow.Add(reset)
		}
		return a
	}
	const soon, later = 50 * time.Hour, 51 * time.Hour
	for _, c := range []struct {
		name     string
		readings []Allowance // the newest first
		want     time.Duration
		ended    bool
	}{
		{"two sources", []Allowance{reading("history", time.Minute, 30, 0), reading("line", 5*time.Hour, 60, soon)}, soon, false},
		{"nobody knows", []Allowance{reading("history", time.Minute, 30, 0), reading("line", 5*time.Hour, 60, 0)}, 0, false},
		{"its own goes first", []Allowance{reading("history", time.Minute, 30, later), reading("line", 5*time.Hour, 60, soon)}, later, false},
		{"its own is over", []Allowance{reading("history", 2*time.Hour, 30, -time.Hour), reading("line", 5*time.Hour, 60, soon)}, -time.Hour, true},
		{"a reset before it was read", []Allowance{reading("history", time.Minute, 30, 0), reading("line", 5*time.Hour, 60, -time.Hour)}, 0, false},
		{"a reset since it was read", []Allowance{reading("history", 2*time.Hour, 30, 0), reading("line", 5*time.Hour, 60, -time.Hour)}, -time.Hour, true},
		{"rounded the other way", []Allowance{reading("history", time.Minute, 61, 0), reading("line", 5*time.Hour, 60, soon)}, soon, false},
		{"started again early", []Allowance{reading("history", time.Minute, 60, 0), reading("line", 5*time.Hour, 20, soon)}, 0, false},
		{"started again in between", []Allowance{reading("history", time.Minute, 15, 0), reading("b", 2*time.Hour, 90, 0), reading("line", 5*time.Hour, 20, soon)}, 0, false},
		{"rebounded after a drop", []Allowance{reading("history", time.Minute, 50, 0), reading("b", 2*time.Hour, 15, 0), reading("line", 5*time.Hour, 80, soon)}, 0, false},
		{"the newest that knows", []Allowance{reading("history", time.Minute, 30, 0), reading("c", 2*time.Hour, 50, 0), reading("a", 5*time.Hour, 60, later), reading("b", 9*time.Hour, 70, soon)}, later, false},
		{"one is over, an older is not", []Allowance{reading("history", time.Minute, 30, 0), reading("a", 3*time.Hour, 60, -2*time.Hour), reading("b", 9*time.Hour, 70, soon)}, 0, false},
		{"over since, and an older is not", []Allowance{reading("history", 2*time.Hour, 30, 0), reading("a", 3*time.Hour, 60, -time.Hour), reading("b", 9*time.Hour, 70, soon)}, -time.Hour, true},
		{"read at once", []Allowance{reading("line", time.Hour, 30, soon), reading("a", time.Hour, 30, 0), reading("b", time.Hour, 31, 0)}, soon, false},
	} {
		var want time.Time
		if c.want != 0 {
			want = overviewNow.Add(c.want)
		}
		for _, order := range orders(len(c.readings)) {
			v := &Screen{Now: overviewNow}
			for _, i := range order {
				v.Windows = append(v.Windows, c.readings[i])
			}
			got := pnAccounts(v)
			if len(got) != 1 || len(got[0].windows) != 1 {
				t.Fatal(c.name, order, got)
			}
			w, newest := got[0].windows[0], c.readings[0]
			if !w.Reset.Equal(want) || w.Ended != c.ended || w.Origin != newest.Origin || !w.AsOf.Equal(newest.AsOf) || !c.ended && *w.Remaining != *newest.Remaining {
				t.Errorf("%s in the order %v: %+v, want the reset %v and ended %v", c.name, order, w, want, c.ended)
			}
		}
	}
}

// What an old reading foresaw is no warning, and only what is old is dim.
func TestAnOldForecastIsNotInTheTip(t *testing.T) {
	a := left("codex", "chatgpt", "one", 10080, 40)
	a.Risk, a.Exhaust = true, overviewNow.Add(5*time.Hour)
	if tip := pnWindowTip(a, overviewNow); !strings.Contains(tip, "用完") {
		t.Error(tip)
	}
	a.Stale = true
	if tip := pnWindowTip(a, overviewNow); strings.Contains(tip, "用完") {
		t.Error(tip)
	}
	for _, c := range []struct {
		a    Allowance
		want s.Color
	}{{Allowance{}, pnMute}, {Allowance{Stale: true}, pnOld}, {Allowance{Stale: true, Ended: true}, pnOld}} {
		if said, ink := pnResetSaid(c.a); said == "" || ink != c.want {
			t.Errorf("%+v: %q in %v", c.a, said, ink)
		}
	}
}

// orders lists every order of n things.
func orders(n int) [][]int {
	if n == 0 {
		return [][]int{nil}
	}
	var out [][]int
	for _, rest := range orders(n - 1) {
		for at := range n {
			out = append(out, slices.Insert(slices.Clone(rest), at, n-1))
		}
	}
	return out
}
