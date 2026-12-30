package pages

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// onPage are the names of all that the page shows beside the sidebar.
func onPage(tt *ui.Tester) []string {
	var out []string
	for _, a := range tt.AccessAll() {
		if a.Name != "" && a.Bounds.X > pnSideWidth {
			out = append(out, a.Name)
		}
	}
	return out
}

func namesAny(names []string, part string) bool {
	return slices.ContainsFunc(names, func(name string) bool { return strings.Contains(name, part) })
}

func TestOverviewOfNoneOneAndSeveralPlans(t *testing.T) {
	v := sidebarScreen(Selection{})
	v.Windows = append(v.Windows, left("codex", "chatgpt", "a", 300, 40), left("claude", "claude", "b", 300, 50))
	v.Models = subscriptionScreen().Models // which only the page of one plan has a table for
	table := v.Models[0].Model
	for _, c := range []struct {
		picked         Subs
		whole          bool
		quotas, others []string
	}{
		{"", true, []string{"ChatGPT", "Claude", "Google AI Ultra"}, nil},
		{"claude", false, nil, []string{"ChatGPT", "Google AI Ultra"}},
		{bothPlans, true, []string{"ChatGPT", "Claude"}, []string{"Google AI Ultra"}},
		{everyPlan, true, []string{"ChatGPT", "Claude", "Google AI Ultra"}, nil},
	} {
		v.Select.Subscription = c.picked
		p := openOverview(t, charted(v))
		names := onPage(p.Tester)
		if got := slices.Contains(names, "活跃度"); got != c.whole {
			t.Errorf("%q has the whole overview: %v", c.picked, got)
		}
		if got := namesAny(p.Texts(), table); got == c.whole {
			t.Errorf("%q has the table of the models: %v", c.picked, got)
		}
		if got := namesAny(names, "Claude  近 24 小时"); got != c.whole {
			t.Errorf("%q has the legend of the tools: %v", c.picked, got)
		}
		for _, name := range c.quotas {
			if !slices.Contains(names, name) {
				t.Errorf("%q lacks the quota of %s", c.picked, name)
			}
		}
		for _, name := range c.others {
			if slices.Contains(names, name) {
				t.Errorf("%q shows %s", c.picked, name)
			}
		}
	}
}

func TestSeveralPlansWithoutUsageSaySo(t *testing.T) {
	for _, c := range []struct {
		picked Subs
		zh, en string
	}{
		{"", "今天没有用量记录", "Today: no usage on record"},
		{"claude", "今天未记录到 Claude 用量", "Today: no recorded usage for Claude"},
		{bothPlans, "今天没有所选订阅的用量", "Today: no usage of the selected plans"},
	} {
		v := &Screen{Select: Selection{Subscription: c.picked}, Now: overviewNow}
		if got := pnNoUsage(v); got != c.zh {
			t.Errorf("%q", got)
		}
		inEnglish.Store(true)
		if got := pnNoUsage(v); got != c.en {
			t.Errorf("%q", got)
		}
		inEnglish.Store(false)
	}
}

func TestTheNoteNamesEveryPickedPlan(t *testing.T) {
	v := sidebarScreen(Selection{Subscription: bothPlans})
	v.Total = stats{Requests: 10, Unbound: 4}
	const wantZH = "4 次请求无法确认归属，已根据工具和连接方式归入所选订阅（ChatGPT、Claude）"
	if !slices.ContainsFunc(openOverview(t, v).AccessAll(), func(a ui.AccessInfo) bool { return a.Name == "40% 按工具推断" && a.Description == wantZH }) {
		t.Error("the zh note does not name them accurately")
	}
	inEnglish.Store(true)
	t.Cleanup(func() { inEnglish.Store(false) })
	const wantEN = "4 requests without a confirmed plan, counted among the selected plans (ChatGPT, Claude)"
	if !slices.ContainsFunc(openOverview(t, v).AccessAll(), func(a ui.AccessInfo) bool {
		return a.Name == "40% inferred from the tool" && a.Description == wantEN
	}) {
		t.Error("the en note does not name them accurately")
	}
}

