package pages

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/tokenbit/src/index"
)

func modelsScreen(t *testing.T) *Screen {
	t.Helper()
	sel := Selection{Page: "models", Period: "7d"}
	from := index.Midnight(overviewNow).AddDate(0, 0, -6)
	r := index.Report{Filter: index.Filter{From: &from, Until: &overviewNow}}
	for i, name := range []string{"gpt-6.3-astra", "gemini-4-neon", "claude-opus-5-5", "claude-fable-5-2", "gemini-4-hydrogen", "gpt-6.2-sol", "a", "b", "c", "d"} {
		used := int64(1000-i*50) * 1e6
		r.Models = append(r.Models, index.ModelRow{Model: name, Total: used, Count: 10, Priced: 10})
		r.ModelDays = append(r.ModelDays, index.Group{Model: name, Last: overviewNow.AddDate(0, 0, -1), Total: used})
		r.Totals.Total += used
		r.Totals.Count += 10
	}
	return NewScreen(sel, r, overviewNow)
}

// modelsOver is a page of one model that was used at a few times.
func modelsOver(sel Selection, used ...time.Time) *Screen {
	at := sel.at(overviewNow)
	r := index.Report{Filter: index.Filter{From: &at.from, Until: &at.until}, Hourly: inHours(at)}
	row := index.ModelRow{Model: "gpt-6.3-astra", Count: 20, Priced: 20, Output: 10_000}
	for _, when := range used {
		r.ModelDays = append(r.ModelDays, index.Group{Model: row.Model, Last: when, Total: 5e6})
		start := index.Midnight(when)
		if r.Hourly {
			start = index.HourStart(when)
		}
		r.SpeedDays = append(r.SpeedDays, index.SpeedDay{Model: row.Model, At: start, Replies: 20, TPS: 90})
		row.Total += 5e6
	}
	row.Writing = &index.WritingSpeed{Replies: 20, Tokens: 9000, Millis: 100_000, TPS: 90, Share: .9}
	r.Models, r.Totals = []index.ModelRow{row}, index.Summary{Total: row.Total, Count: 20}
	return NewScreen(sel, r, overviewNow)
}

func TestPartsWithoutAModelLeadNowhere(t *testing.T) {
	today := index.Midnight(overviewNow)
	for _, view := range []string{"", viewSpeed} {
		for _, c := range []struct {
			r           timeRange
			used        time.Time
			name        string
			full, empty int
			want        timeRange
		}{
			{timeRange{}, today.Add(9*time.Hour + 15*time.Minute), "近 24 小时每小时", 7 + 9, 7 + 11, hourSpanOf(0, 9, 10)},
			{lastDays(7), today.AddDate(0, 0, -2).Add(9 * time.Hour), "近 7 天每日", 4, 2, daySpanOf(-2, -2)},
		} {
			newTime(t)
			pnModelState.picked.Set(nil)
			sel := Selection{Page: "models", View: view, timeRange: c.r}
			v := modelsOver(sel, c.used)
			var went []Selection
			tt := ui.NewTesterWith(func() { panel(v, func(sel Selection) { went = append(went, sel) }, func(string) {}) }, 1130, 760, ui.TesterOptions{Now: overviewNow})
			t.Cleanup(tt.Close)
			settle(t, tt)
			i := slices.IndexFunc(tt.Texts(), func(text string) bool { return strings.HasPrefix(text, c.name) })
			if i < 0 {
				t.Fatal("no chart", c.name, tt.Texts())
			}
			chart, _ := tt.Find(tt.Texts()[i])
			at := func(day int) ui.Point {
				return ui.Point{X: scaleDays(chart, len(v.Line.starts), pnModelPlot).x(float32(day)), Y: chart.Y + 30}
			}
			for day, want := range map[int]s.CursorShape{c.empty: s.CursorDefault, c.full: s.CursorPointer} {
				if tt.MoveTo(at(day)); tt.Cursor() != want {
					t.Errorf("%q, %s: %d shows %v", view, c.name, day, tt.Cursor())
				}
				tt.Press(at(day), 0)
				if tt.MoveTo(at(day - 1)); tt.Cursor() != s.CursorCrosshair {
					t.Errorf("%q, %s: a drag from %d shows %v", view, c.name, day, tt.Cursor())
				}
				tt.CancelPress()
			}
			tt.ClickAt(at(c.empty))
			tt.Drag(at(c.empty), at(c.empty-1))
			if len(went) != 0 {
				t.Errorf("%q, %s: an empty part leads to %v", view, c.name, went)
			}
			tt.ClickAt(at(c.full))
			if sel.timeRange = c.want; len(went) != 1 || went[0] != sel {
				t.Errorf("%q, %s: the full part leads to %v", view, c.name, went)
			}
		}
	}
}

