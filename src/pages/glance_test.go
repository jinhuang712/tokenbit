package pages

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/tokenbit/src/quota"
)

func TestGlanceKeepsTheAccountsReadWithinADay(t *testing.T) {
	ended := stale(left("claude-desktop", "claude", "one", 300, 100), 16*time.Hour)
	ended.Reset = time.Time{}
	kept := stale(left("claude-desktop", "claude", "one", 10080, 47), 16*time.Hour)
	reset := left("codex", "chatgpt", "a", 300, 1)
	reset.Reset = overviewNow.Add(-time.Minute)
	v := &Screen{Now: overviewNow, Windows: []Allowance{
		ended, kept, reset, left("codex", "chatgpt", "a", 10080, 8),
		stale(left("codex", "chatgpt", "b", 10080, 85), 6*24*time.Hour),
	}}
	got := glanceAccounts(pnAccounts(v), overviewNow)
	if len(got) != 2 || got[0].sub != "chatgpt" || got[1].sub != "claude" {
		t.Fatal(got)
	}
	for _, a := range got {
		if len(a.windows) != 2 || !a.windows[0].Ended || a.windows[1].Ended {
			t.Fatal("a window that has started again keeps its place", a.windows)
		}
	}
	v.Windows = []Allowance{ended}
	if got = glanceAccounts(pnAccounts(v), overviewNow); len(got) != 0 {
		t.Fatal("kept an account of which nothing is known", got)
	}
}

func TestGlanceSaysWhyAReadingIsOld(t *testing.T) {
	ended := stale(left("claude-desktop", "claude", "one", 300, 100), 21*time.Hour)
	ended.Reset = time.Time{}
	v := &Screen{Now: overviewNow, Windows: []Allowance{ended, stale(left("claude-desktop", "claude", "one", 10080, 23), 21*time.Hour)}}
	check := func(code string) quota.State {
		return quota.State{Client: "claude", Subscription: "claude", Enabled: true, Code: code}
	}
	for _, tc := range []struct {
		states []quota.State
		want   string
	}{
		{nil, "未开启额度查询"},
		{[]quota.State{check("relay_missing")}, "状态栏尚未接入 Tokenbit"},
		{[]quota.State{check("relay_stale")}, "等待 Claude Code 的下一次回复"},
		{[]quota.State{check("claude_cache_stale")}, "在 Claude Code 中打开 /usage 更新额度"},
	} {
		v.Quota = tc.states
		tt := ui.NewTesterWith(func() { Glance(v, "", func() {}) }, GlanceWidth, 200, ui.TesterOptions{Now: overviewNow})
		texts := tt.Texts()
		for _, want := range []string{"5 小时额度", "—", "已重置", "每周额度", "23", tc.want} {
			if !slices.Contains(texts, want) {
				t.Errorf("no %q in %q", want, texts)
			}
		}
		if slices.Contains(texts, "100") {
			t.Error("the share of a window that has ended is unknown", texts)
		}
		tt.Close()
	}
}

func TestGlanceShowsQuotaTodayAndTheWayIn(t *testing.T) {
	pool := func(name string, minutes int64, percent float64) Allowance {
		a := left("antigravity-cli", "google-ai-ultra", "agy", minutes, percent)
		a.Pool = name
		return a
	}
	risk := left("codex", "chatgpt", "a", 10080, 8)
	risk.Risk, risk.Exhaust = true, overviewNow.Add(14*time.Hour)
	usd := 971.4
	v := &Screen{
		Now: overviewNow, Total: stats{Token: 1_853_180_461, Requests: 10, Priced: 9, USD: &usd},
		Windows: []Allowance{risk, pool("gemini", 300, 88), pool("gemini", 10080, 11), pool("claude-gpt", 300, 100), pool("claude-gpt", 10080, 83)},
	}
	opened := 0
	tt := ui.NewTesterWith(func() { Glance(v, "", func() { opened++ }) }, GlanceWidth, 480, ui.TesterOptions{Now: overviewNow})
	t.Cleanup(tt.Close)
	texts := tt.Texts()
	for _, want := range []string{"ChatGPT", "8", "Google AI Ultra", "88", "11", "100", "83", "今天", "1.85B", "$971", "+"} {
		if !slices.Contains(texts, want) {
			t.Errorf("no %q in %q", want, texts)
		}
	}
	if n := strings.Count(strings.Join(texts, "\n"), "12 月 23 日 周三重置"); n != 5 {
		t.Error("a window may run out first, and still comes back when it said", n, texts)
	}
	if err := tt.Click("打开"); err != nil || opened != 1 {
		t.Fatal("the way in does nothing", err)
	}
}