func TestMoreModelsKeepsAPendingSecondPlan(t *testing.T) {
	v := subscriptionScreen()
	v.Select = Selection{Subscription: "claude", Period: "7d"}
	going := Selection{Subscription: bothPlans, Period: "7d"}
	v.Going = &going
	p := openOverview(t, v)
	p.Scroll(ui.Point{X: 600, Y: 400}, 0, 2000) // the smallest window ends above the table
	p.Advance(time.Second)
	if err := p.Click("其余 3 个"); err != nil {
		t.Fatal(err)
	}
	want := Selection{Page: "models", Subscription: bothPlans, Period: "7d"}
	if len(p.went) != 1 || p.went[0] != want {
		t.Fatalf("got %+v, want %+v", p.went, want)
	}
}

func TestPlanValueAndModelsKeepScrollPerFilter(t *testing.T) {
	places := &scrollPlaces{parts: map[scrollPart]*ui.ScrollState{}}
	places.page = Selection{Page: "economics", Subscription: "claude"}
	first := places.of("ledger")
	places.page = Selection{Page: "economics", Subscription: bothPlans}
	if second := places.of("ledger"); second == first {
		t.Error("different ledger rows shared a scroll position")
	}
	places.page.Subscription = "claude"
	if places.of("ledger") != first {
		t.Error("returning to the same ledger filter lost its scroll position")
	}
	places.page = Selection{Page: "models", Subscription: "claude"}
	modelsFirst := places.of("models")
	places.page = Selection{Page: "models", Subscription: bothPlans}
	if modelsSecond := places.of("models"); modelsSecond == modelsFirst {
		t.Error("models unexpectedly shared scroll state across picks")
	}
}

func TestAnUnknownMakerLendsNoLogoOfSeveralPlans(t *testing.T) {
	for picked, want := range map[Subs]string{"": "ui/model", "claude": "claude", bothPlans: "ui/model"} {
		v := &Screen{Select: Selection{Page: "models", Subscription: picked}}
		if got := modelLogo("nobody-1", usageTable(v).sub); got != want {
			t.Errorf("%q: %s", picked, got)
		}
	}
}

// The sidebar decides which plans the ledger has, on the chart and in the table.
func TestLedgerHasOnlyThePickedPlans(t *testing.T) {
	v := ledgerScreen()
	days := ledgerDays(v)
	for picked, want := range map[Subs][]string{
		"": {"claude", "opencode-go"}, "claude": {"claude"}, "claude,opencode-go": {"claude", "opencode-go"},
		"chatgpt,claude": {"claude"}, "chatgpt,google-ai-ultra": nil,
	} {
		lines := ledgerLines(v.Ledger, days, picked)
		if got := lineNames(lines); !slices.Equal(got, want) {
			t.Errorf("%q draws %q, not %q", picked, got, want)
		}
		for _, l := range lines {
			if l.tone != ledgerTone(l.name) {
				t.Errorf("%q: the line of %s is not lit", picked, l.name)
			}
		}
	}
	v.Select.Subscription = "claude,opencode-go"
	p := openOverview(t, v)
	settle(t, p.Tester)
	rows := onPage(p.Tester)
	if slices.Contains(rows, "ChatGPT") || !slices.Contains(rows, "Claude") || !slices.Contains(rows, "OpenCode Go") || namesAny(rows, "侧栏筛选") || slices.Contains(rows, "显示全部") {
		t.Errorf("%q", rows)
	}
	press(t, p.Tester, "清除全部订阅筛选")
	if want := (Selection{Page: "economics"}); len(p.went) != 1 || p.went[0] != want {
		t.Errorf("went to %+v, not %+v", p.went, want)
	}
}

// ledgerRow is the button of a plan in the table.
func ledgerRow(t *testing.T, tt *ui.Tester, name string) ui.Rect {
	t.Helper()
	for _, a := range tt.AccessAll() {
		if a.Role == ui.RoleButton && a.Name == name && a.Bounds.X > pnSideWidth {
			return a.Bounds
		}
	}
	t.Fatal("no row of", name)
	return ui.Rect{}
}