func TestModelDaysJoinTheLocalDay(t *testing.T) {
	today := index.Midnight(overviewNow)
	days := modelDays([]index.Group{
		{Model: "a", Last: today.Add(-15 * time.Minute).UTC(), Total: 1},
		{Model: "a", Last: today.UTC(), Total: 2},
		{Model: "b", Last: today.Add(3 * time.Hour).UTC(), Total: 4},
	}, newTimeline(timelineSpec{at: lastDays(7).at(overviewNow), running: true, now: overviewNow}))
	last := len(days) - 1
	if len(days) != 7 || days[last].Total != 6 || days[last].By["b"] != 4 || days[last-1].Total != 1 || days[0].Total != 0 {
		t.Fatal(days[last-1:], days[0])
	}
}

// Every token of a day belongs to one colour, also that of an unknown maker.
func TestShadesCoverEveryModel(t *testing.T) {
	v := modelsScreen(t)
	shades := modelShades(v.ModelDays)
	var makers []string
	for _, shade := range shades {
		makers = append(makers, shade.maker+" "+shade.models[0])
	}
	want := []string{"claude claude-opus-5-5", "claude claude-fable-5-2", "openai gpt-6.3-astra", "openai gpt-6.2-sol", "gemini gemini-4-neon", "gemini gemini-4-hydrogen", " a"}
	if !slices.Equal(makers, want) {
		t.Fatal(makers)
	}
	day := v.ModelDays[len(v.ModelDays)-2]
	for _, picked := range [][]modelShade{nil, {{models: []string{"gemini-4-neon"}}}, {{models: []string{"gemini-4-neon"}}, {models: []string{"b"}}}} {
		var sum int64
		for _, n := range day.split(shades, picked) {
			sum += n
		}
		if sum != day.Total {
			t.Errorf("picked %v: %d of %d", picked, sum, day.Total)
		}
	}
}

// usedOnADay is a day with these models, each used less than the one before.
func usedOnADay(models ...string) []modelDay {
	day := modelDay{By: map[string]int64{}}
	for i, model := range models {
		day.By[model] = int64(1000 - i)
		day.Total += day.By[model]
	}
	return []modelDay{day}
}

func TestShadesAreMoreForFewMakers(t *testing.T) {
	for _, c := range []struct {
		models []string
		want   map[string][]int // the models of each shade
	}{
		{[]string{"claude-a"}, map[string][]int{"claude": {1}}},
		{[]string{"claude-a", "claude-b", "claude-c", "claude-d", "claude-e"}, map[string][]int{"claude": {1, 1, 3}}},
		{[]string{"gpt-a", "claude-a", "gpt-b", "claude-b", "gpt-c", "claude-c", "gpt-d", "x"}, map[string][]int{"claude": {1, 1, 1}, "openai": {1, 1, 2}, "": {1}}},
		{[]string{"gpt-a", "claude-a", "claude-b", "claude-c", "glm-a"}, map[string][]int{"claude": {1, 2}, "openai": {1}, "zai": {1}}},
		{[]string{"glm-a", "glm-b", "kimi-a", "kimi-b", "gpt-a", "gpt-b", "claude-a", "claude-b"}, map[string][]int{"zai": {1, 1}, "kimi": {1, 1}, "openai": {2}, "claude": {2}}},
	} {
		got, tones := map[string][]int{}, map[string]int{}
		for _, shade := range modelShades(usedOnADay(c.models...)) {
			i := slices.IndexFunc(pnBuckets[:], func(b colorBucket) bool { return b.variance(len(got[shade.maker])) == shade.tone })
			if before, ok := tones[shade.maker]; i < 0 || ok && before != i {
				t.Errorf("%v: %q has %v as shade %d", c.models, shade.maker, shade.tone, len(got[shade.maker]))
			}
			tones[shade.maker] = i
			got[shade.maker] = append(got[shade.maker], len(shade.models))
		}
		if !maps.EqualFunc(got, c.want, slices.Equal) {
			t.Errorf("%v: %v, want %v", c.models, got, c.want)
		}
	}
}

