package pages

import (
	"bytes"
	"slices"
	"strings"
	"testing"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/tokenbit/src/index"
)

// touched is the last control of a name, since the page follows the sidebar.
func touched(t *testing.T, tt *ui.Tester, name string) ui.Rect {
	t.Helper()
	for _, a := range slices.Backward(tt.AccessAll()) {
		if (a.Role == ui.RoleButton || a.Role == ui.RoleSwitch) && strings.HasPrefix(a.Name, name) {
			return a.Bounds
		}
	}
	t.Fatal("no control", name, tt.Texts())
	return ui.Rect{}
}

// What a click changes tells the pointer from a press, at once, and lets go of
// both. What it does not change stays as it is.
func TestHoverAndPressShowWhereAClickDoesSomething(t *testing.T) {
	check := func(tt *ui.Tester, answers bool, names ...string) {
		t.Helper()
		settle(t, tt)
		for _, name := range names {
			box := touched(t, tt, name)
			look := func() []byte { return (&head{gatedWindow: &gatedWindow{Tester: tt}}).drawn(box) }
			tt.MoveTo(away)
			tt.Advance(2 * pnSoftTime)
			rests := look()
			tt.MoveTo(box.Center())
			lit := look()
			tt.Press(box.Center(), 0)
			down := look()
			tt.MoveTo(away)
			tt.Release(away) // which clicks nothing
			tt.Advance(2 * pnSoftTime)
			if bytes.Equal(rests, lit) == answers || bytes.Equal(lit, down) == answers || answers && bytes.Equal(rests, down) || !bytes.Equal(rests, look()) {
				t.Errorf("%s answers the pointer and a press: not %v, or it does not let go", name, answers)
			}
		}
	}
	v := sidebarScreen(Selection{Subscription: "chatgpt,google-ai-ultra"})
	v.Windows[0].Key = "one"
	forgetFocus(t)
	overview := openOverview(t, v)
	check(overview.Tester, true, "模型分析", "ChatGPT", "OpenCode Go", "清除全部订阅筛选", "近 7 天", "常用时间", "本次不再提醒")
	check(overview.Tester, false, "今天")
	check(configTester(t, configScreen()), true, "Claude")
	check(openGlance(t, &Screen{Now: overviewNow}, 200), true, "打开 Tokenbit")

	switches := configScreen()
	switches.Select, switches.From, switches.Until = Selection{}, index.Midnight(overviewNow), overviewNow
	check(openOverview(t, switches).Tester, true, "前往「配置」")
	check(openOverview(t, subscriptionScreen()).Tester, true, "订阅账本")

	w := openRange(t, Selection{timeRange: lastDays(7)})
	w.press(t, "常用时间")
	check(w.Tester, true, "常用时间", "昨天", "最近 7 天", "小时", "应用", "上一时段")
	check(w.Tester, false, "天")
	pnTime.quick.count.Set("0")
	check(w.Tester, false, "应用")
	w.press(t, "开始时间 ")
	check(w.Tester, true, "相对时间", "上个月", "12/20 ", "01:00")
	check(w.Tester, false, "具体时间")
}

// A line beside its logo marks a picked row, whatever the pointer does.
func TestPickedModelAndLedgerRowsKeepTheirLine(t *testing.T) {
	pnModelState.picked.Set(nil)
	t.Cleanup(func() { pnModelState.picked.Set(nil) })
	ledger := ledgerScreen()
	for _, c := range []struct {
		v             *Screen
		picked, other string
		first         float32
	}{{modelsScreen(t), "gpt-6.3-astra", "gemini-4-neon", pnModelPageRow}, {ledger, "Claude", "OpenCode Go", pnLedgerRow}} {
		tt := openOverview(t, c.v).Tester
		settle(t, tt)
		tt.ClickAt(touched(t, tt, c.picked).Center())
		for name, want := range map[string][4]s.Color{c.picked: {pnCard, pnSelect, pnRaise, pnAccent}, c.other: {pnBase, pnCard, pnCard.Mix(pnMarkInk, pnDownStep)}} {
			box := touched(t, tt, name)
			looks := func(when string, ground s.Color) {
				t.Helper()
				tt.Advance(2 * pnSoftTime)
				img, line := tt.Image(), ground
				if name == c.picked {
					line = want[3]
				}
				y := int(box.Y + c.first/2)
				if got, mark := img.RGBAAt(int(box.X)+pnRowBleed-2, y), img.RGBAAt(int(box.X)+pnPickLeft+1, y); !near(got, plain(ground)) || !near(mark, plain(line)) {
					t.Errorf("%s %s lies on %v beside %v, not on %v beside %v", name, when, got, mark, ground, line)
				}
			}
			tt.MoveTo(away)
			looks("at rest", want[0])
			tt.MoveTo(box.Center())
			looks("under the pointer", want[1])
			tt.Press(box.Center(), 0)
			looks("pressed", want[2])
			tt.MoveTo(away)
			tt.Release(away)
			looks("let go", want[0])
		}
	}
}
