package pages

import (
	"bytes"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/tokenbit/src/index"
	"github.com/jinhuang712/tokenbit/src/meter"
)

// panelInks counts the pixels of a color in the panel.
func panelInks(tt *ui.Tester, c s.Color) int {
	img := tt.Image()
	n, _, _ := inks(img, ui.Rect{W: GlanceWidth, H: float32(img.Bounds().Dy())}, plain(c))
	return n
}

// A window that may run out says so on a line of its own, and goes on counting
// down to its reset. Its share stays as it is, and an old reading warns of
// nothing.
func TestThePanelWarnsBelowTheWindow(t *testing.T) {
	now := time.Date(2026, 12, 28, 16, 42, 0, 0, time.Local)
	weekly := func() Allowance {
		a := left("codex", "chatgpt", "a", 10080, 82)
		a.AsOf, a.Reset = now.Add(-time.Minute), time.Date(2027, 1, 4, 0, 42, 0, 0, time.Local)
		a.Risk, a.Exhaust = true, time.Date(2026, 12, 31, 10, 0, 0, 0, time.Local)
		return a
	}
	calm, old := weekly(), weekly()
	calm.Risk = false
	old.Stale = true
	unknown := weekly()
	unknown.Reset = time.Time{}
	eachLanguage(t, func(bool) {
		warning := Say("按当前用量，预计 12 月 31 日用完", "May run out on Dec 31 at this pace")
		row := []string{Say("每周额度", "Weekly limit"), "82", "%", Say("剩余", "left"), Say("1 月 4 日 周一重置", "Resets Mon, Jan 4"), Say("6 天 8 小时", "6d 8h")}
		for _, c := range []struct {
			name  string
			a     Allowance
			warns bool
			want  []string
		}{
			{"at risk", weekly(), true, append(slices.Clone(row), warning)}, {"calm", calm, false, row}, {"old", old, false, row},
			{"at risk without a reset", unknown, true, []string{"82", Say("重置时间未知", "Reset unknown"), warning}},
		} {
			tt := openGlance(t, &Screen{Now: now, Windows: []Allowance{c.a}}, 200)
			texts := tt.Texts()
			for _, want := range c.want {
				if count(texts, want) != 1 {
					t.Errorf("%s: no %q in %q", c.name, want, texts)
				}
			}
			if slices.Contains(texts, warning) != c.warns || panelInks(tt, pnWarn) > 0 != c.warns {
				t.Errorf("%s: warns is not %v: %q", c.name, c.warns, texts)
			}
			about, tip := pnWindowLabel(c.a, now), pnWindowTip(c.a, now)
			if _, ok := tt.AccessNamed(about); !ok {
				t.Errorf("%s: nothing reads out %q", c.name, about)
			}
			if c.name == "at risk" && (!strings.Contains(tip, Say("01/04 00:42", "Jan 4, 00:42")) || !strings.Contains(tip, Say("12/31 10:00", "Dec 31, 10:00"))) {
				t.Errorf("the tip has no whole dates: %q", tip)
			}
			checkTexts(t, "the panel, "+c.name, tt, ui.TitleBar{})
		}
	})
}

func TestThePanelCountsDownInTwoUnits(t *testing.T) {
	const day = 24 * time.Hour
	for _, c := range []struct {
		left   time.Duration
		zh, en string
	}{
		{time.Second, "1 分钟", "1m"}, {time.Minute, "1 分钟", "1m"}, {42 * time.Minute, "42 分钟", "42m"},
		{59*time.Minute + time.Second, "1 小时", "1h"}, {102 * time.Minute, "1 小时 42 分", "1h 42m"}, {5 * time.Hour, "5 小时", "5h"},
		{day - time.Second, "1 天", "1d"}, {day + 59*time.Minute, "1 天", "1d"}, {6*day + 8*time.Hour, "6 天 8 小时", "6d 8h"}, {30 * day, "30 天", "30d"},
	} {
		eachLanguage(t, func(bool) {
			if got, want := countdown(overviewNow.Add(c.left), overviewNow), Say(c.zh, c.en); got != want {
				t.Errorf("%v is %q, not %q", c.left, got, want)
			}
		})
	}
}

