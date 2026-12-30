package pages

import (
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/tokenbit/src/index"
	"github.com/jinhuang712/tokenbit/src/quota"
)

func emptyScreen() *Screen {
	v := configScreen()
	v.Found = nil
	return v
}

func TestWithoutAPlanThePageSaysHowOneIsFound(t *testing.T) {
	v := emptyScreen()
	v.Profiles = nil
	tt := configTester(t, v)
	text := strings.Join(tt.Texts(), "\n")
	for _, want := range []string{"本机暂未发现任何订阅", "Claude", "OpenCode Go", "重新扫描", "不会自动开启查询", "上次扫描 16:15"} {
		if !strings.Contains(text, want) {
			t.Errorf("no %q in %q", want, text)
		}
	}
	if onlyMac := strings.Contains(text, "ChatGPT（Codex）"); onlyMac != (runtime.GOOS == "darwin") {
		t.Error("it names what cannot be checked here, or leaves out what can", text)
	}
	if strings.Contains(text, "已检测到以下工具") || strings.Contains(text, "扣费日") {
		t.Error("it speaks of what is not there", text)
	}
	if _, ok := tt.AccessByRole(ui.RoleButton, "重新扫描"); ok {
		t.Error("a scan that nobody would answer can be asked for")
	}
}

// A tool that is here may have a plan. Its switch says so, stands off, and turns on
// that one check alone.
func TestAToolThatIsHereCanBeTurnedOnAtOnce(t *testing.T) {
	v := emptyScreen()
	var actions []index.QuotaAction
	v.QuotaAction = func(all ...index.QuotaAction) { actions = append(actions, all...) }
	tt := configTester(t, v)
	if !tt.HasExactText("已检测到以下工具，如有对应订阅可直接开启") || !tt.HasExactText("Claude Code 当前账号") || countOff(tt) != 2 {
		t.Fatal(tt.Texts())
	}
	if _, ok := tt.AccessByRole(ui.RoleSwitch, "ChatGPT"); ok || len(actions) != 0 {
		t.Fatal("a tool that is not here can be turned on, or one went on by itself", actions)
	}
	flip(t, tt, "Claude")
	if !slices.Equal(actions, []index.QuotaAction{turnsOn(quota.Source{Client: "claude", Profile: "p", Subscription: "claude", Account: "claude-p"})}) {
		t.Fatal(actions)
	}
	v.Profiles[0].Status = "disabled"
	if tt = configTester(t, v); countOff(tt) != 1 {
		t.Error("a source that is off can be turned on here", tt.Texts())
	}
}

func TestTheScanIsTheRefreshOfTheSidebar(t *testing.T) {
	w, v, asked := openWindow(t), emptyScreen(), 0
	v.Refresh = func() { asked++ }
	w.gate.Open(v.Select)
	w.gate.Arrive(v)
	w.Advance(time.Second)
	button, ok := w.AccessByRole(ui.RoleButton, "重新扫描")
	if !ok {
		t.Fatal(w.Texts())
	}
	w.ClickAt(button.Bounds.Center())
	w.ClickAt(button.Bounds.Center())
	if asked != 1 || !pnSide.sync.turns(pnSide.window.Now()) {
		t.Fatal("it asks", asked, "times, or the button of the sidebar stands still")
	}
	busy := *v
	busy.Refreshing = true
	w.gate.Arrive(&busy)
	w.Advance(time.Second)
	if !w.HasExactText("正在扫描…") {
		t.Error("nothing tells that it runs", w.Texts())
	}
	done := *v
	done.Checked = overviewNow.Add(-5 * time.Minute) // a scan that did not get through
	w.gate.Arrive(&done)
	w.Advance(gateRest + time.Second) // the pointer rests, which lets the figures in
	if !w.HasExactText("上次扫描 16:10") || w.HasExactText("正在扫描…") {
		t.Error("it claims a scan that was not kept", w.Texts())
	}
}

func TestAnEmptyPageFitsTheSmallestWindow(t *testing.T) {
	eachLanguage(t, func(bool) {
		v := emptyScreen()
		v.Refresh = func() {}
		checkSmallest(t, "no plan", v)
	})
}
