package pages

import (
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

// shownTip is the tip in sight, and the texts on it.
func shownTip(tt *ui.Tester) (box ui.Rect, texts []spot, ok bool) {
	for _, a := range tt.AccessAll() {
		switch {
		case a.Role == ui.RoleTooltip:
			box, ok = a.Bounds, true
		case ok && a.Role == ui.RoleText && a.Name != "": // a tip comes after the page
			texts = append(texts, spot{a.Name, a.Bounds})
		}
	}
	return box, texts, ok
}

// checkTip rests the pointer on a box, and checks that a whole tip comes up in a
// window of that size. It returns where that is and what it says.
func checkTip(t *testing.T, name string, tt *ui.Tester, at, window ui.Rect) (ui.Rect, []string) {
	t.Helper()
	tt.MoveTo(at.Center())
	tt.Advance(time.Second)
	const slack = .6
	box, texts, ok := shownTip(tt)
	if !ok || len(texts) == 0 {
		t.Fatalf("%s: no tip in %q", name, tt.Texts())
	}
	if box.X < 0 || box.Y < 0 || box.X+box.W > window.W || box.Y+box.H > window.H {
		t.Errorf("%s: the tip at %v leaves a window of %v by %v", name, box, window.W, window.H)
	}
	var said []string
	for i, text := range texts {
		said = append(said, text.name)
		if text.X < box.X || text.Y < box.Y-slack || text.X+text.W > box.X+box.W || text.Y+text.H > box.Y+box.H+slack {
			t.Errorf("%s: %q at %v runs out of the tip at %v", name, text.name, text.Rect, box)
		}
		for _, other := range texts[:i] {
			if across := text.over(other.Rect); across > 0 {
				t.Errorf("%s: %q lies on %q", name, text.name, other.name)
			}
		}
	}
	return box, said
}

func (c tipCard) lines() (out []tipLine) {
	for _, l := range slices.Concat(c.parts...) {
		if len(l.pair) == 0 {
			l.pair = []tipLine{l}
		}
		out = append(out, l.pair...)
	}
	return out
}

// cardTexts are all the words of a card, a line for each of its lines.
func cardTexts(c tipCard) string {
	var out []string
	for _, l := range c.lines() {
		out = append(out, strings.Join(slices.DeleteFunc([]string{l.name, l.value, l.at, l.lead + l.text}, func(s string) bool { return s == "" }), " "))
	}
	return strings.Join(out, "\n")
}

// checkCard checks that a card has its icons, and what one hears who does not
// see it.
func checkCard(t *testing.T, name string, c tipCard, about string) {
	t.Helper()
	if c.about != about {
		t.Errorf("%s: a reader hears %q, not %q", name, c.about, about)
	}
	for _, l := range c.lines() {
		if l.icon != "" && iconFile("ui/"+l.icon) == nil {
			t.Errorf("%s: no icon %q", name, l.icon)
		}
	}
}

func tipLineNames(c tipCard) string {
	var names []string
	for _, l := range c.lines() {
		names = append(names, l.name)
	}
	return strings.Join(names, " ")
}

// A card with too little room gets closer together. Then it loses the lines that
// matter least, from the last one up, and never its first or one that is to stay.
func TestACardStaysWithinItsRoom(t *testing.T) {
	c := tipCard{width: worthCardWide}
	c.add(tipLine{name: "first"}, tipLine{name: "spare", rank: tipSpare})
	c.add(tipLine{name: "a"}, tipLine{name: "stays", rank: tipKept}, tipLine{name: "b"})
	c.add(tipLine{name: "source", rank: tipKept})
	tall := c.height()
	if got := c.within(tall); got.fit != 0 || got.height() != tall {
		t.Error("a card with room for it changes")
	}
	if got := c.within(tall - 1); got.fit != 1 || tipLineNames(got) != tipLineNames(c) {
		t.Errorf("a card that is closer together has room for all: %+v", got)
	}
	want := []string{"first spare a stays b source", "first a stays b source", "first a stays source", "first stays source"}
	for room := tall; room > 0; room-- {
		got := c.within(room)
		if said := tipLineNames(got); said != want[0] {
			if want = want[1:]; len(want) == 0 || said != want[0] {
				t.Fatalf("%q with room for %v", said, room)
			}
		}
		if got.height() > room && len(want) > 1 {
			t.Errorf("%v high in %v", got.height(), room)
		}
	}
	if len(want) != 1 {
		t.Error("never dropped: ", want)
	}
	if c.fit != 0 || tipLineNames(c) != "first spare a stays b source" {
		t.Error("the card itself has changed")
	}
}

// A card goes to the side with more room as it is, and a snug one gets smaller to
// stay on its own as long as what matters fits there.
func TestASnugCardStaysOnItsSide(t *testing.T) {
	const far = 400
	c := tipCard{width: worthCardWide}
	c.add(tipLine{name: "first"}, tipLine{name: "a"}, tipLine{name: "stays", rank: tipKept})
	least := c.within(0).height()
	if got := c.beside(least, far); got.height() != c.height() {
		t.Error("the card is smaller than the other side has room for")
	}
	c.snug = true
	if got := c.beside(least, far); got.height() != least {
		t.Errorf("%v high beside %v", got.height(), least)
	}
	if got := c.beside(least-1, far); got.height() != c.height() {
		t.Error("the card is small on the other side too")
	}
}

// A card is as tall as it says, in each of the fits.
func TestACardIsAsTallAsItSays(t *testing.T) {
	c := tipCard{width: worthCardWide}
	c.add(tipLine{pair: []tipLine{{icon: "request", name: "a", value: "1"}, {name: "b", value: "2"}}})
	c.add(tipLine{icon: "local", name: "c", value: "3"}, tipLine{name: strings.Repeat("a long name ", 9), value: "4"})
	c.add(tipNote(strings.Repeat("some words of a note ", 9)), tipLine{lead: "So. ", text: "it is"})
	for fit := range tipFits {
		c.fit = fit
		tt := ui.NewTester(func() {
			box := ui.Column().Label("card")
			box.Children(func() { c.draw(box) })
		}, 600, 600)
		defer tt.Close()
		tt.Frame()
		if at, _ := tt.AccessNamed("card"); at.Bounds.H != c.height() {
			t.Errorf("%d: %v high, not %v", fit, at.Bounds.H, c.height())
		}
	}
}

// What there is to hear is there once, also where there is no card.
func TestACardWithNothingOnItIsAPlainTip(t *testing.T) {
	tt := ui.NewTester(func() {
		tipCard{about: "a tip", width: worthCardWide}.over(ui.Row().Label("a row").Style(s.Size(80, 20)), pnTipBelow)
	}, 300, 300)
	defer tt.Close()
	row, _ := tt.AccessNamed("a row")
	if _, said := checkTip(t, "plain", tt, row.Bounds, ui.Rect{W: 300, H: 300}); row.Description != "a tip" || !slices.Equal(said, []string{"a tip"}) {
		t.Errorf("%q, and a reader hears %q", said, row.Description)
	}
}

// ---- what is left ----

func readWindow(client, sub, origin string, minutes int64, reset time.Duration) meter.Window {
	left := 34.
	return meter.Window{
		Client: client, Subscription: sub, Account: "a", Pool: "codex", Origin: origin, Remaining: &left,
		Minutes: minutes, AsOf: overviewNow.Add(-time.Minute), Reset: overviewNow.Add(reset),
	}
}

// riskyWindow may run out a day before it comes back.
func riskyWindow() meter.Window {
	w := readWindow("codex", "chatgpt", "codex_log", weeklyWindowMinutes, 74*time.Hour)
	end := overviewNow.Add(48 * time.Hour)
	w.Risk, w.Exhaust, w.Key = true, &end, "a key"
	return w
}

// mutedPool is a window with all that its card can say beside the times.
func mutedPool() meter.Window {
	w := readWindow("codex", "chatgpt", "codex_log", 300, 26*time.Hour)
	w.Pool, w.Muted = "spark", true
	return w
}

func TestAWindowCardHasTheWholeOfEachTime(t *testing.T) {
	calm := readWindow("opencode", "opencode-go", "go_usage", weeklyWindowMinutes, 13*24*time.Hour)
	calm.AsOf = overviewNow.Add(-40 * time.Hour)
	old, ended, unknown, waits := riskyWindow(), riskyWindow(), riskyWindow(), riskyWindow()
	old.Stale, old.Reason = true, "window_unreported"
	ended.Reset = overviewNow.Add(-time.Minute)
	unknown.Reset = time.Time{}
	waits.Stale, waits.Reason = true, "awaiting_reset_observation"
	full := readWindow("codex", "chatgpt", "codex_rpc", 300, 0)
	all := 100.
	full.Reset, full.Remaining = time.Time{}, &all
	nameless := readWindow("codex", "chatgpt", "", 300, time.Hour)
	for name, c := range map[string]struct {
		w      meter.Window
		zh, en string
	}{
		"calm":        {calm, "重置 1 月 4 日 周一 16:15\nOpenCode Go 12 月 21 日 00:15 读取", "Resets Mon, Jan 4 at 16:15\nOpenCode Go Read Dec 21 at 00:15"},
		"at risk":     {riskyWindow(), "预计用完 12 月 24 日 周四 16:15\n重置 12 月 25 日 周五 18:15\n比重置早约 26 小时\nCodex 日志 今天 16:14 读取", "May run out Thu, Dec 24 16:15\nResets Fri, Dec 25 18:15\n~26h before reset\nCodex log Read today at 16:14"},
		"old":         {old, "重置 12 月 25 日 周五 18:15\n已停止上报\nCodex 日志 今天 16:14 读取", "Resets Fri, Dec 25 at 18:15\nNo longer reported\nCodex log Read today at 16:14"},
		"ended":       {ended, "重置 已重置\nCodex 日志 今天 16:14 读取", "Resets Has reset\nCodex log Read today at 16:14"},
		"unknown":     {unknown, "预计用完 12 月 24 日 周四 16:15\n重置 时间未知\nCodex 日志 今天 16:14 读取", "May run out Thu, Dec 24 16:15\nResets Unknown\nCodex log Read today at 16:14"},
		"not started": {full, "重置 未开始\nCodex 今天 16:14 读取", "Resets Not started\nCodex Read today at 16:14"},
		"waiting":     {waits, "重置 时间未知\n等待重置后的数据\nCodex 日志 今天 16:14 读取", "Resets Unknown\nWaiting for a reading after the reset\nCodex log Read today at 16:14"},
		"a pool":      {mutedPool(), "重置 明天 12 月 23 日 18:15\n额度池 spark\n已关闭提醒\nCodex 日志 今天 16:14 读取", "Resets Tomorrow, Dec 23 at 18:15\nQuota pool spark\nMuted\nCodex log Read today at 16:14"},
		"no source":   {nameless, "重置 今天 17:15\n今天 16:14 读取", "Resets Today at 17:15\nRead today at 16:14"},
	} {
		eachLanguage(t, func(bool) {
			a := buildWindowAllowance(c.w).settled(overviewNow)
			card := pnWindowCard(a, overviewNow)
			if got, want := cardTexts(card), Say(c.zh, c.en); got != want {
				t.Errorf("%s: %q, want %q", name, got, want)
			}
			checkCard(t, name, card, pnWindowTip(a, overviewNow))
			if strings.Contains(card.about, " ·  · ") {
				t.Errorf("%s: a reader hears of nothing between two dots: %q", name, card.about)
			}
			for _, l := range card.lines() {
				if l.warns != (l.icon == "warning") {
					t.Errorf("%s: %q warns: %v", name, l.name, l.warns)
				}
			}
		})
	}
	for origin := range windowOriginLabels {
		if windowSources[origin].icon == "" {
			t.Error("no icon for the readings of", origin)
		}
	}
}

func TestAReadingCardHasTheWholeTime(t *testing.T) {
	naming(t, acme())
	ended, old := budgetOf(32, 100), balanceOf(0, "CNY")
	ended.Reset = overviewNow.Add(-time.Minute)
	old.Stale, old.Reason = true, "adapter_disabled"
	for name, c := range map[string]struct {
		o    index.ObservationView
		want string
	}{
		"a budget":         {budgetOf(95, 100), "预算 剩余 5%\n重置 明天 12 月 23 日 18:15"},
		"it started again": {ended, "预算\n重置 已重置"},
		"a balance":        {balanceOf(12.4, "USD"), "余额"},
		"an old balance":   {old, "余额 剩余 0%\n适配器已停用"},
		"resets":           {inventoryOf(3, overviewNow.Add(80*time.Hour), overviewNow.Add(90*time.Minute)), "重置机会\n最早到期 今天 17:45"},
	} {
		r := newReading(c.o, overviewNow)
		card := r.card(overviewNow)
		if got := cardTexts(card); got != c.want+"\n艾克米终端 "+tipRead(c.o.AsOf, overviewNow) {
			t.Errorf("%s: %q", name, got)
		}
		checkCard(t, name, card, r.tip(overviewNow))
	}
}

// A pool of any name leaves the times whole, and is cut only for the eye.
func TestTheNameOfAPoolIsCut(t *testing.T) {
	w := mutedPool()
	w.Pool = strings.Repeat("a-pool-with-a-long-name-", 4)
	a := buildWindowAllowance(w).settled(overviewNow)
	card := pnWindowCard(a, overviewNow)
	tt := ui.NewTester(func() { card.over(ui.Row().Label("a row").Style(s.Size(300, 20)), pnTipBelow) }, 336, 336)
	defer tt.Close()
	row, _ := tt.AccessNamed("a row")
	box, said := checkTip(t, "a pool", tt, row.Bounds, ui.Rect{W: 336, H: 336})
	if box.H != card.height() || !slices.Contains(said, tipMoment(a.Reset, overviewNow)) || !strings.Contains(row.Description, w.Pool) {
		t.Errorf("%v high, with %q, and a reader hears %q", box.H, said, row.Description)
	}
}

// The card may have no room for the pool, so the row of the only one names it.
func TestTheNameOfAPoolIsInItsRow(t *testing.T) {
	for pool, want := range map[string]int{"spark": 1, "codex": 0, "main": 0} {
		w := mutedPool()
		w.Pool = pool
		v := NewScreen(Selection{}, index.Report{Windows: []meter.Window{w}}, overviewNow)
		if texts := openGlance(t, v, 200).Texts(); count(texts, pool) != want {
			t.Errorf("%s: %q", pool, texts)
		}
	}
}

// ---- the panel ----

// panelRows are the names of what a panel has a row for, and what the tip of each
// has to say in any case.
func panelRows(v *Screen) (names []string, musts [][]string) {
	for _, a := range glanceAccounts(pnAccounts(v), overviewNow) {
		for _, w := range a.windows {
			must := []string{Say("重置", "Resets"), tipRead(w.AsOf, overviewNow)}
			if w.Risk && !w.Stale {
				must = append(must, Say("预计用完", "May run out"), tipClock(w.Exhaust), tipClock(w.Reset))
			}
			names, musts = append(names, pnWindowLabel(w, overviewNow)), append(musts, must)
		}
		for _, r := range a.readings {
			must := []string{readingKinds[r.Kind].name.String(), tipRead(r.AsOf, overviewNow)}
			if at := r.nextAt(overviewNow); !at.IsZero() {
				must = append(must, tipMoment(at, overviewNow))
			}
			names, musts = append(names, r.about(overviewNow)), append(musts, must)
		}
	}
	return names, musts
}

// The panel is as high as what it holds. A tip stays inside it and hides nothing
// of its own row, the forecast included. That of the last row hides no other
// either, and says what matters however little room there is.
func TestTheTipsOfThePanelLeaveTheRowsInSight(t *testing.T) {
	naming(t, acme())
	calm, short := readWindow("codex", "chatgpt", "codex_log", weeklyWindowMinutes, 13*24*time.Hour), readWindow("codex", "chatgpt", "codex_log", 300, 3*time.Hour)
	old, other, waits, pool := calm, riskyWindow(), riskyWindow(), riskyWindow()
	old.Stale, old.Reason, other.Account = true, "window_unreported", "b"
	waits.Stale, waits.Reason = true, "awaiting_reset_observation"
	pool.Pool, pool.Muted = strings.Repeat("a-pool-", 10), true
	spent := budgetOf(95, 100)
	spent.Stale, spent.Reason = true, "invalid_protocol"
	inventory := inventoryOf(3, overviewNow.Add(80*time.Hour))
	for name, r := range map[string]index.Report{
		"calm":              {Windows: []meter.Window{calm}},
		"at risk":           {Windows: []meter.Window{riskyWindow()}},
		"old":               {Windows: []meter.Window{old}},
		"waiting":           {Windows: []meter.Window{waits}},
		"a pool":            {Windows: []meter.Window{pool}},
		"a muted pool":      {Windows: []meter.Window{mutedPool()}},
		"two":               {Windows: []meter.Window{short, calm}},
		"two, one at risk":  {Windows: []meter.Window{short, riskyWindow()}},
		"two accounts":      {Windows: []meter.Window{riskyWindow(), other}},
		"many":              {Windows: []meter.Window{short, riskyWindow(), other, readWindow("opencode", "opencode-go", "go_usage", 300, time.Hour)}},
		"a budget":          {Observations: []index.ObservationView{budgetOf(95, 100)}},
		"an old budget":     {Observations: []index.ObservationView{spent}},
		"resets":            {Observations: []index.ObservationView{inventory}},
		"budget and resets": {Observations: []index.ObservationView{budgetOf(95, 100), inventory}},
	} {
		r.Catalog = acme()
		eachLanguage(t, func(en bool) {
			v := NewScreen(Selection{}, r, overviewNow)
			window := ui.Rect{W: GlanceWidth, H: panelEnd(t, openGlance(t, v, 1200))}
			names, musts := panelRows(v)
			for i := range names {
				at := fmt.Sprintf("%s, English %v, row %d", name, en, i)
				tt := openGlance(t, v, window.H)
				var rows []spot
				for _, other := range names {
					found, ok := tt.AccessNamed(other)
					if !ok || found.Description == "" {
						t.Fatalf("%s: a reader hears %+v", at, found)
					}
					rows = append(rows, spot{other, found.Bounds})
				}
				box, said := checkTip(t, at, tt, rows[i].Rect, window)
				for _, must := range musts[i] {
					if !slices.Contains(said, must) {
						t.Errorf("%s: no %q in %q", at, must, said)
					}
				}
				hides := rows[i : i+1]
				if i == len(rows)-1 {
					hides = rows
				}
				for _, row := range hides {
					if box.Y < row.Y+row.H && box.Y+box.H > row.Y {
						t.Errorf("%s: the tip at %v hides %q at %v", at, box, row.name, row.Rect)
					}
				}
			}
		})
	}
}

// New readings every minute leave the tip of the only row where it is, though each
// time the row is a new one.
func TestTheTipOfTheOnlyRowStaysBelowIt(t *testing.T) {
	read := func(left float64) *Screen {
		w := riskyWindow()
		w.Remaining = &left
		return NewScreen(Selection{}, index.Report{Windows: []meter.Window{w}}, overviewNow)
	}
	draw := func(v *Screen) { Glance(v, "", func() {}) }
	v := read(34)
	window := ui.Rect{W: GlanceWidth, H: panelEnd(t, openGlance(t, v, 1200))}
	w := openIn(t, v, draw, window)
	names, _ := panelRows(v)
	row, _ := w.AccessNamed(names[0])
	first, _ := checkTip(t, "at first", w.Tester, row.Bounds, window)
	for left := 33.; left > 30; left-- {
		w.view.Set(read(left))
		for frame := range 30 {
			w.Frame()
			if box, _, ok := shownTip(w.Tester); !ok || box != first {
				t.Fatalf("with %v left, at frame %d, the tip is at %v and not at %v", left, frame, box, first)
			}
		}
	}
}
