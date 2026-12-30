package pages

import (
	"slices"
	"strings"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/tokenbit/src/index"
	"github.com/jinhuang712/tokenbit/src/meter"
	"github.com/jinhuang712/tokenbit/src/quota"
)

// acme is what an adapter tells of itself. It wants to be asked for its quota.
func acme() meter.Catalog {
	return meter.BuiltinCatalog().Merge(meter.Catalog{
		Clients: []meter.ClientDescriptor{{ID: "ext.acme.app", Name: meter.LocalizedText{ZH: "艾克米终端", EN: "Acme Terminal"}, ShortName: "Acme", Icon: "kimi", ColorToken: "teal"}},
		Subscriptions: []meter.SubscriptionDescriptor{{
			ID: "ext.acme.pro", Name: meter.LocalizedText{ZH: "艾克米专业版", EN: "Acme Pro"}, Icon: "no-such-icon", ColorToken: "plum",
			SupportsQuota: true, QuotaClient: "ext.acme.app", QuotaWay: meter.LocalizedText{EN: "Acme login"},
		}},
		Candidates: []meter.CandidateRule{{Client: "ext.acme.app", Subscription: "ext.acme.pro"}},
	})
}

// googleTones are all the colours that Google has in any chart.
var googleTones = pnBuckets[bucketCobalt].tones[:]

// naming has the texts of a test name what the catalog describes.
func naming(t *testing.T, c meter.Catalog) {
	t.Helper()
	UseCatalog(c)
	t.Cleanup(func() { UseCatalog(meter.Catalog{}) })
}

func TestTheBuiltInToolsLookAsEver(t *testing.T) {
	for _, catalog := range []meter.Catalog{{}, acme()} {
		naming(t, catalog)
		for id, want := range map[string]struct {
			name, logo, tone string
			kind             int
		}{
			"codex": {"Codex", "openai", "#63ba84", toolChatGPT}, "claude": {"Claude", "claude", "#d77759", toolClaude},
			"claude-desktop": {"Claude Desktop", "claude", "#d77759", toolClaude}, "opencode": {"OpenCode", "opencode", "#c8b05a", toolOpenCode},
			"gemini": {"Gemini", "gemini", "#6396e2", toolGoogle}, "antigravity": {"Antigravity", "antigravity", "#6396e2", toolGoogle},
			"antigravity-cli": {"Antigravity CLI", "antigravity", "#6396e2", toolGoogle},
		} {
			kind, ok := toolKind(id)
			if pnClientName(id) != want.name || logoName(id) != want.logo || clientTone(id) != s.Hex(want.tone) || kind != want.kind || !ok {
				t.Errorf("%s: %q %q %v, tool %d", id, pnClientName(id), logoName(id), clientTone(id), kind)
			}
		}
		for id, want := range map[string]struct{ name, logo, tone string }{
			"chatgpt": {"ChatGPT", "openai", "#63ba84"}, "claude": {"Claude", "claude", "#d77759"},
			"google-ai-ultra": {"Google AI Ultra", "antigravity", "#6396e2"}, "opencode-go": {"OpenCode Go", "opencode", "#c8b05a"},
		} {
			if SubscriptionName(id) != want.name || logoName(id) != want.logo || subscriptionTone(id) != s.Hex(want.tone) || ledgerTone(id) != s.Hex(want.tone) {
				t.Errorf("%s: %q %q %v", id, SubscriptionName(id), logoName(id), subscriptionTone(id))
			}
		}
		if SubscriptionName("unknown") != "未归属" || SubscriptionName("multiple") != "多个订阅" || pnClientName("") != "未知工具" {
			t.Error("the names that stand for none have changed")
		}
		for _, maker := range []string{"deepseek", "grok", "openai", "gemini", neutralLogo} {
			if logoName(maker) != maker {
				t.Errorf("%s has the logo %s", maker, logoName(maker))
			}
		}
	}
}

