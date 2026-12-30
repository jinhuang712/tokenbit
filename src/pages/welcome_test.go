package pages

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/tokenbit/src/index"
	"github.com/jinhuang712/tokenbit/src/quota"
)

// newComputer is one on which nothing has been read.
func newComputer() *Screen {
	return &Screen{
		Now: overviewNow, From: index.Midnight(overviewNow), Until: overviewNow, Days: []point{{At: index.Midnight(overviewNow)}},
		Profiles: []index.Source{
			{Client: "claude", Status: "not_found"}, {Client: "claude", ExtraProfile: true, Status: "empty"}, {Client: "codex", Status: "not_found"},
			{Client: "gemini", Status: "ready", Files: 3, LastSuccess: overviewNow}, {Client: "opencode", Status: "restricted", Files: 2, Failed: 1},
			{Client: "antigravity", Status: "disabled"},
		},
	}
}

func TestOnlyANewComputerIsWelcomed(t *testing.T) {
	const welcome = "欢迎使用 Tokenbit"
	for name, c := range map[string]struct {
		change func(v *Screen)
		want   bool
	}{
		"nothing at all": {func(*Screen) {}, true},
		"another range":  {func(v *Screen) { v.Select.timeRange = lastDays(7) }, true},
		"a filter":       {func(v *Screen) { v.Select.Subscription = bothPlans }, false},
		"a plan":         {func(v *Screen) { v.Found = found("claude") }, false},
		"usage long ago": {func(v *Screen) { v.Days = overviewDays() }, false},
		"usage yesterday": {func(v *Screen) { // the chart of today begins there
			used := newComputer()
			used.Days = overviewDays()
			charted(used)
			v.Usage, v.Line = used.Usage, used.Line
		}, false},
		"requests": {func(v *Screen) { v.Total.Requests = 1 }, false},
		"a quota":  {func(v *Screen) { v.Windows = pairs()[:1] }, false},
		"money":    {func(v *Screen) { v.Observations = []index.ObservationView{balanceOf(12, "USD")} }, false},
		"a check":  {func(v *Screen) { v.Quota = []quota.State{{Enabled: true, Code: "pending"}} }, false},
	} {
		v := newComputer()
		c.change(v)
		p := openOverview(t, v)
		if p.HasText(welcome) != c.want || p.HasText("当前额度") == c.want || !p.HasText("账期") {
			t.Errorf("%s is welcomed: %v", name, p.HasText(welcome))
		}
	}
}

// The welcome says what became of each tool, and claims no more than that.
func TestTheWelcomeTellsOfEachTool(t *testing.T) {
	eachLanguage(t, func(en bool) {
		v := newComputer()
		p := openOverview(t, v)
		for _, text := range []string{
			Say("还没有读到这台电脑上的用量和额度。", "No usage or quota has been read on this computer yet."),
			Say("已找到文件夹，暂无记录", "Folder found, no records yet"), Say("本机没有记录", "No records on this computer"), Say("已读取，暂无用量", "Read, no usage yet"),
			Say("有记录无法读取", "Some records cannot be read"), Say("已停用", "Turned off"), Say("尚未检查", "Not checked yet"),
		} {
			if !p.HasExactText(text) {
				t.Errorf("no %q in %q", text, p.Texts())
			}
		}
		for _, client := range pnCatalog().Clients {
			if !p.HasExactText(pnClientName(client.ID)) {
				t.Error("no", client.ID)
			}
		}
		if p.HasText(Say("前往「配置」", "Turn on the checks")) || p.HasText(Say("活跃度", "Activity")) {
			t.Error("it leads to empty settings, or shows an empty year", p.Texts())
		}
		v.Profiles[2] = index.Source{Client: "codex", Status: "indexing", Files: 9, Pending: 4}
		if p = openOverview(t, v); !p.HasText(Say("正在读取这台电脑上的记录", "Reading the records on this computer")) || !p.HasExactText(Say("正在读取…", "Reading…")) {
			t.Error("it does not tell that it still reads", p.Texts())
		}
		v.Refresh = func() {}
		checkSmallest(t, "the welcome", v)
		for _, at := range []struct{ width, height, zoom float32 }{{1746, 1129, 1}, {1470, 998, 1.5}, {784, 532, .8}} {
			tt := openAt(t, v, at.width, at.height, at.zoom)
			checkZoomedTexts(t, "the welcome", tt, ui.TitleBar{}, at.zoom)
		}
	})
}

// The button asks for the refresh that the app offers, once at a time. Where none
// can be asked for, there is no button.
func TestTheWelcomeScansAgain(t *testing.T) {
	forgetFocus(t)
	v := newComputer()
	if p := openOverview(t, v); p.HasText("重新扫描") {
		t.Error("a button that nothing answers")
	}
	asked := 0
	v.Refresh = func() { asked++ }
	p := openOverview(t, v)
	for range 2 { // the second one comes too early
		if err := p.Click("重新扫描"); err != nil {
			t.Fatal(err)
		}
	}
	if asked != 1 {
		t.Fatal("two clicks ask for", asked, "refreshes")
	}
	p.Advance(10 * time.Second)
	for i := 0; i < 40 && !p.Focused("重新扫描"); i++ {
		p.Key(0, ui.KeyTab)
	}
	if p.Key(0, ui.KeyEnter); asked != 2 {
		t.Error("the keyboard does not reach the button", asked)
	}
}

// While a refresh runs the button says so, and asks for no other.
func TestTheWelcomeTellsOfARefresh(t *testing.T) {
	forgetFocus(t)
	t.Cleanup(func() { pnRefreshing.Set(false) })
	v, asked := newComputer(), 0
	v.Refresh, v.Refreshing = func() { asked++ }, true
	p := openOverview(t, v)
	if !p.HasText("正在扫描…") || p.HasText("重新扫描") {
		t.Error("it does not tell of the refresh", p.Texts())
	}
	if err := p.Click("正在扫描…"); err != nil || asked != 0 {
		t.Error("a refresh is asked for while one runs", asked, err)
	}
}

// Records that cannot be read are not waited for, unless others are still to come.
func TestWhatIsStillBeingRead(t *testing.T) {
	for want, all := range map[bool][]index.Source{
		true: {{Status: "indexing", Files: 3, Pending: 2}, {Status: "ready", Files: 3}, {Status: "restricted", Files: 3, Failed: 1, Pending: 1}},
		false: {{Status: "not_found"}, {Status: "empty"}, {Status: "ready", Files: 3, LastSuccess: overviewNow},
			{Status: "restricted", Files: 3, Failed: 1}, {Status: "disabled", Files: 3, Pending: 1}},
	} {
		for _, one := range all {
			if sourceReads(one) != want {
				t.Errorf("%+v is read: %v", one, !want)
			}
		}
	}
}