// everyMaker has models of all the makers, and one of a maker that has no logo.
var everyMaker = []string{
	"claude-opus-5-5", "gpt-6.3-astra", "deepseek-v4", "gemini-4-neon", "qwen-4-max", "claude-fable-5-2", "kimi-k3",
	"glm-6", "minimax-m4", "grok-5", "mimo-v3", "gpt-6.2-sol", "someone-1",
}

func TestShadesOfEveryMakerAreDistinct(t *testing.T) {
	for n := range everyMaker {
		days := usedOnADay(everyMaker[:n+1]...)
		shades := modelShades(days)
		var models []string
		tones := map[s.Color]bool{}
		for i, shade := range shades {
			models = append(models, shade.models...)
			tones[shade.tone] = true
			if shade.maker == "" && i < len(shades)-1 {
				t.Errorf("%d models: the others are not last", n+1)
			}
		}
		if len(tones) != len(shades) {
			t.Errorf("%d models: %d colours for %d shades", n+1, len(tones), len(shades))
		}
		makers := map[string]bool{}
		for _, shade := range shades {
			makers[shade.maker] = true
		}
		if len(makers) > maxChartShades {
			t.Errorf("%d models: %d makers in the chart", n+1, len(makers))
		}
		slices.Sort(models)
		if !slices.Equal(models, slices.Sorted(maps.Keys(days[0].By))) {
			t.Errorf("%d models: the shades have %v", n+1, models)
		}
		var sum int64
		for _, used := range days[0].split(shades, nil) {
			sum += used
		}
		if sum != days[0].Total {
			t.Errorf("%d models: %d of %d", n+1, sum, days[0].Total)
		}
	}
}

// A model without tokens takes no colour, and none away from the others.
func TestShadesLeaveOutModelsWithoutTokens(t *testing.T) {
	want := modelShades(usedOnADay("claude-a", "claude-b", "claude-c"))
	if len(want) != 3 {
		t.Fatal(want)
	}
	unused := []string{"claude-d", "gpt-a", "gemini-a", "kimi-a", "unknown"}
	days := usedOnADay("claude-a", "claude-b", "claude-c")
	for _, model := range unused {
		days[0].By[model] = 0
	}
	same := func(a, b modelShade) bool {
		return a.maker == b.maker && a.tone == b.tone && slices.Equal(a.models, b.models)
	}
	if got := modelShades(days); !slices.EqualFunc(got, want, same) {
		t.Errorf("%v, want %v", got, want)
	}
	today := index.Midnight(overviewNow)
	groups := []index.Group{{Model: "claude-a", Last: today, Total: 5}}
	for _, model := range unused {
		groups = append(groups, index.Group{Model: model, Last: today})
	}
	if day := modelDays(groups, newTimeline(timelineSpec{at: span{today, index.MidnightAfter(today, 1)}, now: overviewNow}))[0]; day.Total != 5 || !maps.Equal(day.By, map[string]int64{"claude-a": 5}) {
		t.Errorf("%+v", day)
	}
}

// A maker keeps its colour when another range has other makers beside it.
func TestShadesKeepTheirColourBetweenRanges(t *testing.T) {
	ranges := [][]modelDay{
		usedOnADay("deepseek-v4"),
		usedOnADay("claude-opus-5-5", "qwen-4-max", "deepseek-v4"),
		usedOnADay("kimi-k3", "gpt-6.3-astra", "deepseek-v4", "glm-6", "qwen-4-max"),
	}
	for model, bucket := range map[string]int{
		"claude-opus-5-5": bucketTerracotta, "gpt-6.3-astra": bucketJade, "deepseek-v4": bucketAmethyst,
		"qwen-4-max": bucketLagoon, "kimi-k3": bucketRose, "glm-6": bucketOchre,
	} {
		for i, days := range ranges {
			if _, ok := days[0].By[model]; ok && toneOf(modelShades(days), model) != pnBuckets[bucket].base() {
				t.Errorf("%s has another colour in range %d", model, i)
			}
		}
	}
}

