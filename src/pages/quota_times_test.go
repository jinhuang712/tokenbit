package pages

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/tokenbit/src/index"
)

// atRisk is a window that may run out before it comes back, both so long from
// now.
func atRisk(a Allowance, ends, resets time.Duration) Allowance {
	a.Risk, a.Key = true, "key of "+a.name()
	a.Exhaust, a.Reset = overviewNow.Add(ends), overviewNow.Add(resets)
	return a
}

// warned are the accounts of ultra and pairs with every kind of window: at risk,
// calm, old, and one that has started again.
func warned() []Allowance {
	pools, two := ultra(), pairs()
	pools[1] = atRisk(pools[1], 26*time.Hour, 75*time.Hour)
	pools[2] = atRisk(pools[2], 80*time.Minute, 4*time.Hour)
	two[2] = atRisk(two[2], 50*time.Hour, 147*time.Hour)
	over := stale(left("opencode", "opencode-go", "go", 300, 83), 30*time.Hour)
	over.Reset = time.Time{}
	return slices.Concat(two, pools, []Allowance{over, stale(left("opencode", "opencode-go", "go", 10080, 57), 30*time.Hour)})
}

// Every share says that it is what is left, on the overview and on the page of a
// plan, and one that nobody knows says nothing.
func TestEveryQuotaSaysThatItIsWhatIsLeft(t *testing.T) {
	eachLanguage(t, func(bool) {
		for sub, want := range map[Subs]int{"": 8, bothPlans: 3, "google-ai-ultra": 4, "claude": 2, "opencode-go": 1} { // of nine windows one has started again
			v := figuredScreen(warned())
			v.Select.Subscription = sub
			p, said := openOverview(t, v), 0
			for _, text := range p.Texts() {
				if text == Say("剩余", "left") {
					said++
				}
			}
			if said != want {
				t.Errorf("%q: %d shares say that they are left, not %d", sub, said, want)
			}
			if p.HasText(Say("当前剩余，不随时间范围变化", "Left now, whatever the range")) || !p.HasExactText(Say("当前额度", "Current quotas")) {
				t.Errorf("%q names the quotas otherwise: %q", sub, p.Texts())
			}
		}
	})
}

// Four windows beside each other leave the least room, with a warning and a bell
// in it.
func TestWarningsFitBesideEachOther(t *testing.T) {
	eachLanguage(t, func(bool) {
		for _, sub := range []Subs{"", "google-ai-ultra", "chatgpt"} {
			v := figuredScreen(warned())
			v.Select.Subscription = sub
			checkSmallest(t, "warnings of "+string(sub), v)
			tt := openAt(t, v, leastWidth, 1440, 1)
			for _, a := range pnAccounts(v) {
				for _, w := range a.windows {
					checkInWindow(t, tt, pnWindowLabel(w, v.Now))
				}
			}
		}
	})
}

// checkInWindow wants nothing that begins in a window to end outside of it.
func checkInWindow(t *testing.T, tt *ui.Tester, window string) {
	t.Helper()
	cell := widest(t, tt, window).Bounds
	for _, part := range tt.AccessAll() {
		box := part.Bounds
		if part.Role != ui.RoleNone && cell.Contains(ui.Point{X: box.X, Y: box.Y}) && box.X+box.W > cell.X+cell.W+.1 {
			t.Errorf("%q leaves the window %q", part.Name, window)
		}
	}
}

