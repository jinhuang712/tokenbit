package pages

import (
	"slices"
	"strings"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/tokenbit/src/index"
)

// freshModels has the page of the models as it opens for the first time.
func freshModels(t *testing.T) {
	t.Helper()
	fresh := func() {
		pnModelState.all()
		pnModelState.open.Set(false)
		pnModelState.usage.Set(modelOrder{})
		pnModelState.speed.Set(modelOrder{})
		pnModelState.follow = ""
	}
	fresh()
	t.Cleanup(fresh)
}

// tableNames are the rows of the table from the top.
func tableNames(tt *ui.Tester, v *Screen) []string {
	tops := map[string]float32{}
	for _, a := range tt.AccessAll() {
		if a.Role == ui.RoleButton && hasModel(v, a.Name) {
			tops[a.Name] = a.Bounds.Y
		}
	}
	names := make([]string, 0, len(tops))
	for name := range tops {
		names = append(names, name)
	}
	slices.SortFunc(names, func(a, b string) int { return int(tops[a] - tops[b]) })
	return names
}

func says(tt *ui.Tester, part string) bool {
	return strings.Contains(strings.Join(tt.Texts(), "\n"), part)
}

// row clicks the row of a model, and not its name in the legend.
func (w modelWindow) row(t *testing.T, name string) {
	t.Helper()
	w.ClickAt(widest(t, w.Tester, name).Bounds.Center())
	settle(t, w.Tester)
}

type modelWindow struct {
	*ui.Tester
	view *ui.Signal[*Screen]
}

func openModels(t *testing.T, v *Screen) modelWindow {
	t.Helper()
	freshModels(t)
	forgetFocus(t)
	w := openPage(t, v)
	return modelWindow(w)
}

func (w modelWindow) press(t *testing.T, name string) {
	t.Helper()
	if err := w.Click(name); err != nil {
		t.Fatal(err)
	}
	settle(t, w.Tester)
}

// ---- picking and comparing ----

// Each click on a row picks one model more, and a second one lets go of that
// model alone. The rows stay where they are all the while.
func TestAnyNumberOfModelsCanBePicked(t *testing.T) {
	eachLanguage(t, func(bool) {
		for _, v := range []*Screen{modelsScreen(t), speedScreen(t)} {
			w := openModels(t, v)
			before := tableNames(w.Tester, v)
			var picks []string
			for _, name := range []string{"gemini-4-neon", "claude-opus-5-5", "claude-fable-5-2", "claude-opus-5-5"} {
				if at := slices.Index(picks, name); at >= 0 {
					picks = slices.Delete(picks, at, at+1)
				} else {
					picks = append(picks, name)
				}
				w.row(t, name)
				if got := pnModelState.picked.Peek(); !slices.Equal(got, picks) {
					t.Fatalf("%q: %v are picked, not %v", v.Select.View, got, picks)
				}
				for _, row := range before {
					if a := widest(t, w.Tester, row); a.Checked != slices.Contains(picks, row) {
						t.Errorf("%q: with %v picked, the row of %s is checked: %v", v.Select.View, picks, row, a.Checked)
					}
				}
				if got := tableNames(w.Tester, v); !slices.Equal(got, before) {
					t.Errorf("%q: with %v picked the rows are %v", v.Select.View, picks, got)
				}
				if want := Say("图中突出 ", "") + Amount(int64(len(picks)), "个模型", "model"); !says(w.Tester, want) {
					t.Errorf("%q: %q is missing from %v", v.Select.View, want, w.Texts())
				}
			}
			w.press(t, Say("显示全部", "Show all"))
			if got := pnModelState.picked.Peek(); len(got) > 0 {
				t.Error("still picked:", got)
			}
		}
	})
}

