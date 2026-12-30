package pages

import (
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/tokenbit/src/index"
)

func modelNames(rows []index.ModelRow) []string {
	var out []string
	for _, m := range rows {
		out = append(out, m.Model)
	}
	return out
}

// Figures go by their value and not by their text, and a model without one is
// last both ways.
func TestModelsGoByAnyColumn(t *testing.T) {
	v := modelsScreen(t)
	valueA, hitA, valueB, hitB := 120., .25, 9.5, .5
	v.Models = []index.ModelRow{
		{Model: "b", Total: 900e6, Count: 9, Output: 3, Estimate: &valueB, CacheHit: &hitB},
		{Model: "c", Total: 80e6, Count: 1000, Output: 2},
		{Model: "a", Total: 7000, Count: 20, Output: 1, Estimate: &valueA, CacheHit: &hitA},
	}
	table := usageTable(v)
	table.columns = analysisColumns(v.Total)
	for column, want := range map[string][2][]string{
		byModel:    {{"c", "b", "a"}, {"a", "b", "c"}},
		"requests": {{"c", "a", "b"}, {"b", "a", "c"}},
		"tokens":   {{"b", "c", "a"}, {"a", "c", "b"}},
		"value":    {{"a", "b", "c"}, {"b", "a", "c"}},
		"cache":    {{"b", "a", "c"}, {"a", "b", "c"}},
		"":         {{"b", "c", "a"}, {"b", "c", "a"}},
	} {
		for i, up := range []bool{false, true} {
			table.order = modelOrder{column, up}
			if got := modelNames(table.sorted()); !slices.Equal(got, want[i]) {
				t.Errorf("by %q, up %v: %v", column, up, got)
			}
		}
	}
	if got := modelNames(v.Models); !slices.Equal(got, []string{"b", "c", "a"}) {
		t.Error("the figures of the page have changed", got)
	}
	speeds := modelTable{columns: speedColumns, rows: []index.ModelRow{
		{Model: "none", Writing: &index.WritingSpeed{TPS: 200}},
		{Model: "slow", Writing: &index.WritingSpeed{TPS: 90, Hourly: &index.HourlySpeed{Min: 9, Max: 100}}},
		{Model: "fast", Writing: &index.WritingSpeed{TPS: 100, Hourly: &index.HourlySpeed{Min: 80, Max: 120}}},
	}}
	for order, want := range map[modelOrder][]string{
		{"low", false}: {"fast", "slow", "none"}, {"low", true}: {"slow", "fast", "none"}, {"average", true}: {"slow", "fast", "none"},
	} {
		speeds.order = order
		if got := modelNames(speeds.sorted()); !slices.Equal(got, want) {
			t.Errorf("%v: %v", order, got)
		}
	}
}

// A column goes from the largest first to the smallest first and back to how the
// rows come, by the pointer and by the keyboard, and tells which way it goes.
func TestTheNamesOfTheColumnsOrderTheRows(t *testing.T) {
	eachLanguage(t, func(bool) {
		v := modelsScreen(t)
		for i := range v.Models {
			v.Models[i].Count = int64(i%4)*100 + int64(i)
		}
		w := openModels(t, v)
		usual := tableNames(w.Tester, v)
		check := func(head string, want ui.SortDirection, first string) {
			t.Helper()
			for _, a := range w.AccessAll() {
				if a.Role == ui.RoleColumnHeader && (a.Name == head) != (a.Sort != ui.SortNone) {
					t.Errorf("%s goes %v while the rows go by %s", a.Name, a.Sort, head)
				}
				if a.Role == ui.RoleColumnHeader && a.Name == head && a.Sort != want {
					t.Errorf("%s goes %v, not %v", head, a.Sort, want)
				}
			}
			if got := tableNames(w.Tester, v)[0]; got != first {
				t.Errorf("by %s %v the first is %s, not %s", head, want, got, first)
			}
		}
		tokens, requests, model := Say("Token", "Tokens"), Say("请求数", "Requests"), Say("模型", "Model")
		check(tokens, ui.SortDescending, usual[0])
		w.tabTo(t, requests)
		w.enter(t, requests)
		check(requests, ui.SortDescending, "b")
		w.enter(t, requests)
		check(requests, ui.SortAscending, usual[0])
		w.enter(t, requests)
		check(tokens, ui.SortDescending, usual[0])
		w.press(t, tokens)
		check(tokens, ui.SortAscending, "d")
		w.press(t, model)
		check(model, ui.SortAscending, "a")
		if got := tableNames(w.Tester, v); len(got) != len(usual) {
			t.Error("rows are missing from another order", got)
		}
	})
}