// A row has as much more room as its warnings take, and says so to the drag.
func TestRowsAreAsHighAsTheirWarnings(t *testing.T) {
	const line = pnWhenLine + pnWhenLead
	calm, risky := left("claude", "claude", "one", 300, 40), atRisk(left("claude", "claude", "one", 10080, 40), time.Hour, 5*time.Hour)
	unknown, old := risky, stale(risky, time.Hour)
	unknown.Reset = time.Time{}
	for name, c := range map[string]struct {
		windows []Allowance
		want    float32
	}{
		"calm": {[]Allowance{calm}, pnQuotaRow}, "at risk": {[]Allowance{calm, risky}, pnQuotaRow + line},
		"no reset": {[]Allowance{unknown, calm}, pnQuotaRow + line}, "old": {[]Allowance{old}, pnQuotaRow},
	} {
		if got := (pnAccount{windows: c.windows}).rowHeight(); got != c.want {
			t.Errorf("%s: a row of %v, not %v", name, got, c.want)
		}
	}
	v := figuredScreen(warned())
	tt := openAt(t, v, WindowWidth, 1440, 1) // with all of the accounts in sight
	accounts := pnAccounts(v)
	stands, first := pnQuotaStands(accounts), widest(t, tt, pnWindowLabel(accounts[0].windows[0], v.Now)).Bounds.Y
	for i, a := range accounts {
		for _, w := range a.windows {
			box := widest(t, tt, pnWindowLabel(w, v.Now)).Bounds
			if !nearPt(box.Y-first, stands[i].y) {
				t.Errorf("%s stands at %v, not at %v", w.name(), box.Y-first, stands[i].y)
			}
			if foot := stands[i].y + stands[i].height - (pnQuotaRow - pnSmallSquare.width() - pnCellGap - pnWhenLine); box.Y-first+box.H > foot+.1 {
				t.Errorf("%s ends at %v, below its row at %v", w.name(), box.Y-first+box.H, foot)
			}
		}
	}
}

// Rows of several heights trade places under the pointer.
func TestAccountsWithWarningsAreDragged(t *testing.T) {
	v := four()
	for _, i := range []int{0, 2} {
		v.Windows[i] = atRisk(v.Windows[i], 26*time.Hour, 75*time.Hour)
	}
	w := openQuotas(t, v, NewAccountOrder(nil, nil), windowSize, 1)
	w.wants(t, "one three two four five")
	w.drag(t, "four", "one", -5)
	settle(t, w.Tester)
	w.wants(t, "four one three two five")
	w.drag(t, "one", "two", pastRow)
	settle(t, w.Tester)
	w.wants(t, "four three two one five")
	stands := map[string]float32{"four": 0, "three": 64, "two": 144, "one": 208}
	for name, y := range stands {
		if got := w.at(t, name).Y - w.at(t, "four").Y; !nearPt(got, y) {
			t.Errorf("%s stands at %v, not at %v", name, got, y)
		}
	}
}

// The bell that mutes is a button, and what is muted has none.
func TestTheBellTellsMutingFromMuted(t *testing.T) {
	loud := atRisk(left("codex", "chatgpt", "one", 10080, 20), 26*time.Hour, 75*time.Hour)
	muted, bare, old := loud, loud, stale(loud, time.Hour)
	muted.Key, muted.Note = "", "已关闭提醒"
	bare.Key, old.Key, old.Note = "", "", "已停止上报"
	for name, c := range map[string]struct {
		window       Allowance
		button, said bool
	}{"loud": {loud, true, false}, "muted": {muted, false, true}, "nothing to mute": {bare, false, false}, "old": {old, false, false}} {
		eachLanguage(t, func(bool) {
			for _, sub := range []Subs{"", "chatgpt"} {
				v := figuredScreen([]Allowance{c.window})
				v.Select.Subscription = sub
				p := openOverview(t, v)
				_, button := p.AccessByRole(ui.RoleButton, Say("本次不再提醒", "Mute this warning"))
				if _, said := p.AccessNamed(Say("已关闭提醒", "Warning muted")); button != c.button || said != c.said {
					t.Errorf("%s, %q: a button %v and a status %v", name, sub, button, said)
				}
			}
		})
	}
}