func TestTwoPickedModelsAreComparedAndLeftAgain(t *testing.T) {
	eachLanguage(t, func(bool) {
		for _, v := range []*Screen{modelsScreen(t), speedScreen(t)} {
			w := openModels(t, v)
			before := tableNames(w.Tester, v)
			compare, back, apart := Say("对比这两个", "Compare these two"), Say("结束对比", "End comparison"), Say("差值", "Difference")
			w.row(t, "gemini-4-neon")
			if w.HasExactText(compare) || w.HasExactText(back) {
				t.Fatal("there is nothing to compare yet")
			}
			w.row(t, "claude-opus-5-5")
			w.press(t, compare)
			if got := tableNames(w.Tester, v); !slices.Equal(got[:2], []string{"gemini-4-neon", "claude-opus-5-5"}) || len(got) != len(before) {
				t.Error("the two are not on top of all the others", got)
			}
			if !w.HasExactText(apart) || !w.HasExactText(back) || w.HasExactText(compare) {
				t.Error("it does not compare", w.Texts())
			}
			// The way back leaves both picked, where they were.
			w.press(t, back)
			if got := tableNames(w.Tester, v); !slices.Equal(got, before) || len(pnModelState.picked.Peek()) != 2 || w.HasExactText(apart) {
				t.Error("the way back leads to", got, pnModelState.picked.Peek())
			}
			// A third one joins them, and there are no longer two to compare.
			w.press(t, compare)
			w.row(t, "claude-fable-5-2")
			if got := tableNames(w.Tester, v); !slices.Equal(got, before) || len(pnModelState.picked.Peek()) != 3 || w.HasExactText(apart) || w.HasExactText(compare) {
				t.Error("a third model leads to", got, pnModelState.picked.Peek())
			}
			w.row(t, "claude-fable-5-2")
			if w.HasExactText(apart) || !w.HasExactText(compare) {
				t.Error("letting go of the third compares by itself", w.Texts())
			}
		}
	})
}

// However many are picked, no two of them have the same colour, and what has a
// colour to itself keeps it.
func TestPickedModelsHaveColoursOfTheirOwn(t *testing.T) {
	var all []s.Color
	for _, bucket := range pnBuckets {
		all = append(all, bucket.tones[:]...)
	}
	deep, base := pnBuckets[bucketTerracotta].tones[2], pnBuckets[bucketTerracotta].base()
	for name, tones := range map[string][]s.Color{
		"three of a maker":   {deep, deep, base},
		"more than it has":   {deep, deep, deep, deep, deep, base},
		"without a colour":   {pnQuotaInk, pnQuotaInk, base},
		"as many as we have": slices.Repeat([]s.Color{base}, len(all)),
	} {
		got, seen := apartTones(tones), map[s.Color]bool{}
		for i, tone := range got {
			if seen[tone] {
				t.Errorf("%s: %v twice", name, tone)
			}
			seen[tone] = true
			if slices.Index(tones, tones[i]) == i && tone != tones[i] {
				t.Errorf("%s: the first with a colour does not keep it", name)
			}
		}
	}
	if got := apartTones([]s.Color{deep, deep, base}); got[1] != pnBuckets[bucketTerracotta].tones[1] {
		t.Error("the free colour of the maker is not taken first")
	}
}

func TestTheDifferenceIsOfWhatShows(t *testing.T) {
	a, b := usedModel("a"), usedModel("b")
	a.Total, b.Total, a.Count, b.Count = 50e6, 80e6, 1500, 300
	cost, first, second, low := 2.5, .98749, .98651, .95
	a.Estimate, a.CacheHit, b.CacheHit = &cost, &first, &second
	want := map[string][2]string{"requests": {"+1,200", "+1,200"}, "tokens": {"−30.0M", "−30.0M"}, "value": {"—", "—"}, "cache": {"0", "0"}, "output": {"0", "0"}}
	eachLanguage(t, func(bool) {
		for _, c := range usageColumnsOf(t) {
			if got := c.gap(a, b); got != want[c.key][0] {
				t.Errorf("%s: %s", c.key, got)
			}
		}
		b.CacheHit = &low
		if got, want := cacheColumn.gap(a, b), Say("+3.7 个百分点", "+3.7 pts"); got != want {
			t.Errorf("%s, not %s", got, want)
		}
		b.CacheHit = &second
	})
	a.Writing, b.Writing = &index.WritingSpeed{TPS: 100.4}, &index.WritingSpeed{TPS: 89.6}
	if got := averageColumn.gap(a, b); got != "+10" {
		t.Error("100 and 90 are", got, "apart")
	}
}

func usageColumnsOf(t *testing.T) []modelColumn {
	t.Helper()
	return analysisColumns(modelsScreen(t).Total)
}