func TestWhatNothingDescribesHasALookOfItsOwn(t *testing.T) {
	naming(t, meter.Catalog{})
	tones := map[s.Color]bool{}
	for _, id := range []string{"ext.acme.app", "ext.acme.pro", "ext.other.one", "ext.other.two", "ext.a.b", "ext.c.d", "ext.e.f", "zai-coding", "bogus"} {
		if _, ok := toolKind(id); ok {
			t.Errorf("%s counts for a built-in tool", id)
		}
		for _, tone := range []s.Color{clientTone(id), subscriptionTone(id), ledgerTone(id)} {
			if slices.Contains(pnTools[:], tone) || slices.Contains(googleTones, tone) || tone != subscriptionTone(id) {
				t.Errorf("%s has the colour %v", id, tone)
			}
			tones[tone] = true
		}
		if logoName(id) != neutralLogo || iconFile(neutralLogo) == nil {
			t.Errorf("%s has the logo %s", id, logoName(id))
		}
	}
	if len(tones) < 3 {
		t.Error("they all look the same", tones)
	}
	if SubscriptionName("ext.acme.pro") != "ext.acme.pro" || pnClientName("ext.acme.app") != "ext.acme.app" {
		t.Error("an ID without a name does not stand for itself")
	}
	for _, token := range meter.ExtensionColors() {
		if tone := toneFor(token, "x"); slices.Contains(pnTools[:], tone) || tone != toneFor(token, "y") {
			t.Errorf("%s is %v", token, tone)
		}
	}
	for _, icon := range meter.ExtensionIcons() {
		if logoName(icon) != icon {
			t.Errorf("an adapter can choose the icon %s, which is not there", icon)
		}
	}
}

// What an adapter brings has colours of the palette, as far from those of the
// tools and from one another as the bases of its buckets are.
func TestColoursOfAdaptersStayApart(t *testing.T) {
	var palette []s.Color
	for _, b := range pnBuckets {
		palette = append(palette, b.tones[:]...)
	}
	tokens := meter.ExtensionColors()
	if len(tokens) != len(pnSpareTones) {
		t.Fatal(tokens)
	}
	for i, token := range tokens {
		tone := toneFor(token, "x")
		if token != pnSpareTones[i].token || !slices.Contains(palette, tone) || slices.Contains(googleTones, tone) {
			t.Errorf("%s is %v", token, tone)
		}
		for kind, tool := range pnTools {
			if got := apart(tone, tool); got < .095 {
				t.Errorf("%s and %s are %.3f apart", token, pnToolNames[kind], got)
			}
		}
		for _, other := range tokens[:i] {
			if got := apart(tone, toneFor(other, "x")); got < .09 {
				t.Errorf("%s and %s are %.3f apart", token, other, got)
			}
		}
	}
}

// The logos of the built-in tools and the icons of the interface stand for
// nothing that an adapter brings, whatever it calls it.
func TestAnAdapterBorrowsNoLogo(t *testing.T) {
	icons := []string{"claude", "openai", "antigravity", "gemini", "opencode", "ui/close", `ui\close`, "../icons/claude"}
	for _, icon := range icons {
		naming(t, meter.BuiltinCatalog().Merge(meter.Catalog{
			Clients:       []meter.ClientDescriptor{{ID: "ext.acme.app", Icon: icon}},
			Providers:     []meter.ProviderDescriptor{{ID: "ext.acme.api", Icon: icon}},
			Subscriptions: []meter.SubscriptionDescriptor{{ID: "ext.acme.pro", Icon: icon}},
		}))
		for _, id := range []string{"ext.acme.app", "ext.acme.api", "ext.acme.pro"} {
			if logoName(id) != neutralLogo {
				t.Errorf("%s with the icon %s has the logo %s", id, icon, logoName(id))
			}
		}
	}
	// A plan that the owner named like an icon of the interface.
	for _, id := range []string{"ui/close", "ui/stop", "ui/nothing", "a/b"} {
		if logoName(id) != neutralLogo {
			t.Errorf("%s has the logo %s", id, logoName(id))
		}
	}

	naming(t, acme()) // with a logo for the client, and none for the plan
	for _, c := range []struct{ client, sub, want string }{
		{"codex", "chatgpt", "codex"}, {"opencode", "opencode-go", "opencode"}, {"claude", "my-plan", "claude"},
		{"ext.acme.app", "ext.acme.pro", "ext.acme.app"}, {"opencode", "ext.acme.pro", "ext.acme.pro"}, {"claude", "ext.silent.plan", "ext.silent.plan"},
		{"ext.silent.tool", "ext.silent.plan", "ext.silent.tool"},
	} {
		if got := readingLogo(c.client, c.sub); got != c.want {
			t.Errorf("a quota of %s read by %s has the logo of %s", c.sub, c.client, got)
		}
	}
	for pool, logos := range map[string][]string{"gemini": {"gemini"}, "claude-gpt": {"claude", "openai"}, "main": nil} {
		a := Allowance{Subscription: "google-ai-ultra", Pool: pool, Minutes: 300}
		if got := poolLogos(a); !slices.Equal(got, logos) {
			t.Errorf("the pool %s of Antigravity has the logos %q", pool, got)
		}
		if a.Subscription = "ext.acme.pro"; poolLogos(a) != nil {
			t.Errorf("a pool that an adapter calls %s has the logos %q", pool, poolLogos(a))
		}
	}
}