func TestModelNamesDropTheirMaker(t *testing.T) {
	for model, want := range map[string]string{
		"claude-opus-5-5": "opus-5-5", "gpt-6.3-astra": "6.3-astra", "gemini-4-neon": "4-neon", "deepseek-v4": "v4", "kimi-k3": "k3",
		"minimax-m4": "m4", "qwen-4-max": "4-max", "grok-5": "5", "mimo-v3": "v3", "glm-6": "glm-6", "someone-1": "someone-1",
		"claude-": "claude-",
	} {
		if got := shortModel(model); got != want {
			t.Errorf("%s: %s", model, got)
		}
	}
}

// screenOf has a week with these models, all of them timed.
func screenOf(view string, models ...string) *Screen {
	sel := Selection{Page: "models", Period: "7d", View: view}
	from := index.Midnight(overviewNow).AddDate(0, 0, -6)
	r := index.Report{Filter: index.Filter{From: &from, Until: &overviewNow}}
	for i, name := range models {
		used := int64(1000-i*50) * 1e6
		writing := &index.WritingSpeed{Replies: 20, Tokens: 9000, Millis: 90_000, TPS: float64(100 + 10*i), Share: 1}
		r.Models = append(r.Models, index.ModelRow{Model: name, Total: used, Count: 10, Priced: 10, Writing: writing})
		r.Totals.Total += used
		r.Totals.Count += 10
		for _, ago := range []int{3, 1} {
			day := overviewNow.AddDate(0, 0, -ago)
			r.ModelDays = append(r.ModelDays, index.Group{Model: name, Last: day, Total: used / 2})
			r.SpeedDays = append(r.SpeedDays, index.SpeedDay{Model: name, At: index.Midnight(day), TPS: writing.TPS})
		}
	}
	return NewScreen(sel, r, overviewNow)
}

func TestModelLegendNamesThreeOfOneMaker(t *testing.T) {
	models := []string{"claude-opus-5-5", "claude-fable-5-2", "claude-sonnet-5-6", "claude-haiku-5-5"}
	for view, want := range map[string][]string{"": {"opus-5-5", "fable-5-2", "sonnet-5-6 +1"}, viewSpeed: {"opus-5-5", "fable-5-2", "haiku-5-5"}} {
		text := modelTester(t, screenOf(view, models...)).Texts()
		for _, name := range want {
			if !slices.Contains(text, name) {
				t.Errorf("view %q: %s is missing from %v", view, name, text)
			}
		}
	}
}

func TestModelLegendsFitTheSmallestWindow(t *testing.T) {
	pnModelState.picked.Set(nil)
	pnModelState.open.Set(false)
	defer inEnglish.Store(inEnglish.Load())
	for _, english := range []bool{false, true} {
		inEnglish.Store(english)
		for _, view := range []string{"", viewSpeed} {
			for n := 7; n <= len(everyMaker); n++ {
				checkSmallest(t, fmt.Sprintf("view %q, english %v, %d models", view, english, n), screenOf(view, everyMaker[:n]...))
			}
		}
	}
}

// The icon of the title takes no room from the names of a full legend: these,
// of a billing period, just fit the smallest window.
func TestAFullModelLegendKeepsItsNamesWhole(t *testing.T) {
	pnModelState.picked.Set(nil)
	pnModelState.open.Set(false)
	v := screenOf("", "claude-opus-5-6", "gpt-6.3-astra", "claude-sonnet-5-6", "gpt-6.1-terra", "gemini-4-neon", "gemini-4-hydrogen", "deepseek-v4.1-flash", "glm-5.3", "claude-haiku-5-5")
	if n := len(modelShades(v.ModelDays)); n != maxChartShades {
		t.Fatal(n, "colours")
	}
	at := func(width float32) *ui.Tester {
		tt := ui.NewTesterWith(func() { panel(v, func(Selection) {}, func(string) {}) }, width, MinHeight, ui.TesterOptions{Now: overviewNow})
		t.Cleanup(tt.Close)
		settle(t, tt)
		return tt
	}
	small, wide := at(float32(Narrowest("darwin"))), at(1400)
	for _, name := range []string{"opus-5-6", "sonnet-5-6 +1", "6.3-astra +1", "4-neon +1", "v4.1-flash", "glm-5.3"} {
		got, ok := small.AccessNamed(name)
		full, known := wide.AccessNamed(name)
		if !ok || !known {
			t.Fatal("no", name, small.Texts())
		}
		if got.Bounds.W < full.Bounds.W-.01 {
			t.Errorf("%s has %.1f of %.1f", name, got.Bounds.W, full.Bounds.W)
		}
	}
}