// Both models that are compared have a colour of their own in the chart, also
// when they share one otherwise, and it is the one of their rows.
func TestComparedModelsAreToldApart(t *testing.T) {
	models := []string{"claude-a", "claude-b", "claude-c", "claude-d"}
	freshModels(t)
	v := screenOf("", models...)
	shades := modelShades(v.ModelDays)
	if toneOf(shades, "claude-c") != toneOf(shades, "claude-d") {
		t.Fatal("they do not share a colour")
	}
	pnModelState.pick("claude-c", "claude-d")
	choice := usageChoice(v, pnModelState, shades)
	c := usageChart{shades, choice.lit, pnModelState}
	tones := c.tones(legendEntry{})
	if len(tones) != 3 || tones[0] == tones[1] || tones[2] != pnUnpicked {
		t.Error("the colours are", tones)
	}
	for i, model := range []string{"claude-c", "claude-d", "claude-a"} {
		if usageTone(shades, choice.lit, model) != tones[i] {
			t.Error("the row has another colour than the chart:", model)
		}
	}
	day := v.ModelDays[3]
	if got := day.split(shades, choice.lit); !slices.Equal(got, []int64{day.By["claude-c"], day.By["claude-d"], day.By["claude-a"] + day.By["claude-b"]}) {
		t.Error("the parts of a day are", got)
	}
	v = screenOf(viewSpeed, models...)
	choice, lines := speedChoice(v, pnModelState, speedRows(v.Models, pnModelPageRows))
	last := lines[len(lines)-2:]
	if !slices.Equal(lineNames(last), []string{"claude-c", "claude-d"}) || last[0].tone == last[1].tone || len(choice.lit) != 2 {
		t.Error("the lines are", lines)
	}
	for _, line := range lines[:len(lines)-2] {
		if line.tone != pnUnpickedLine {
			t.Error(line.name, "is not gray")
		}
	}
}

// What is picked leaves the shared row, whose sums are those of the others.
func TestAPickedModelLeavesTheSharedRow(t *testing.T) {
	v := modelsScreen(t)
	v.Models = append(v.Models, usedModel("e"))
	table := usageTable(v)
	table.shown = pnModelPageRows
	table.choice.rows = []string{"d"}
	first, rest := table.split()
	if len(first) != pnModelPageRows+1 || first[len(first)-1].Model != "d" || len(rest) != 2 || rest[0].Model != "c" || rest[1].Model != "e" {
		t.Fatal(first, rest)
	}
	if sum := sumModels(rest); sum.Total != 600e6+196_900_000 {
		t.Error("the others have", sum.Total)
	}
	table.choice.rows, table.choice.beside = []string{"d", "gemini-4-neon"}, true
	if first, rest = table.split(); len(first) != pnModelPageRows || first[0].Model != "d" || first[1].Model != "gemini-4-neon" || len(first)+len(rest) != len(v.Models) {
		t.Error("compared", first, rest)
	}
	table.choice.rows = []string{"c"}
	v.Models = v.Models[:len(v.Models)-1]
	table.rows = v.Models
	if first, rest = table.split(); len(first) != len(v.Models) || len(rest) != 0 {
		t.Error("a single model stands in a shared row", rest)
	}
}

// ---- the legend ----

func TestAColourOfTheLegendStandsAloneAndComesBack(t *testing.T) {
	models := []string{"claude-opus-5-5", "claude-fable-5-2", "claude-sonnet-5-6", "claude-haiku-5-5"}
	w := openModels(t, screenOf("", models...))
	legend, _ := w.AccessNamed("sonnet-5-6 +1")
	at := legend.Bounds.Center()
	w.ClickAt(at)
	settle(t, w.Tester)
	if !w.HasExactText("sonnet-5-6 + haiku-5-5") || !w.HasExactText("1.75B") || !w.HasExactText("图中突出 2 个模型，其余 2 个为灰色") || w.HasExactText("opus-5-5") {
		t.Error("a colour of two models is not alone", w.Texts())
	}
	w.ClickAt(at) // where the first click was
	settle(t, w.Tester)
	if !w.HasExactText("opus-5-5") || w.HasExactText("sonnet-5-6 + haiku-5-5") {
		t.Error("the same click does not bring all back", w.Texts())
	}
	// A colour of one model is the same as its row.
	w.press(t, "opus-5-5")
	if row := widest(t, w.Tester, models[0]); !slices.Equal(pnModelState.picked.Peek(), models[:1]) || !row.Checked {
		t.Error("the row of the colour is not picked")
	}
	w.row(t, models[0])
	if len(pnModelState.picked.Peek()) > 0 || !w.HasExactText("opus-5-5") {
		t.Error("its row does not let go of it")
	}
}