// A plan that cannot be checked says so, and sends nobody to a switch that is
// not there.
func TestAPlanWithoutChecksIsNoDeadEnd(t *testing.T) {
	const link = "前往「配置」开启自动查询"
	naming(t, meter.Catalog{})
	report := acmeReport()
	report.Found = append(report.Found, found("claude", "opencode-go")...)
	report.Sources = []index.Source{{Client: "claude", Profile: "p", Status: "ready"}, {Client: "opencode", Profile: "q", Status: "ready"}}
	for sub, blocked := range map[Subs]bool{
		"ext.acme.pro": true, "ext.silent.plan": true, "zai-coding": true, "claude": false, "opencode-go": false, "": false,
		"ext.acme.pro,ext.silent.plan": true, "claude,ext.acme.pro": false, // among several, one that can be checked is enough
	} {
		v := NewScreen(Selection{Subscription: sub}, report, overviewNow)
		p := openOverview(t, v)
		if !p.HasText("暂无额度数据") || p.HasText(link) == blocked || p.HasText("暂不支持查询") != blocked {
			t.Errorf("%q cannot be checked: %v, and the page says %q", sub, blocked, p.Texts())
		}
	}
	english(t)
	p := openOverview(t, NewScreen(Selection{Subscription: "ext.acme.pro"}, acmeReport(), overviewNow))
	if !p.HasText("No quota readings") || !p.HasText("Cannot be checked yet") || p.HasText("Turn on the checks in Settings") {
		t.Error(p.Texts())
	}
}

func TestWhoStoppedByALimit(t *testing.T) {
	naming(t, acme())
	for _, c := range []struct {
		by        []string
		unit, tip string
	}{
		{[]string{"claude"}, "Claude", "同一额度窗口内只计一次\n仅 Claude Code 的日志包含此项记录"},
		{[]string{"claude", "ext.acme.app"}, "Claude、艾克米专业版", "同一额度窗口内只计一次\n仅 Claude Code、艾克米终端 的日志包含此项记录"},
		{[]string{"ext.acme.app"}, "艾克米专业版", "同一额度窗口内只计一次\n仅 艾克米终端 的日志包含此项记录"},
		{[]string{"ext.silent.tool"}, "ext.silent.tool", "同一额度窗口内只计一次\n仅 ext.silent.tool 的日志包含此项记录"},
		{nil, "", "同一额度窗口内只计一次"},
	} {
		row := refusalRow(&index.Weekly{Refusals: change(6, 1), RefusedBy: c.by})
		if row.unit != c.unit || row.tip != c.tip || row.before != "6 次" || row.now != "1 次" || row.change != "−5" {
			t.Errorf("%q: %+v", c.by, row)
		}
	}
	english(t)
	if row := refusalRow(&index.Weekly{Refusals: change(6, 1), RefusedBy: []string{"claude"}}); row.unit != "Claude" || row.tip != "Counted once per quota window\nOnly the logs of Claude Code record it" {
		t.Errorf("%+v", row)
	}
}

// acmeReport has the usage of an adapter's client beside that of Codex and
// Antigravity, and of one whose adapter never said a word.
func acmeReport() index.Report {
	from, until := index.Midnight(overviewNow).AddDate(0, 0, -29), overviewNow
	r := index.Report{Filter: index.Filter{From: &from, Until: &until}, Checked: overviewNow, Catalog: acme(), Found: found("chatgpt", "ext.acme.pro", "ext.silent.plan")}
	for back := range 20 {
		for client, tokens := range map[string]int64{"ext.acme.app": 9e6, "codex": 5e6, "antigravity-cli": 2e6, "gemini": 1e6, "ext.silent.tool": 4e6} {
			g := index.Group{Client: client, Last: overviewNow.AddDate(0, 0, -back), Total: tokens}
			r.Days, r.Usage = append(r.Days, g), append(r.Usage, g)
		}
	}
	r.Totals.Total, r.Totals.Count = 420e6, 100
	return r
}