// Dividers sit between accounts, not between the windows of one account.
func TestGlanceDividesAccountsNotPeriods(t *testing.T) {
	v := &Screen{
		Now: overviewNow,
		Windows: []Allowance{
			left("claude", "claude", "a", 300, 41),
			left("claude", "claude", "a", 10080, 36),
			left("codex", "chatgpt", "b", 10080, 63),
		},
	}
	ruleAt := func(tt *ui.Tester, y float32) bool {
		strip := ui.Rect{X: glancePad, Y: y, W: glanceWide, H: 1}
		matched, _, _ := inks(tt.Image(), strip, plain(pnRule))
		return matched == int(glanceWide)
	}
	check := func(name string, tt *ui.Tester) {
		t.Helper()
		five, _ := tt.Find("5 小时额度")
		week, _ := tt.Find("每周额度")
		second, _ := tt.Find("ChatGPT")
		// Between the two windows of Claude: no divider line.
		for y := int(five.Y + five.H); y < int(week.Y); y++ {
			if ruleAt(tt, float32(y)) {
				t.Errorf("%s: found divider line between periods at y=%d", name, y)
			}
		}
		// Between Claude and ChatGPT: exactly one centered divider line.
		between := 0
		for y := int(second.Y) - glanceApart; y < int(second.Y); y++ {
			if ruleAt(tt, float32(y)) {
				between++
			}
		}
		if between != 1 {
			t.Errorf("%s: found %d divider line(s) between accounts, want 1", name, between)
		}
	}
	check("static", openGlance(t, v, 400))
	view := ui.NewSignal(v)
	tt := ui.NewTesterWith(func() {
		GlancePanel(view, func() string { return "" }, func() {}, NewAccountOrder(nil, nil))
	}, GlanceWidth, 400, ui.TesterOptions{Now: overviewNow})
	t.Cleanup(tt.Close)
	settle(t, tt)
	check("draggable", tt)
}

func TestGlanceSaysWhyItIsEmpty(t *testing.T) {
	for _, c := range []struct {
		v             *Screen
		trouble, want string
	}{
		{want: "正在读取本机用量…"},
		{v: &Screen{Now: overviewNow}, want: "24 小时内没有额度数据"},
		{trouble: "无法更新", want: "无法更新"},
	} {
		tt := ui.NewTesterWith(func() { Glance(c.v, c.trouble, func() {}) }, GlanceWidth, 120, ui.TesterOptions{Now: overviewNow})
		if texts := tt.Texts(); !slices.Contains(texts, c.want) || !slices.Contains(texts, "打开") {
			t.Error(texts)
		}
		tt.Close()
	}
}

// The panel is made anew under a resting pointer too, and keeps its tip.
func TestThePanelKeepsItsTip(t *testing.T) {
	used := func(left float64) *Screen {
		return &Screen{Now: overviewNow, Windows: []Allowance{{
			Subscription: "chatgpt", Account: "a", Pool: "codex", Minutes: 300, Remaining: &left,
			AsOf: overviewNow.Add(-time.Minute), Reset: overviewNow.Add(time.Hour), Origin: "a source",
		}}}
	}
	view := ui.NewSignal(used(40))
	tt := ui.NewTesterWith(func() {
		ui.Dynamic(func() { Glance(view.Get(), "", func() {}) })
	}, GlanceWidth, 200, ui.TesterOptions{Now: overviewNow})
	defer tt.Close()
	tt.Advance(time.Second)
	at, ok := tt.Find("40")
	if !ok {
		t.Fatal(tt.Texts())
	}
	tt.MoveTo(ui.Point{X: at.X + at.W/2, Y: at.Y + at.H/2})
	tt.Advance(time.Second)
	tip := func() bool { return strings.Contains(strings.Join(tt.Texts(), " "), "a source") }
	if !tip() {
		t.Fatal("no tip", tt.Texts())
	}
	view.Set(used(39))
	for frame := range 60 {
		tt.Frame()
		if !tip() {
			t.Fatal("the tip went at frame", frame, tt.Texts())
		}
	}
}