// The day of a reset is that of the local calendar, in whatever zone it came.
func TestThePanelNamesTheDayOfAReset(t *testing.T) {
	late := time.Date(2026, 12, 28, 23, 59, 0, 0, time.Local)
	for _, c := range []struct {
		reset, now time.Time
		zh, en     string
	}{
		{late, index.Midnight(late), "今天 23:59 重置", "Resets today at 23:59"},
		{late.Add(time.Minute), late, "12 月 29 日 周二重置", "Resets Tue, Dec 29"},
		{late.Add(time.Minute).UTC(), late, "12 月 29 日 周二重置", "Resets Tue, Dec 29"},
		{late.AddDate(0, 0, 7), late, "1 月 4 日 周一重置", "Resets Mon, Jan 4"},
		{late.AddDate(1, 0, 0), late, "12 月 28 日 周二重置", "Resets Tue, Dec 28"},
	} {
		eachLanguage(t, func(bool) {
			if got, want := resetsOn(c.reset, c.now), Say(c.zh, c.en); got != want {
				t.Errorf("%v at %v is %q, not %q", c.reset, c.now, got, want)
			}
		})
	}
}

// At midnight the date of a reset makes way for its time. Both fit in a row with
// the logos of two pools and an age of its own.
func TestThePanelTurnsToTodayAtMidnight(t *testing.T) {
	midnight := index.MidnightAfter(overviewNow, 1)
	screen := func(now time.Time) *Screen {
		fresh := left("antigravity-cli", "google-ai-ultra", "agy", 43200, 100)
		fresh.Monthly, fresh.AsOf, fresh.Reset = true, now, midnight.Add(20*time.Hour+48*time.Minute)
		old := fresh
		fresh.Pool, old.Pool = "gemini", "claude-gpt"
		old.Stale, old.AsOf = true, now.Add(-23*time.Hour)
		return &Screen{Now: now, Windows: []Allowance{fresh, old}}
	}
	eachLanguage(t, func(bool) {
		w := openMenuBar(t, screen(midnight.Add(-time.Minute)))
		end := panelEnd(t, w.Tester)
		check := func(reset, countdown string) {
			t.Helper()
			checkTexts(t, "the panel, "+reset, w.Tester, ui.TitleBar{})
			texts := w.Texts()
			if count(texts, reset) != 2 || count(texts, countdown) != 2 || count(texts, Say("23 小时前", "23h ago")) != 1 || panelEnd(t, w.Tester) != end {
				t.Errorf("no %q and %q in %q", reset, countdown, texts)
			}
		}
		check(Say("12 月 23 日 周三重置", "Resets Wed, Dec 23"), Say("20 小时 49 分", "20h 49m"))
		w.view.Set(screen(midnight))
		settle(t, w.Tester)
		check(Say("今天 20:48 重置", "Resets today at 20:48"), Say("20 小时 48 分", "20h 48m"))
	})
}

func TestThePanelSaysWhenAWindowRunsOut(t *testing.T) {
	const day = 24 * time.Hour
	for _, c := range []struct {
		left   time.Duration
		zh, en string
	}{
		{0, "按当前用量，随时可能用完", "May run out any time at this pace"},
		{42 * time.Minute, "按当前用量，预计 42 分钟后用完", "May run out in 42m at this pace"},
		{2 * time.Hour, "按当前用量，预计 2 小时后用完", "May run out in 2h at this pace"},
		{3 * time.Hour, "按当前用量，预计今天 19:15 用完", "May run out around 19:15 today at this pace"},
		{day, "按当前用量，预计明天 16:15 用完", "May run out around 16:15 tomorrow at this pace"},
		{9 * day, "按当前用量，预计 12 月 31 日用完", "May run out on Dec 31 at this pace"},
	} {
		eachLanguage(t, func(bool) {
			if got, want := runsOut(overviewNow.Add(c.left), overviewNow), Say(c.zh, c.en); got != want {
				t.Errorf("%v is %q, not %q", c.left, got, want)
			}
		})
	}
}