func TestAnAdaptersClientInTheOverview(t *testing.T) {
	naming(t, meter.Catalog{})
	v := NewScreen(Selection{timeRange: lastDays(30)}, acmeReport(), overviewNow)
	today := v.Days[len(v.Days)-1]
	if today.Tools != [toolKinds]int64{toolChatGPT: 5e6, toolGoogle: 3e6} || today.Others["ext.acme.app"] != 9e6 || today.Others["ext.silent.tool"] != 4e6 || today.Total != 21e6 {
		t.Fatalf("%+v", today)
	}
	if in := v.Usage[len(v.Usage)-1]; in.Tools != today.Tools || in.Total != today.Total || in.Others["ext.acme.app"] != 9e6 {
		t.Fatalf("the chart of the range has %+v", in)
	}
	tones, parts := toolBands(v.Usage)
	if len(tones) != toolKinds+2 || tones[toolKinds] != pnBuckets[bucketLagoon].base() || !slices.Equal(parts[len(parts)-1], []int64{0, 5e6, 3e6, 0, 9e6, 4e6}) {
		t.Fatal(tones, parts[len(parts)-1])
	}
	for _, part := range parts {
		if len(part) != len(tones) {
			t.Fatal("a day has other parts than the chart", part)
		}
	}
	if got := pnDayTip(v.Line.head(v.Line.last()), today).text(); got != "12/22  21.0M\nAcme  9.0M\nCodex  5.0M\next.silent.tool  4.0M\nAntigravity  3.0M" {
		t.Errorf("%q", got)
	}
	p := openOverview(t, v)
	for _, about := range []string{"Acme  近 30 天 180.0M", "ext.silent.tool  近 30 天 80.0M", "Antigravity  近 30 天 60.0M", "Codex  近 30 天 100.0M"} {
		if err := p.Hover(about); err != nil {
			t.Error("no key for", about, err)
		}
	}
	if !p.HasText("艾克米专业版") {
		t.Error("the sidebar does not name the plan", p.Texts())
	}
	// A screen without an adapter draws exactly the four bands it always had.
	if tones, parts := toolBands(overviewDays()); !slices.Equal(tones, pnTools[:]) || len(parts[0]) != toolKinds {
		t.Error(tones)
	}
}

func TestAnAdaptersPlanInTheReport(t *testing.T) {
	naming(t, acme())
	v := reportScreen()
	v.Catalog = acme()
	days := v.Weekly.Days
	days[0].USD["ext.acme.pro"], days[2].USD["ext.acme.pro"], days[2].USD["unknown"], days[2].USD["zai-coding"], days[2].USD[""] = 12, 34, 3, 5, 1
	v.Weekly.Subscriptions = append(v.Weekly.Subscriptions, index.WeekSubscription{Subscription: "ext.acme.pro", USD: change(12, 34), Quota: change(5, 6)})
	week := newWeekDays(v)
	if want := []string{"claude", "chatgpt", "google-ai-ultra", "opencode-go", "ext.acme.pro", "zai-coding", "unknown"}; !slices.Equal(week.subs, want) {
		t.Fatal(week.subs)
	}
	tones := week.tones()
	if !slices.Equal(tones[:toolKinds], pnTools[:]) || tones[4] != pnBuckets[bucketAmethyst].base() || tones[6] != pnIcon || slices.Contains(googleTones, tones[5]) {
		t.Error(tones)
	}
	if !slices.Equal(week.kindTotals(), []int64{23_000, 32_000, 0, 0, 4_600, 500, 400}) {
		t.Error("something went to the wrong plan", week.kindTotals())
	}
	if tip := weekDayTip(week, v.From, 0).text(); tip != "周一  12/14  12/21\nClaude  $60  —\nChatGPT  —  $200\n艾克米专业版  $12  $34\nzai-coding  —  $5\n未归属  —  $4\n合计  $72  $243" {
		t.Errorf("%q", tip)
	}
	tt := reportTester(t, v)
	if err := tt.Hover("艾克米专业版"); err != nil || !slices.Contains(tt.Texts(), "艾克米专业版") {
		t.Error("the report does not name the plan", err)
	}
}