// The panel names the reset of an old reading too, and its age beside the
// account, or beside the window when the others are new.
func TestGlanceSaysWhenEachWindowComesBack(t *testing.T) {
	const day = 24 * time.Hour
	window := func(sub string, minutes int64, reset time.Duration) Allowance {
		a := left(sub, sub, "one", minutes, 40)
		if a.Reset = overviewNow.Add(reset); reset == 0 {
			a.Reset = time.Time{}
		}
		return a
	}
	month := window("opencode-go", 44640, 20*day)
	month.Length, month.Monthly = monthLength, true
	lone := stale(window("chatgpt", 300, 2*time.Hour+time.Minute), 3*time.Hour)
	full := window("claude", 300, 0)
	fullRem := 100.0
	full.Remaining = &fullRem
	for _, c := range []struct {
		name    string
		windows []Allowance
		zh, en  []string
		ages    int
	}{
		{"new", []Allowance{window("opencode-go", 300, 0), window("opencode-go", 10080, 3*day), month}, []string{"重置时间未知", "3 天", "每月额度", "20 天"}, []string{"Reset unknown", "3d", "Monthly limit", "20d"}, 0},
		{"unused full", []Allowance{full, window("claude", 10080, 3*day)}, []string{"未开始", "3 天"}, []string{"Not started", "3d"}, 0},
		{"old", []Allowance{stale(window("claude", 300, 0), 3*time.Hour), stale(window("claude", 10080, 3*day), 3*time.Hour)}, []string{"重置时间未知", "3 天"}, []string{"Reset unknown", "3d"}, 1},
		{"one of two is old", []Allowance{lone, window("chatgpt", 10080, 3*day)}, []string{"2 小时 1 分", "3 天"}, []string{"2h 1m", "3d"}, 1},
	} {
		eachLanguage(t, func(en bool) {
			want, age := c.zh, "3 小时前"
			if en {
				want, age = c.en, "3h ago"
			}
			tt := openGlance(t, &Screen{Now: overviewNow, Windows: c.windows}, 400)
			texts := tt.Texts()
			for _, one := range want {
				if !slices.Contains(texts, one) {
					t.Errorf("%s: no %q in %q", c.name, one, texts)
				}
			}
			if ages := count(texts, age); ages != c.ages {
				t.Errorf("%s: the age shows %d times: %q", c.name, ages, texts)
			}
			checkTexts(t, "the panel, "+c.name, tt, ui.TitleBar{})
		})
	}
}

func eachLanguage(t *testing.T, check func(en bool)) {
	t.Helper()
	was := inEnglish.Load()
	defer inEnglish.Store(was)
	for _, en := range []bool{false, true} {
		inEnglish.Store(en)
		check(en)
	}
}

func openGlance(t *testing.T, v *Screen, height float32) *ui.Tester {
	t.Helper()
	tt := ui.NewTesterWith(func() { Glance(v, "", func() {}) }, GlanceWidth, height, ui.TesterOptions{Now: v.Now})
	t.Cleanup(tt.Close)
	settle(t, tt)
	return tt
}

func count(texts []string, want string) (n int) {
	for _, text := range texts {
		if text == want {
			n++
		}
	}
	return n
}