func TestThePanelNamesEachPeriod(t *testing.T) {
	for _, c := range []struct {
		w      Allowance
		zh, en string
	}{
		{Allowance{Minutes: 300}, "5 小时额度", "5-hour limit"}, {Allowance{Minutes: 60}, "1 小时额度", "1-hour limit"}, {Allowance{Minutes: 90}, "90 分钟额度", "90-minute limit"},
		{Allowance{Minutes: 1440}, "每日额度", "Daily limit"}, {Allowance{Minutes: 4320}, "3 天额度", "3-day limit"}, {Allowance{Minutes: 10080}, "每周额度", "Weekly limit"},
		{Allowance{Minutes: 43200, Length: "30d"}, "30 天额度", "30-day limit"}, {Allowance{Minutes: 43200, Monthly: true}, "每月额度", "Monthly limit"},
	} {
		eachLanguage(t, func(bool) {
			if got, want := periodName(c.w), Say(c.zh, c.en); got != want {
				t.Errorf("%d minutes are %q, not %q", c.w.Minutes, got, want)
			}
		})
	}
}

// A month of the calendar can have as many minutes as a window of thirty days,
// and the panel calls each what it was read as.
func TestThePanelTellsAMonthFromThirtyDays(t *testing.T) {
	window := func(account, period string, minutes int64) meter.Window {
		return meter.Window{
			Client: "opencode", Subscription: "opencode-go", Account: account, Pool: "go", Origin: "go_usage", Remaining: new(float64),
			Period: period, Minutes: minutes, AsOf: overviewNow.Add(-time.Minute), Reset: overviewNow.Add(200 * time.Hour),
		}
	}
	const days30 = 30 * hoursPerDay * minutesPerHour
	for _, c := range []struct {
		window       meter.Window
		zh, en       string
		tipZH, tipEN string
	}{
		{window("a", "", days30), "30 天额度", "30-day limit", "720 小时窗口", "720-hour window"},
		{window("b", "monthly", days30), "每月额度", "Monthly limit", "每月窗口", "Monthly window"},
		{window("c", "monthly", days30+hoursPerDay*minutesPerHour), "每月额度", "Monthly limit", "每月窗口", "Monthly window"},
	} {
		eachLanguage(t, func(bool) {
			v := NewScreen(Selection{}, index.Report{Windows: []meter.Window{c.window}}, overviewNow)
			texts := openGlance(t, v, 200).Texts()
			if want := Say(c.zh, c.en); count(texts, want) != 1 {
				t.Errorf("%q of %d minutes: no %q in %q", c.window.Period, c.window.Minutes, want, texts)
			}
			if tip, want := pnWindowTip(v.Windows[0], overviewNow), Say(c.tipZH, c.tipEN); !strings.HasPrefix(tip, want) {
				t.Errorf("the tip is %q, not of a %q", tip, want)
			}
		})
	}
}