// The speeds come with the little used models last, which no column tells.
func TestTheSpeedsHaveAnOrderOfTheirOwn(t *testing.T) {
	average := func(w modelWindow) ui.SortDirection {
		head, ok := w.AccessByRole(ui.RoleColumnHeader, "平均")
		if !ok {
			t.Fatal("no column", w.Texts())
		}
		return head.Sort
	}
	w := openModels(t, speedScreen(t))
	if got := average(w); got != ui.SortDescending {
		t.Error("the fastest first is", got)
	}
	v := screenOf(viewSpeed, everyMaker...)
	w = openModels(t, v)
	if got := average(w); got != ui.SortNone || tableNames(w.Tester, v)[0] != everyMaker[pnModelPageRows-1] {
		t.Error("the largest models are not first", got, tableNames(w.Tester, v))
	}
	w.press(t, "平均")
	if got := average(w); got != ui.SortDescending || tableNames(w.Tester, v)[0] != everyMaker[len(everyMaker)-1] {
		t.Error("the fastest of all is not first", got, tableNames(w.Tester, v))
	}
}

// ---- the shares ----

func TestSharesTellNoneSomeAndAll(t *testing.T) {
	for _, c := range []struct {
		part, whole float64
		want        string
	}{{0, 10, "0%"}, {1, 1000, "<1%"}, {1, 100, "1%"}, {264, 1000, "26%"}, {9999, 10000, ">99%"}, {10, 10, "100%"}} {
		if got := shareText(c.part, c.whole); got != c.want {
			t.Errorf("%v of %v: %s, not %s", c.part, c.whole, got, c.want)
		}
	}
}

// The shares are of the whole range, and a model without a price has none.
func TestRowsTellTheirShareOfTheRange(t *testing.T) {
	v := modelsScreen(t)
	part, total := 30., 40.
	v.Models[0].Count, v.Models[0].Priced, v.Models[0].Estimate, v.Total.USD = 25, 25, &part, &total
	v.Total.Requests, v.Total.Token = 100, 4e9
	texts := openModels(t, v).Texts()
	for model, want := range map[string][]string{
		"gpt-6.3-astra": {"25", "25%", "1.00B", "25%", "$30.00", "75%", "—", "0"},
		"gemini-4-neon": {"10", "10%", "950.0M", "24%", "—", "—", "0"},
	} {
		i := 0
		for at, text := range texts {
			if text == model {
				i = at + 1
			}
		}
		got := texts[i:min(i+len(want), len(texts))]
		if !slices.Equal(got, want) {
			t.Errorf("%s: %q, not %q", model, got, want)
		}
	}
}

// Every state of the page fits the smallest window in both languages.
func TestPickedAndComparedModelsFitTheSmallestWindow(t *testing.T) {
	eachLanguage(t, func(bool) {
		for _, view := range []string{"", viewSpeed} {
			v := screenOf(view, longNames...)
			total, value, hit := 1_234_567., 123_456., .987
			v.Total.USD, v.Total.Requests = &total, 9_876_543
			for i := range v.Models {
				v.Models[i].Estimate, v.Models[i].Count, v.Models[i].Priced = &value, 1_234_567, 1_000_000
				v.Models[i].CacheHit, v.Models[i].Output = &hit, 123_400_000
				v.Models[i].Writing.Hourly = &index.HourlySpeed{Min: 1, Median: 1000, Max: 2000, Latest: 100}
			}
			for name, picks := range map[string][]string{"none": nil, "picked": longNames[:1], "two": longNames[:2], "compared": longNames[:2], "all": longNames} {
				freshModels(t)
				pnModelState.pick(picks...)
				pnModelState.beside.Set(name == "compared")
				checkSmallest(t, view+" "+name, v)
			}
		}
	})
}