// The figures and the chart of the range are in sight in the smallest window. The
// accounts stand below everything else, and their number moves nothing.
func TestTheOverviewBeginsWithItsFigures(t *testing.T) {
	forgetScroll(t)
	four := append(pairs(), left("opencode", "opencode-go", "go", 300, 83), left("antigravity-cli", "google-ai-ultra", "agy", 300, 95))
	for _, picked := range []Subs{"", bothPlans, everyPlan} {
		var first []ui.Rect
		for _, windows := range [][]Allowance{nil, pairs(), four, warned()} {
			v := figuredScreen(windows)
			v.Select.Subscription = picked
			p := openOverview(t, v)
			settle(t, p.Tester)
			var stands []ui.Rect
			for _, name := range []string{"16.72B", "每小时用量", "近 24 小时每小时用量，今天最高 12/22 09:00 150.0M", "活跃度", "近一年活跃度，67 天有用量"} {
				box, ok := p.Find(name)
				if !ok {
					t.Fatal("no", name, p.Texts())
				}
				stands = append(stands, box)
			}
			if first == nil {
				first = stands
			}
			if !slices.Equal(stands, first) {
				t.Errorf("%q: %d windows move the page from %v to %v", picked, len(windows), first, stands)
			}
			if chart := stands[2]; chart.Y+chart.H > 665 {
				t.Error("the chart of the range is not in sight", chart)
			}
			year := stands[len(stands)-1]
			title, ok := p.Find("当前额度")
			if !ok || title.Y < year.Y+year.H {
				t.Errorf("%q: the quotas begin at %v, and the year ends at %v", picked, title.Y, year.Y+year.H)
			}
			for _, a := range pnAccounts(v) {
				if box, ok := p.Find(pnWindowLabel(a.windows[0], v.Now)); !ok || box.Y < title.Y+title.H {
					t.Errorf("%q: %s is at %v, and the quotas begin at %v", picked, a.sub, box, title)
				}
			}
		}
	}
}

// How long before its reset a window runs out is a line on the page of its plan.
// The rows of an overview leave it to the tip, which says it on both.
func TestTheRowsLeaveTheLeadToTheTip(t *testing.T) {
	forgetScroll(t)
	a := atRisk(left("codex", "chatgpt", "one", 10080, 20), 26*time.Hour, 75*time.Hour)
	eachLanguage(t, func(bool) {
		lead := Say("比重置早约 2 天", "~2d before reset")
		for _, sub := range []Subs{"", bothPlans, "chatgpt"} {
			v := figuredScreen([]Allowance{a})
			v.Select.Subscription = sub
			tt := openAt(t, v, WindowWidth, 1440, 1)
			if tt.HasExactText(lead) != (sub.One() != "") {
				t.Errorf("%q: the lead is not where it belongs: %q", sub, tt.Texts())
			}
			for _, line := range []string{Say("周五", "resets Fri"), Say("预计明天", "runs out ~tomorrow")} {
				if !tt.HasExactText(line) {
					t.Errorf("%q: no %q in %q", sub, line, tt.Texts())
				}
			}
			cell := widest(t, tt, pnWindowLabel(a, v.Now))
			if !strings.Contains(cell.Description, lead) {
				t.Errorf("%q: a reader hears %q", sub, cell.Description)
			}
			_, said := checkTip(t, string(sub), tt, cell.Bounds, ui.Rect{W: WindowWidth, H: 1440})
			if !slices.Contains(said, lead) {
				t.Errorf("%q: the tip says %q", sub, said)
			}
		}
	})
}

// The page of a plan names the range that its usage is for, and an overview only
// where there is none. A range without usage is told from a computer without any.
func TestTheUsageNamesItsRange(t *testing.T) {
	month := timeRange{Period: periodMonth}

	for _, c := range []struct {
		sel    Selection
		zh, en string
	}{
		{Selection{}, "今天用量", "Usage · Today"}, {Selection{timeRange: lastDays(7)}, "近 7 天用量", "Usage · Last 7 days"},
		{Selection{Subscription: "claude", timeRange: lastDays(7)}, "近 7 天用量", "Usage · Last 7 days"},
		{Selection{Subscription: bothPlans, timeRange: lastDays(7)}, "近 7 天用量", "Usage · Last 7 days"},
		{Selection{timeRange: month}, "本账期用量", "Usage · This cycle"}, {Selection{timeRange: daySpanOf(-4, -4)}, "12/18 用量", "Usage · Dec 18"},
	} {
		eachLanguage(t, func(bool) {
			used, empty := usageRangeScreen(c.sel), usageRangeScreen(c.sel)
			empty.Total = stats{}
			if p := openOverview(t, used); p.HasExactText(Say(c.zh, c.en)) != (c.sel.Subscription.One() != "") || namesAny(p.Texts(), Say("最近记录", "Last recorded")) {
				t.Errorf("%+v: %q is not where it belongs in %q", c.sel, Say(c.zh, c.en), p.Texts())
			}
			want := Say(c.zh, c.en)
			if c.sel.Subscription.One() != "" {
				want = pnNoUsage(empty)
			}
			if p := openOverview(t, empty); !p.HasExactText(want) {
				t.Errorf("%+v: no %q in %q", c.sel, want, p.Texts())
			}
		})
	}
}