// Every window has a row from one margin to the other, and nothing in it runs
// into anything else or is cut short but the name of a pool.
func TestAWindowOfThePanelHasARowOfItsOwn(t *testing.T) {
	const day = 24 * time.Hour
	pool := func(name string, minutes int64, ahead time.Duration) Allowance {
		a := left("codex", "chatgpt", "a", minutes, 100)
		a.Pool, a.Status, a.Reset = name, fmt.Sprint(name, minutes), overviewNow.Add(ahead+day)
		a.Risk, a.Exhaust = true, overviewNow.Add(ahead)
		return a
	}
	eachLanguage(t, func(en bool) {
		for _, ahead := range []time.Duration{time.Minute, 119 * time.Minute, 7 * time.Hour, 31 * time.Hour, 3 * day, 29*day + 23*time.Hour} {
			const name = "a pool with a name that is much too long for the panel"
			old := pool(name, 10080, ahead)
			old = stale(old, 23*time.Hour+59*time.Minute)
			old.Status = "old"
			windows := []Allowance{pool("codex", 300, ahead), pool("codex", 10080, ahead), pool(name, 300, ahead), old}
			tt := openGlance(t, &Screen{Now: overviewNow, Windows: windows}, 520)
			checkTexts(t, fmt.Sprintf("the panel, English %v, %v ahead", en, ahead), tt, ui.TitleBar{})
			bottom := float32(0)
			for _, w := range windows {
				row, ok := tt.AccessNamed(pnWindowLabel(w, overviewNow))
				if !ok || row.Bounds.X != glancePad-glanceLitX || row.Bounds.W != glanceWide+2*glanceLitX || row.Bounds.Y < bottom || row.Bounds.H != glanceTall(w)+2*glanceLitY {
					t.Errorf("%s is at %+v, below %.0f", w.Status, row.Bounds, bottom)
				}
				bottom = row.Bounds.Y + row.Bounds.H
			}
			warnings := 0
			for _, a := range tt.AccessAll() {
				if a.Role == ui.RoleText && a.Name == runsOut(overviewNow.Add(ahead), overviewNow) {
					if warnings++; a.Bounds.X+a.Bounds.W > GlanceWidth-glancePad-1 {
						t.Errorf("no room for %q", a.Name)
					}
				}
			}
			if texts := tt.Texts(); warnings != 3 || count(texts, name) != 2 || count(texts, "codex") != 0 {
				t.Errorf("%d warnings: %q", warnings, texts)
			}
		}
	})
}

// The logos of a pool stand on each of its rows, which are not side by side.
func TestThePanelMarksEveryWindowOfAPool(t *testing.T) {
	row := func(name string, minutes int64) int {
		a := left("antigravity-cli", "google-ai-ultra", "agy", minutes, 50)
		a.Pool = name
		return panelInks(openGlance(t, &Screen{Now: overviewNow, Windows: []Allowance{a}}, 200), pnClaude)
	}
	if row("gemini", 300) != 0 || row("claude-gpt", 300) == 0 || row("claude-gpt", 10080) == 0 {
		t.Error("the pool of a window is not marked")
	}
}

// The ground under the pointer is as wide as the row, whatever part of that the
// pointer is on, and stays when new figures come in.
func TestARowOfThePanelLightsUpWhole(t *testing.T) {
	w := openMenuBar(t, quotaScreen(Selection{}, 40))
	about := pnWindowLabel(pnAccounts(w.view.Peek())[0].windows[0], overviewNow)
	row, ok := w.AccessNamed(about)
	if !ok {
		t.Fatal("no row", w.Texts())
	}
	at := row.Bounds
	ends := func() (lit int) {
		for _, x := range []float32{at.X + 2, at.X + at.W - 3} {
			if near(w.Image().RGBAAt(int(x), int(at.Center().Y)), plain(pnCard)) {
				lit++
			}
		}
		return lit
	}
	if ends() != 0 {
		t.Error("a row is lit without the pointer")
	}
	for _, x := range []float32{at.X + 1, at.Center().X, at.X + at.W - 2} {
		w.MoveTo(ui.Point{X: x, Y: at.Center().Y})
		w.Advance(300 * time.Millisecond)
		if ends() != 2 {
			t.Errorf("the row is not lit from end to end with the pointer at %v", x)
		}
	}
	w.view.Set(quotaScreen(Selection{}, 36))
	for range 30 {
		w.Frame()
		if ends() != 2 {
			t.Fatal("the row blinks as new figures come in")
		}
	}
}

// Another time that is left rolls in, as every figure does.
func TestTheCountdownOfThePanelRolls(t *testing.T) {
	ahead := func(left time.Duration) *Screen {
		v := quotaScreen(Selection{}, 40)
		v.Windows[0].Reset = overviewNow.Add(left)
		return v
	}
	w := openMenuBar(t, ahead(102*time.Minute))
	was := w.Image()
	w.view.Set(ahead(99 * time.Minute))
	w.Frame()
	w.Advance(100 * time.Millisecond)
	moving := w.Image()
	settle(t, w.Tester)
	rests := w.Image()
	if !w.HasExactText("1 小时 39 分") || bytes.Equal(moving.Pix, was.Pix) || bytes.Equal(moving.Pix, rests.Pix) {
		t.Error("the countdown jumps", w.Texts())
	}
}