// The line of the legend names what is picked: two with their figures, more of
// them by their makers, and no more than it has room for.
func TestTheLegendNamesWhatIsPicked(t *testing.T) {
	v := modelsScreen(t)
	w := openModels(t, v)
	picks := []string{"gemini-4-neon", "claude-opus-5-5", "gemini-4-hydrogen", "claude-fable-5-2", "gpt-6.3-astra", "gpt-6.2-sol", "a", "b"}
	named := func() []string {
		texts := w.Texts()
		texts = texts[slices.Index(texts, "显示全部模型")+1:]
		return texts[:slices.IndexFunc(texts, func(text string) bool { return strings.Contains(text, "每日用量") })]
	}
	pnModelState.pick(picks[:2]...)
	settle(t, w.Tester)
	if got := named(); len(got) != 4 || got[0] != picks[0] || got[2] != picks[1] {
		t.Error("two are named", got)
	}
	pnModelState.pick(picks[:4]...)
	settle(t, w.Tester)
	if got, want := named(), []string{"4-neon", "4-hydrogen", "opus-5-5", "fable-5-2"}; !slices.Equal(got, want) {
		t.Error("four are named", got)
	}
	pnModelState.pick(picks...)
	settle(t, w.Tester)
	if got, want := named(), []string{"4-neon", "4-hydrogen", "opus-5-5", "fable-5-2", "6.3-astra", "6.2-sol", "+2"}; !slices.Equal(got, want) {
		t.Error("eight are named", got)
	}
}

// A model of yesterday alone is on the chart of today, and has no row. Its colour
// stands alone all the same.
func TestAColourWithoutARowStandsAlone(t *testing.T) {
	for view, note := range map[string]string{"": "", viewSpeed: "图中另有 1 个模型只在今天之前有数据"} {
		w := openDay(t, Selection{Page: "models", View: view}, earlyNow, earlyUse())
		freshModels(t)
		settle(t, w.Tester)
		if note != "" && !w.HasExactText(note) || says(w.Tester, "图中共") {
			t.Errorf("%q: %v", view, w.Texts())
		}
		press(t, w.Tester, "opus-5-5")
		if !w.HasExactText("claude-opus-5-5") || w.HasExactText("6.3-astra") || !w.HasExactText("图中突出 1 个模型，其余 1 个为灰色") || len(pnModelState.picked.Peek()) > 0 {
			t.Errorf("%q: it is not alone: %v", view, w.Texts())
		}
		press(t, w.Tester, "显示全部")
		if !w.HasExactText("6.3-astra") || !w.HasExactText("opus-5-5") {
			t.Errorf("%q: the others do not come back: %v", view, w.Texts())
		}
	}
}

func TestThePointerOnTheLegendLightsAColour(t *testing.T) {
	for _, view := range []string{"", viewSpeed} {
		w := openModels(t, screenOf(view, "claude-opus-5-5", "gpt-6.3-astra", "gemini-4-neon"))
		blocks := func() (claude, openai int) {
			img, chart := w.Image(), ui.Rect{X: pnSideWidth + pnPageSide + pnAxisRoom, Y: 95, W: 600, H: pnModelPlot}
			alpha := float32(1)
			if view == "" {
				alpha = pnUsageBlocks
			}
			claude, _, _ = inks(img, chart, blockTone(t, pnBuckets[bucketTerracotta].base(), alpha))
			openai, _, _ = inks(img, chart, blockTone(t, pnBuckets[bucketJade].base(), alpha))
			return claude, openai
		}
		claude, openai := blocks()
		if openai == 0 || view == "" && claude == 0 { // a thin line may lie between two rows of pixels
			t.Fatal(view, "the chart does not have both", claude, openai)
		}
		box, _ := w.AccessNamed("opus-5-5")
		w.MoveTo(box.Bounds.Center())
		w.Advance(100 * time.Millisecond)
		if one, other := blocks(); one != claude || other != 0 {
			t.Error(view, "the pointer leaves", one, "of", claude, "and", other)
		}
		w.view.Set(w.view.Peek().withoutRefresh()) // new figures under the pointer
		settle(t, w.Tester)
		if _, other := blocks(); other != 0 {
			t.Error(view, "new figures bring back", other)
		}
		w.MoveTo(ui.Point{})
		settle(t, w.Tester)
		if one, other := blocks(); one != claude || other != openai {
			t.Error(view, "the colours do not come back", one, other)
		}
	}
}