// longNames fill the line of the legend, with models left over for the others.
var longNames = []string{
	"claude-opus-5-5-thinking-20261101", "gpt-6.3-astra-codex-high-preview", "gemini-4-neon-experimental-1206",
	"deepseek-v4-reasoner-distilled", "qwen-4-max-instruct-preview", "kimi-k3-thinking-turbo", "someone-1",
}

func TestModelLegendShortensTheNamesOfModelsOnly(t *testing.T) {
	pnModelState.picked.Set(nil)
	pnModelState.open.Set(false)
	defer inEnglish.Store(inEnglish.Load())
	// Names this short leave the line room to spare.
	long, short := screenOf("", longNames...), screenOf("", "claude-a", "gpt-b", "gemini-c", "deepseek-d", "qwen-e", "kimi-f", "someone-1")
	for english, label := range map[bool]string{false: "其他", true: "Other"} {
		inEnglish.Store(english)
		checkSmallest(t, "long names "+label, long)
		wide := func(v *Screen, name string) float32 {
			tt := ui.NewTesterWith(func() { panel(v, func(Selection) {}, func(string) {}) }, float32(Narrowest("darwin")), MinHeight, ui.TesterOptions{Now: overviewNow})
			defer tt.Close()
			settle(t, tt)
			found, ok := tt.AccessNamed(name)
			if !ok {
				t.Fatal(name, tt.Texts())
			}
			return found.Bounds.W
		}
		if got, full := wide(long, label), wide(short, label); got < full-0.01 {
			t.Errorf("%s has %.1f of %.1f", label, got, full)
		}
	}
}

func modelTester(t *testing.T, v *Screen) *ui.Tester {
	t.Helper()
	freshModels(t)
	tt := ui.NewTesterWith(func() { panel(v, func(Selection) {}, func(string) {}) }, 1130, 760, ui.TesterOptions{Now: overviewNow})
	t.Cleanup(tt.Close)
	return tt
}

func press(t *testing.T, tt *ui.Tester, name string) {
	t.Helper()
	if err := tt.Click(name); err != nil {
		t.Fatal(err)
	}
	tt.Advance(100 * time.Millisecond)
}

func TestTheOtherModelsOpenInPlace(t *testing.T) {
	tt := modelTester(t, modelsScreen(t))
	if text := tt.Texts(); slices.Contains(text, "c") || !slices.Contains(text, "其余 2 个") {
		t.Fatal(text)
	}
	press(t, tt, "其余 2 个")
	if text := tt.Texts(); !slices.Contains(text, "c") || !slices.Contains(text, "收起") {
		t.Fatal(text)
	}
}

func TestAPickedModelHasTheLegendToItself(t *testing.T) {
	tt := modelTester(t, modelsScreen(t))
	press(t, tt, "gemini-4-neon")
	if text := tt.Texts(); slices.Contains(text, "opus-5-5") || !slices.Contains(text, "合计") || !slices.Contains(text, "最高") || !slices.Contains(text, "12/21") {
		t.Fatal(text)
	}
	press(t, tt, "gemini-4-neon")
	if text := tt.Texts(); !slices.Contains(text, "opus-5-5") || slices.Contains(text, "最高") {
		t.Fatal(text)
	}
}

func TestADayNamesItsLargestModels(t *testing.T) {
	v := modelsScreen(t)
	day, shades := v.ModelDays[len(v.ModelDays)-2], modelShades(v.ModelDays)
	tip := pnModelDayTip("12/21", day, shades, nil).text()
	if !strings.HasPrefix(tip, "12/21  7.75B\ngpt-6.3-astra  1.00B\n") || !strings.HasSuffix(tip, "\n其余 4 个") {
		t.Fatal(tip)
	}
	if tip = pnModelDayTip("12/21", day, shades, []modelShade{{models: []string{"b"}}}).text(); tip != "12/21  7.75B\nb  650.0M" {
		t.Fatal(tip)
	}
	if tip = pnModelDayTip(v.Line.head(0), v.ModelDays[0], shades, nil).text(); tip != "12/16  没有记录" {
		t.Fatal(tip)
	}
}
