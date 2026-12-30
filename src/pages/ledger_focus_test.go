package pages

import (
	"slices"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// inkIn counts the points of a box that are of a colour.
func inkIn(tt *ui.Tester, box ui.Rect, ink s.Color) int {
	n, img := 0, tt.Image()
	for y := int(box.Y); y < int(box.Y+box.H); y++ {
		for x := int(box.X); x < int(box.X+box.W); x++ {
			if near(img.RGBAAt(x, y), plain(ink)) {
				n++
			}
		}
	}
	return n
}

// litPlans are those whose line shows in its own colour.
func litPlans(t *testing.T, tt *ui.Tester) (lit []string) {
	t.Helper()
	chart, ok := tt.Find("本期各订阅的额度使用比例")
	if !ok {
		t.Fatal("no chart", tt.Texts())
	}
	chart.X, chart.W, chart.H = chart.X+pnAxisRoom, chart.W-pnAxisRoom, pnModelPlot
	for _, sub := range []string{"claude", "opencode-go"} {
		if inkIn(tt, chart, ledgerTone(sub)) > 0 {
			lit = append(lit, sub)
		}
	}
	return lit
}

// pairedLedger has two plans with a line, and one without.
func pairedLedger() *Screen {
	v := ledgerScreen()
	v.Ledger[2].Days = slices.Clone(v.Ledger[1].Days)
	for i := range v.Ledger[2].Days {
		v.Ledger[2].Days[i].Share *= 2
	}
	return v
}

// checkLit waits for the chart to come to rest, and compares its lit lines.
func checkLit(t *testing.T, tt *ui.Tester, when string, want ...string) {
	t.Helper()
	tt.Advance(time.Second)
	if got := litPlans(t, tt); !slices.Equal(got, want) {
		t.Errorf("%s: %q are lit, not %q", when, got, want)
	}
}

func TestAPlanUnderThePointerComesForward(t *testing.T) {
	w := openPage(t, pairedLedger())
	checkLit(t, w.Tester, "at rest", "claude", "opencode-go")
	w.MoveTo(ledgerRow(t, w.Tester, "Claude").Center())
	checkLit(t, w.Tester, "on the row", "claude")
	w.view.Set(pairedLedger())
	w.Frame()
	checkLit(t, w.Tester, "on the row as figures come in", "claude")
	w.MoveTo(away)
	checkLit(t, w.Tester, "off the row", "claude", "opencode-go")
}

func TestAClickOnAPlanIsolatesItsLine(t *testing.T) {
	const only, every = "仅 Claude · 再次点按显示全部", "各订阅的使用比例"
	v := pairedLedger()
	p := openOverview(t, v)
	settle(t, p.Tester)
	row := func() ui.Point { return ledgerRow(t, p.Tester, "Claude").Center() }
	p.ClickAt(row())
	p.MoveTo(away)
	checkLit(t, p.Tester, "after a click", "claude")
	if !p.HasExactText(only) || p.HasExactText(every) || len(p.went) != 0 {
		t.Errorf("%q, went to %+v", p.Texts(), p.went)
	}
	if rows := onPage(p.Tester); !slices.Contains(rows, "ChatGPT") || !slices.Contains(rows, "OpenCode Go") {
		t.Errorf("a click on the chart's plan filters the rows: %q", rows)
	}
	chart, _ := p.Find("本期各订阅的额度使用比例")
	p.MoveTo(ui.Point{X: scaleDays(chart, len(ledgerDays(v)), pnModelPlot).x(13), Y: chart.Y + 60})
	p.Advance(time.Second)
	if _, said, ok := shownTip(p.Tester); !ok || slices.ContainsFunc(said, func(one spot) bool { return one.name == "OpenCode Go" }) {
		t.Errorf("the day still tells of other plans: %v", said)
	}
	p.ClickAt(row())
	p.MoveTo(away)
	checkLit(t, p.Tester, "after the second click", "claude", "opencode-go")
	if !p.HasExactText(every) || p.HasExactText(only) {
		t.Errorf("%q", p.Texts())
	}
}

// A plan without a line says why, and leaves the table where it was.
func TestAPlanWithoutALineSaysSo(t *testing.T) {
	p := openOverview(t, pairedLedger())
	settle(t, p.Tester)
	before := ledgerRow(t, p.Tester, "ChatGPT")
	p.ClickAt(before.Center())
	p.Advance(time.Second)
	if after := ledgerRow(t, p.Tester, "ChatGPT"); !p.HasExactText("ChatGPT：额度数据不足，没有可画的比例") || after != before {
		t.Errorf("the row went from %v to %v: %q", before, after, p.Texts())
	}
}

// The keyboard isolates a plan and has them all back, across new figures. The
// legend is a single stop on its way.
func TestTheKeyboardIsolatesAPlan(t *testing.T) {
	forgetFocus(t)
	w := openPage(t, pairedLedger())
	on := func() ui.AccessInfo {
		for _, a := range w.AccessAll() {
			if a.Focused {
				return a
			}
		}
		return ui.AccessInfo{}
	}
	stops := 0
	for range 80 {
		w.Key(0, ui.KeyTab)
		if a := on(); a.Name == "Claude" && a.Bounds.X > pnSideWidth {
			if stops++; a.Bounds.H > legendKeyHeight {
				break
			}
		}
	}
	if stops != 2 {
		t.Fatalf("%d stops before the row of Claude", stops)
	}
	w.Key(0, ui.KeyEnter)
	checkLit(t, w.Tester, "after Enter", "claude")
	if !on().Checked {
		t.Error("the row does not say that it is on")
	}
	w.view.Set(pairedLedger())
	w.Frame()
	checkLit(t, w.Tester, "after new figures", "claude")
	if a := on(); a.Name != "Claude" || !a.Checked {
		t.Errorf("new figures move the focus to %+v", a)
	}
	w.Key(0, ui.KeySpace)
	checkLit(t, w.Tester, "after Space", "claude", "opencode-go")
}

// The legend does what a row does, and another page or filter begins with all.
func TestTheLegendIsolatesAPlanUntilTheFilterChanges(t *testing.T) {
	w := openPage(t, pairedLedger())
	key := func() ui.Point {
		for _, a := range w.AccessAll() {
			if a.Name == "OpenCode Go" && a.Role == ui.RoleButton && a.Bounds.X > pnSideWidth && a.Bounds.H == legendKeyHeight {
				return a.Bounds.Center()
			}
		}
		t.Fatal("no key", w.Texts())
		return ui.Point{}
	}
	w.ClickAt(key())
	w.MoveTo(away)
	checkLit(t, w.Tester, "after a click", "opencode-go")
	other := pairedLedger()
	other.Select.Subscription = "claude,opencode-go"
	w.view.Set(other)
	w.Frame()
	checkLit(t, w.Tester, "in another filter", "claude", "opencode-go")
}

func TestLedgerSaysWhatTheFilterLeavesOut(t *testing.T) {
	const money, link, count = "估值按 API 价格折算", "显示全部", "侧栏筛选"
	for picked, want := range map[Subs]struct{ has, not []string }{
		"":                       {[]string{money + "，实付按付款记录统计"}, []string{link, count}},
		"chatgpt":                {[]string{money}, []string{link, count, "实付"}},
		"google-ai-ultra":        {[]string{"本期没有 Google AI Ultra 的用量", link}, []string{count, money, "已用估值", "额度数据不足，暂时无法计算使用比例"}},
		"claude,google-ai-ultra": {[]string{"本期没有 Google AI Ultra 的用量", "已用估值"}, []string{link, count, "ChatGPT"}},
	} {
		v := ledgerScreen()
		v.Select.Subscription = picked
		names := onPage(openOverview(t, v).Tester)
		for _, text := range want.has {
			if !slices.Contains(names, text) {
				t.Errorf("%q: no %q in %q", picked, text, names)
			}
		}
		for _, text := range want.not {
			if slices.Contains(names, text) || text == count && namesAny(names, text) {
				t.Errorf("%q: %q in %q", picked, text, names)
			}
		}
	}
}

// A filter that leaves no plan is lifted on the page too, by the pointer and by
// the keyboard, in the same period.
func TestAnEmptyLedgerLeadsBackToAllPlans(t *testing.T) {
	forgetFocus(t)
	empty := func() *overviewPage {
		v := ledgerScreen()
		v.Select.Subscription, v.Select.BillingCycle = "google-ai-ultra", 1
		p := openOverview(t, v)
		settle(t, p.Tester)
		return p
	}
	for way, lift := range map[string]func(p *overviewPage){
		"a click": func(p *overviewPage) { press(t, p.Tester, "显示全部") },
		"Enter": func(p *overviewPage) {
			for range 80 {
				p.Key(0, ui.KeyTab)
				if slices.ContainsFunc(p.AccessAll(), func(a ui.AccessInfo) bool { return a.Focused && a.Name == "显示全部" }) {
					p.Key(0, ui.KeyEnter)
					return
				}
			}
		},
	} {
		p := empty()
		lift(p)
		if want := (Selection{Page: "economics", BillingCycle: 1}); len(p.went) != 1 || p.went[0] != want {
			t.Errorf("%s went to %+v, not %+v", way, p.went, want)
		}
	}
}