func TestThePointedLineIsOnTopOfGrayOnes(t *testing.T) {
	lines := speedLines(speedScreen(t), "")
	got := pointedSpeedLines(lines, legendEntry{viewSpeed, lines[1].name})
	last := len(got) - 1
	if len(got) != len(lines) || got[last].name != lines[1].name || got[last].tone != lines[1].tone || slices.ContainsFunc(got[:last], func(l dayLine) bool { return l.tone != pnUnpickedLine }) {
		t.Error(lineNames(got))
	}
	for _, other := range []legendEntry{{}, {"", lines[1].name}} { // of no chart, and of the other one
		if got := pointedSpeedLines(lines, other); !slices.EqualFunc(got, lines, func(a, b dayLine) bool { return a.name == b.name && a.tone == b.tone }) {
			t.Error(other, "changes the lines", lineNames(got))
		}
	}
}

// The legend and the table tell how many models there are. The line between them
// is for what they do not tell.
func TestTheLineOverTheTableTellsWhatIsMissing(t *testing.T) {
	eachLanguage(t, func(bool) {
		untimed := Say("另有 1 个模型计时数据不足，未列出", "1 model not listed: too little timing data")
		for name, c := range map[string]struct {
			v          *Screen
			note, part string
		}{
			"usage with shared colours": {v: modelsScreen(t)},
			"usage of one model":        {v: screenOf("", "claude-a")},
			"speeds of some":            {speedScreen(t), untimed, Say("图中显示 6 / 9", "6 of 9 plotted")},
			"speeds of all":             {v: screenOf(viewSpeed, "claude-a", "gpt-a")},
		} {
			w := openModels(t, c.v)
			head := widest(t, w.Tester, Say("模型", "Model")).Bounds
			var between []string
			for _, a := range w.AccessAll() {
				if a.Role == ui.RoleText && a.Bounds.Y < head.Y && a.Bounds.Y+a.Bounds.H > head.Y-pnModelNote+1 {
					between = append(between, a.Name)
				}
			}
			if got := strings.Join(between, " "); got != c.note {
				t.Errorf("%s: %q is over the table, not %q", name, got, c.note)
			}
			if c.part == "" {
				if says(w.Tester, Say("图中显示", "plotted")) {
					t.Errorf("%s: a part is said to be drawn: %v", name, w.Texts())
				}
				continue
			}
			// It stands beside the name of the first column, before the next one.
			part, next := widest(t, w.Tester, c.part).Bounds, widest(t, w.Tester, Say("最低", "Lowest")).Bounds
			if part.X < head.X+head.W || part.X+part.W > next.X || part.Center().Y < head.Y || part.Center().Y > head.Y+head.H {
				t.Errorf("%s: %v is not between %v and %v", name, part, head, next)
			}
		}
	})
}

// A picked model gets a line, and the head of the table counts it.
func TestTheHeadCountsTheLinesOfTheTable(t *testing.T) {
	w := openModels(t, speedScreen(t))
	for _, c := range []struct{ model, want string }{{"claude-opus-5-5", "图中显示 6 / 9"}, {"c", "图中显示 7 / 9"}} {
		w.row(t, c.model)
		if !w.HasExactText(c.want) {
			t.Errorf("%s: %q is missing from %v", c.model, c.want, w.Texts())
		}
	}
	rows := []index.ModelRow{{Model: "a"}, {Model: "b"}}
	for want, lines := range map[string][]dayLine{"": {{name: "early"}}, "图中显示 1 / 2": {{name: "early"}, {name: "b"}}} {
		if got := drawnPart(rows, lines); got != want {
			t.Errorf("%v: %q, not %q", lineNames(lines), got, want)
		}
	}
	if got := drawnPart(rows, []dayLine{{name: "a"}, {name: "b"}}); got != "" {
		t.Errorf("all are drawn, and it says %q", got)
	}
}