// panelEnd is where the panel ends, below the line at its foot.
func panelEnd(t *testing.T, tt *ui.Tester) float32 {
	t.Helper()
	at, ok := tt.AccessNamed(Say("打开 Tokenbit", "Open Tokenbit"))
	if !ok || at.Offscreen {
		t.Fatal("the foot is gone")
	}
	return at.Bounds.Center().Y + GlanceFoot/2
}

// What does not fit hides its scroll bar at rest and shows it once the pointer
// comes over the list.
func TestHiddenQuotasShowAScrollBar(t *testing.T) {
	v := quotaScreen(Selection{}, 10, 30, 50, 70)
	full := panelEnd(t, openGlance(t, v, 1200))
	const account = glanceName + glanceGap + glanceRow + glanceApart
	hasBar := func(tt *ui.Tester, height float32) bool {
		margin := ui.Rect{X: GlanceWidth - glancePad + glanceLitX, W: glancePad - glanceLitX, H: height - GlanceFoot - 1}
		plainInk, _, _ := inks(tt.Image(), margin, plain(pnBase))
		return plainInk < int(margin.W)*int(margin.H)
	}
	for _, c := range []struct {
		height float32
		bar    bool
	}{{full, false}, {full - account, true}} {
		tt := openGlance(t, v, c.height)
		if hasBar(tt, c.height) {
			t.Errorf("a panel of %v, of %v in all, keeps a bar at rest", c.height, full)
		}
		tt.MoveTo(ui.Point{X: GlanceWidth / 2, Y: glancePad / 2})
		tt.Frame()
		if hasBar(tt, c.height) != c.bar {
			t.Errorf("a panel of %v, of %v in all, has a bar on hover is not %v", c.height, full, c.bar)
		}
	}
}

// Many accounts scroll above the line at the foot, which stays in view, also on
// a low screen. New figures leave them where they are, and a panel that opens
// again starts at its top.
func TestManyAccountsScrollInThePanel(t *testing.T) {
	five := func(first float64) *Screen {
		v := quotaScreen(Selection{}, first, 30, 50, 70, 90)
		for i := range v.Windows[:4] {
			five := left("codex", "chatgpt", v.Windows[i].Account, 300, 95)
			five.Risk, five.Exhaust = true, overviewNow.Add(time.Hour)
			v.Windows = append(v.Windows, five)
		}
		v.Windows[4] = stale(v.Windows[4], 5*time.Hour)
		return v
	}
	for _, height := range []float32{1200, 400} {
		w := scrolled{openIn(t, five(10), func(v *Screen) { Glance(v, "", func() {}) }, ui.Rect{W: GlanceWidth, H: height})}
		if got, want := panelEnd(t, w.Tester), min(height, glanceMost+1+GlanceFoot); !nearPt(got, want) {
			t.Errorf("a screen of %v has a panel of %v, not %v", height, got, want)
		}
		v := five(10)
		accounts, tops := pnAccounts(v), w.tops(t, accountNames)
		for i, a := range accounts {
			if y := glanceMoves.tables["accounts"]["account "+a.sub+"\x00"+a.id].y; !nearPt(tops[i]-tops[0], y) {
				t.Errorf("account %d stands at %v, not at %v", i, tops[i]-tops[0], y)
			}
		}
		w.Scroll(ui.Point{X: GlanceWidth / 2, Y: 200}, 0, 2000)
		settle(t, w.Tester)
		down := w.tops(t, accountNames)
		if last := down[4] + accounts[4].glanceHeight(whyOld(v, accounts[4])); down[0] >= tops[0] || last > panelEnd(t, w.Tester)-GlanceFoot {
			t.Errorf("the last account ends at %v, behind the foot", last)
		}
		w.view.Set(five(6))
		for range 40 {
			w.Frame()
			if got := w.tops(t, accountNames); !slices.Equal(got, down) {
				t.Fatal("new figures move the accounts", got, down)
			}
		}
		again := openGlance(t, five(6), height)
		if at, _ := again.Find(accountNames[0]); at.Y != tops[0] {
			t.Error("a panel opens scrolled", at.Y, tops[0])
		}
	}
}