func TestAnAdaptersPlanInTheLedger(t *testing.T) {
	naming(t, acme())
	v := ledgerScreen()
	v.Catalog = acme()
	entry := v.Ledger[1]
	entry.Subscription, entry.Accounts = "ext.acme.pro", nil
	v.Ledger = append(v.Ledger, entry)
	lines := ledgerLines(v.Ledger, ledgerDays(v), "")
	last := lines[len(lines)-1]
	if last.name != "ext.acme.pro" || last.tone != pnBuckets[bucketAmethyst].base() || slices.Contains(googleTones, last.tone) {
		t.Fatalf("%+v", last)
	}
	if tip := ledgerDayTip(v.Ledger, ledgerDays(v)[13]).text(); !strings.Contains(tip, "\n艾克米专业版  $100  11%") {
		t.Error(tip)
	}
	v.Select.Subscription = "ext.acme.pro"
	tt := ui.NewTesterWith(func() { panel(v, func(Selection) {}, func(string) {}) }, 1130, 760, ui.TesterOptions{Now: overviewNow})
	defer tt.Close()
	if n := len(slices.DeleteFunc(tt.Texts(), func(text string) bool { return text != "艾克米专业版" })); n < 2 {
		t.Error("the plan is not in the table and in the legend", tt.Texts())
	}
}

// An adapter's plan is listed with its name, and says that it cannot be asked.
// It never ends up with the keys of OpenCode.
func TestAnAdaptersPlanInTheSettings(t *testing.T) {
	naming(t, acme())
	v := configScreen()
	v.Catalog, v.Found, v.GoKeys = acme(), found("claude", "ext.acme.pro", "ext.silent.plan"), []string{"TOKENBIT_GO_KEY"}
	v.Profiles = append(v.Profiles, index.Source{Client: "ext.acme.app", Profile: "x", Status: "ready", OpenCodeLoginStore: "database"})
	for _, sub := range []string{"ext.acme.pro", "ext.silent.plan"} {
		if one := switchOf(v, sub); len(one.offer) != 0 || one.blocked != "暂不支持查询" || len(one.Actions()) != 0 {
			t.Errorf("%s: %+v", sub, one)
		}
		for _, client := range []string{"ext.acme.app", "ext.silent.tool", "gemini", "bogus"} {
			if got := profileSources(v, index.Source{Client: client, Profile: "x", OpenCodeLoginStore: "database"}, sub); len(got) != 0 {
				t.Errorf("%s would be asked as %+v", client, got)
			}
		}
	}
	if got := Unmet(index.Report{Catalog: acme(), Found: v.Found}); !slices.Equal(got, []string{"claude"}) {
		t.Error("a plan is new although nothing can be turned on:", got)
	}
	tt := configTester(t, v)
	if text := tt.Texts(); !slices.Contains(text, "艾克米专业版") || !slices.Contains(text, "ext.silent.plan") || !slices.Contains(text, "暂不支持查询") {
		t.Error(text)
	}
	if _, ok := tt.AccessByRole(ui.RoleSwitch, "艾克米专业版"); ok {
		t.Error("there is a switch that does nothing")
	}
	source := quota.Source{Client: "ext.acme.app", Subscription: "ext.acme.pro", Profile: "x", Account: quota.OpenCodeActive}
	if way, tip := quotaWay(source), quotaWayTip(source); way != "Acme login" || tip != "" {
		t.Errorf("%q %q", way, tip)
	}
	source.Subscription = "ext.acme.other"
	if way := quotaWay(source); way != "艾克米终端" {
		t.Errorf("%q", way)
	}
	if got := quotaMessage("ext.acme.app", "unauthorized"); got != "登录已失效，请打开一次 艾克米终端" {
		t.Errorf("%q", got)
	}
}

func TestAnAdaptersReadingNamesItsClient(t *testing.T) {
	naming(t, meter.Catalog{})
	used := 30.0
	sample := meter.Sample{Client: "ext.acme.app", Subscription: "ext.acme.pro", Account: "me", Pool: "main", Origin: "acme_usage", AsOf: overviewNow.Add(-time.Minute), Minutes: 300, Used: &used}
	r := acmeReport()
	r.Windows = []meter.Window{meter.Forecast([]meter.Sample{sample}, time.Time{}, overviewNow)}
	v := NewScreen(Selection{Subscription: "ext.acme.pro"}, r, overviewNow)
	if len(v.Windows) != 1 || v.Windows[0].Origin != "艾克米终端" || *v.Windows[0].Remaining != 70 {
		t.Fatalf("%+v", v.Windows)
	}
	if p := openOverview(t, v); !p.HasText("70") {
		t.Error(p.Texts())
	}
	english(t)
	if v := NewScreen(Selection{}, r, overviewNow); v.Windows[0].Origin != "Acme Terminal" || SubscriptionName("ext.acme.pro") != "Acme Pro" {
		t.Error("it keeps to one language", v.Windows[0].Origin)
	}
}