// The line comes and goes in the room between the chart and the table, so the
// rows stay under the pointer, and a second click lets go of the first.
func TestAPickLeavesTheRowsInPlace(t *testing.T) {
	for _, v := range []*Screen{modelsScreen(t), speedScreen(t), screenOf(viewSpeed, "gemini-4-neon", "claude-opus-5-5")} {
		w := openModels(t, v)
		top := func() float32 { return widest(t, w.Tester, "模型").Bounds.Y }
		row, head := widest(t, w.Tester, "gemini-4-neon").Bounds, top()
		at := ui.Point{X: row.Center().X, Y: row.Y + 1}
		for _, want := range [][]string{{"gemini-4-neon"}, nil} {
			w.ClickAt(at)
			settle(t, w.Tester)
			if got := pnModelState.picked.Peek(); !slices.Equal(got, want) {
				t.Errorf("%q: a click where the row was leads to %v, not %v", v.Select.View, got, want)
			}
			if top() != head {
				t.Errorf("%q: the table moves from %.0f to %.0f", v.Select.View, head, top())
			}
		}
		w.row(t, "gemini-4-neon")
		w.row(t, "claude-opus-5-5")
		w.press(t, "对比这两个")
		if top() != head {
			t.Errorf("%q: a comparison moves the table from %.0f to %.0f", v.Select.View, head, top())
		}
	}
}

// The blocks round a small model away, so the line over the table says that it
// may not show.
func TestAModelUnderABlockSaysSo(t *testing.T) {
	v := screenOf("", "claude-a", "gpt-a")
	for i := range v.ModelDays {
		if day := &v.ModelDays[i]; day.Total > 0 {
			day.Total, day.By["gpt-a"] = day.Total-day.By["gpt-a"]+1e6, 1e6
		}
	}
	w := openModels(t, v)
	w.row(t, "claude-a")
	if says(w.Tester, "不足一格") {
		t.Error("a large model is said to be small")
	}
	w.row(t, "claude-a")
	w.row(t, "gpt-a")
	if !w.HasExactText("图中突出 1 个模型，其余 1 个为灰色；gpt-a 用量不足一格，图中可能不显示") {
		t.Error(w.Texts())
	}
	// Several of them are counted, so that the line has room for it.
	v = screenOf("", "claude-a", "gpt-a", "gpt-b", "gpt-c")
	for i := range v.ModelDays {
		if day := &v.ModelDays[i]; day.Total > 0 {
			day.By["claude-a"], day.By["gpt-a"], day.By["gpt-b"], day.By["gpt-c"] = 1e9, 1e6, 1e6, 1e6
			day.Total = 1e9 + 3e6
		}
	}
	w = openModels(t, v)
	pnModelState.pick("claude-a", "gpt-a", "gpt-b")
	settle(t, w.Tester)
	if !w.HasExactText("图中突出 3 个模型，其余 1 个为灰色；其中 2 个用量不足一格，图中可能不显示") {
		t.Error(w.Texts())
	}
}

// ---- the lines of the speeds ----

// The fastest model of the table has a line, with a colour to itself, and the
// rows show the colours of the lines.
func TestTheFastestModelOfTheTableIsDrawn(t *testing.T) {
	for name, models := range map[string][]string{
		"in a shared colour":    {"claude-a", "gpt-a", "gemini-a", "claude-b", "claude-c"},
		"no colour left":        {"claude-a", "claude-b", "claude-c", "claude-d"},
		"with every colour":     everyMaker,
		"of an unknown maker":   {"claude-a", "gpt-a", "someone-1"},
		"the largest of a kind": {"gpt-a", "claude-a"},
	} {
		v := screenOf(viewSpeed, models...)
		lines, rows := speedLines(v, ""), speedRows(v.Models, pnModelPageRows)
		if !hasLine(lines, rows[0].Model) {
			t.Errorf("%s: %s is not among %v", name, rows[0].Model, lineNames(lines))
		}
		tones := map[s.Color]bool{}
		for _, line := range lines {
			tones[line.tone] = true
		}
		if len(tones) != len(lines) || len(lines) > maxChartShades {
			t.Errorf("%s: %d colours for %d lines", name, len(tones), len(lines))
		}
	}
	v := speedScreen(t)
	v.SpeedDays = slices.DeleteFunc(v.SpeedDays, func(d index.SpeedDay) bool { return d.Model == "d" })
	if got := lineNames(speedLines(v, "")); slices.Contains(got, "d") || !slices.Contains(got, "c") {
		t.Error("the fastest one with a line is not drawn", got)
	}
}