func TestLedgerLegendNamesThePickedPlans(t *testing.T) {
	for picked, want := range map[Subs]string{
		"claude,opencode-go":             "",
		"claude,google-ai-ultra":         "本期没有 Google AI Ultra 的用量",
		"google-ai-ultra,old-plan":       "本期没有 Google AI Ultra、old-plan 的用量",
		"chatgpt,claude,google-ai-ultra": "本期没有 Google AI Ultra 的用量",
	} {
		v := ledgerScreen()
		v.Select.Subscription = picked
		names := onPage(openOverview(t, v).Tester)
		if want != "" && !slices.Contains(names, want) || want == "" && namesAny(names, "本期没有") {
			t.Errorf("%q: %q", picked, names)
		}
	}
}

func TestReportOfSeveralPlansKeepsItsLegend(t *testing.T) {
	keys := func(picked Subs) int {
		v := reportScreen()
		v.Select.Subscription = picked
		tt := reportTester(t, v)
		title, _ := tt.Find("每日估值")
		n := 0
		for _, a := range tt.AccessAll() {
			if a.Bounds.X > pnSideWidth && a.Bounds.Center().Y == title.Center().Y && slices.Contains(planNames, a.Name) {
				n++
			}
		}
		return n
	}
	for picked, want := range map[Subs]int{"": 2, "claude": 0, bothPlans: 2} {
		if got := keys(picked); got != want {
			t.Errorf("%q: the legend has %d plans, not %d", picked, got, want)
		}
	}
	v := reportScreen()
	v.Weekly.Models = v.Weekly.Models[3:] // whose maker nobody knows
	for picked, want := range map[Subs]string{"claude": "claude", bothPlans: "ui/model"} {
		v.Select.Subscription = picked
		if got := tokenRow(v).parts[0].logo; got != want {
			t.Errorf("%q: the model has the logo %s, not %s", picked, got, want)
		}
	}
	var made []string
	for _, part := range moneyRow(v).parts {
		made = append(made, part.name)
	}
	if !slices.Equal(made, planNames[:2]) {
		t.Errorf("the value is made of %q", made)
	}
}

// Real logs, read and drawn as in the app, on the smallest window too.
func TestEveryPageOfTwoPlans(t *testing.T) {
	stillLogo(t)
	db := sampleIndex(t)
	t.Cleanup(func() { inEnglish.Store(false) })
	pages := map[string]Selection{
		"overview": {Period: "7d"}, "models": {Page: "models", Period: "7d"}, "speed": {Page: "models", Period: "7d", View: viewSpeed},
		"plan value": {Page: "economics"}, "report": {Page: "report"},
	}
	for name, sel := range pages {
		of := func(picked Subs) *Screen {
			sel.Subscription = picked
			return samplePage(t, db, sel)
		}
		both := of(bothPlans)
		if name != "plan value" {
			if chatgpt, claude := of("chatgpt").Total, of("claude").Total; both.Total.Token != chatgpt.Token+claude.Token || both.Total.Requests != chatgpt.Requests+claude.Requests || claude.Token == 0 || chatgpt.Token == 0 {
				t.Errorf("%s: %+v are not %+v and %+v", name, both.Total, chatgpt, claude)
			}
			if all, every := of("").Total, of(everyPlan).Total; every.Token <= both.Total.Token || every.Token > all.Token {
				t.Errorf("%s: %d tokens of every plan, %d of all", name, every.Token, all.Token)
			}
		}
		if name == "overview" && (len(both.Models) != 0 || len(of("").Models) != 0 || len(of("claude").Models) == 0) {
			t.Error("only the single-plan overview should load model rows")
		}
		if len(both.Windows) != len(of("").Windows) {
			t.Error(name, "hides quotas from the sidebar")
		}
		for _, speaks := range []bool{false, true} {
			inEnglish.Store(speaks)
			checkSmallest(t, name+" of two plans", both)
			if name == "plan value" { // whose legend is the widest with all their names
				checkSmallest(t, name+" of every plan", of(everyPlan))
			}
		}
		inEnglish.Store(false)
		if name == "plan value" {
			continue // it lists every plan
		}
		for _, other := range []string{"Google AI Ultra", "OpenCode"} {
			if names := onPage(openPage(t, both).Tester); namesAny(names, other) {
				t.Errorf("%s shows %s: %q", name, other, names)
			}
		}
	}
}