func usageRangeScreen(sel Selection) *Screen {
	at := sel.at(overviewNow)
	return &Screen{Select: sel, Found: found("claude"), Now: overviewNow, From: at.from, Until: at.until, Days: overviewDays(), Total: stats{Requests: 1}}
}

func TestLastUsageAroundAnEmptyRange(t *testing.T) {
	day := index.Midnight(overviewNow)
	quiet := usageRangeScreen(Selection{timeRange: daySpanOf(-1, -1)})
	quiet.Total, quiet.Days = stats{}, slices.Clone(quiet.Days)
	quiet.Days[len(quiet.Days)-2].Total = 0
	quiet.Days[len(quiet.Days)-1].Total = 0
	eachLanguage(t, func(bool) {
		for _, sub := range []Subs{"", bothPlans, "claude"} {
			quiet.Select.Subscription = sub
			p := openOverview(t, quiet)
			if sub.One() != "" {
				if !p.HasExactText(Say("12/21 未记录到 Claude 用量", "Dec 21: no recorded usage for Claude")) || !p.HasExactText(Say("·  最近记录 12/20", "·  Last recorded Dec 20")) || p.HasExactText(quiet.usageTitle()) || p.HasExactText(Say("模型", "Model")) {
					t.Error(sub, p.Texts())
				}
				continue
			}
			if !p.HasExactText(Say("最近记录 12/20", "Last recorded Dec 20")) || !p.HasExactText(Say("12/21 用量", "Usage · Dec 21")) || !p.HasExactText("—") {
				t.Error(sub, p.Texts())
			}
		}
	})
	quiet.Select.Subscription = ""
	if quiet.Days[len(quiet.Days)-1].Total = 5; lastUsed(quiet) != "最近记录 12/22" {
		t.Error("a day after the range is not told of:", lastUsed(quiet))
	}
	quiet.From, quiet.Until = day.Add(9*time.Hour), overviewNow
	if got := lastUsed(quiet); got != "" {
		t.Error("a part of a day that has usage says", got)
	}
}

// The words of a rough time keep to what an estimate knows.
func TestRoughTimes(t *testing.T) {
	for in, want := range map[time.Duration]words{
		20 * time.Second: {"1 分钟", "1m"}, 119 * time.Minute: {"119 分钟", "119m"}, 2 * time.Hour: {"2 小时", "2h"},
		35*time.Hour + 20*time.Minute: {"35 小时", "35h"}, 36 * time.Hour: {"1.5 天", "1.5d"}, 97 * time.Hour: {"4 天", "4d"},
	} {
		eachLanguage(t, func(bool) {
			if got := roughTime(in); got != want.String() {
				t.Errorf("%v: %q, not %q", in, got, want)
			}
		})
	}
	if tip := strings.Join([]string{pnWindowLabel(atRisk(left("claude", "claude", "one", 300, 40), time.Hour, 5*time.Hour), overviewNow)}, ""); !strings.Contains(tip, "1 小时后可能用完") || !strings.Contains(tip, "今天 21:15重置") {
		t.Error("a reader hears", tip)
	}
}

func TestPlanKeepsYesterdaysHoursWhenTodayIsEmpty(t *testing.T) {
	v := usageRangeScreen(Selection{Subscription: "claude"})
	v.Total = stats{}
	v.Days[len(v.Days)-1].Total = 0
	v = charted(v)
	v.Usage[0].Total = 173
	if !v.Usage[0].At.Before(v.From) {
		t.Fatal("missing the part of yesterday in today's plot")
	}
	p := openOverview(t, v)
	if !p.HasExactText(v.usageTitle()) || p.HasExactText(pnNoUsage(v)) {
		t.Error(p.Texts())
	}
}