// A model that is picked and has no speeds says so, and the others stay.
func TestAPickedModelWithoutSpeedsSaysWhy(t *testing.T) {
	eachLanguage(t, func(bool) {
		v := speedScreen(t)
		v.Models[1].Writing.Replies = fewestReplies - 1
		v.SpeedDays = slices.DeleteFunc(v.SpeedDays, func(d index.SpeedDay) bool { return d.Model == "gemini-4-neon" || d.Model == "b" })
		for model, why := range map[string]string{
			"gpt-6.2-sol":   Say("没有可计时的回复，未绘制", "no timed replies, so not drawn"),
			"gemini-4-neon": Say("可计时的回复较少，未绘制", "too few timed replies to draw"),
			"b":             Say("每天的回复较少，未绘制", "too few replies per day to draw"),
		} {
			w := openModels(t, v)
			pnModelState.picked.Set([]string{model})
			settle(t, w.Tester)
			if !w.HasExactText(model+Say("：", ": ")+why) || !w.HasExactText("opus-5-5") {
				t.Errorf("%s: %v", model, w.Texts())
			}
			w.press(t, Say("显示全部", "Show all"))
			if says(w.Tester, why) || len(pnModelState.picked.Peek()) > 0 {
				t.Error(model, "stays picked")
			}
		}
		// Beside one that has a line, only the other is in the chart.
		w := openModels(t, v)
		pnModelState.pick("claude-opus-5-5", "b")
		pnModelState.beside.Set(true)
		settle(t, w.Tester)
		if !says(w.Tester, "b"+Say("：", ": ")) || w.HasExactText("fable-5-2") || !w.HasExactText(Say("差值", "Difference")) {
			t.Error("one of two without a line:", w.Texts())
		}
	})
}

// ---- the keyboard ----

func (w modelWindow) tabTo(t *testing.T, name string) {
	t.Helper()
	for range 80 {
		if w.Key(0, ui.KeyTab); w.Focused(name) {
			return
		}
	}
	t.Fatal("Tab does not come to", name)
}

func (w modelWindow) enter(t *testing.T, then string) {
	t.Helper()
	w.Key(0, ui.KeyEnter)
	settle(t, w.Tester)
	if !w.Focused(then) {
		var on []string
		for _, a := range w.AccessAll() {
			if a.Focused {
				on = append(on, a.Name)
			}
		}
		t.Fatalf("the keyboard is on %q, not on %q", on, then)
	}
}

func TestTheKeyboardStaysWithWhatItPicks(t *testing.T) {
	for _, v := range []*Screen{modelsScreen(t), speedScreen(t)} {
		t.Run("view "+v.Select.View, func(t *testing.T) { // one window at a time, for they share what is picked
			w := openModels(t, v)
			w.tabTo(t, "4-neon")
			w.enter(t, "显示全部模型")
			w.enter(t, "4-neon")
			w.enter(t, "显示全部模型")
			w.tabTo(t, "claude-fable-5-2")
			w.enter(t, "claude-fable-5-2")
			w.tabTo(t, "对比这两个")
			w.enter(t, "结束对比")
			if got := pnModelState.picked.Peek(); !slices.Equal(got, []string{"gemini-4-neon", "claude-fable-5-2"}) {
				t.Fatal("the keyboard compares", got)
			}
			if got := tableNames(w.Tester, v)[1]; got != "claude-fable-5-2" {
				t.Error("its row is not on top", got)
			}
			w.view.Set(v) // new figures
			settle(t, w.Tester)
			if !w.Focused("结束对比") {
				t.Error("new figures take the keyboard away")
			}
			w.enter(t, "对比这两个")
			w.tabTo(t, "显示全部")
			w.enter(t, "模型") // the next stop
		})
	}
}
