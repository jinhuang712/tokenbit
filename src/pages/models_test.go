package pages

import (
	"slices"
	"strings"
	"testing"
	"time"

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

func TestModelDaysJoinTheLocalDay(t *testing.T) {
	today := index.Midnight(overviewNow)
	first := today.AddDate(0, 0, 1-index.DaysShown)
	days := modelDays([]index.Group{
		{Model: "a", Last: today.Add(-15 * time.Minute).UTC(), Total: 1},
		{Model: "a", Last: today.UTC(), Total: 2},
		{Model: "b", Last: today.Add(3 * time.Hour).UTC(), Total: 4},
		{Model: "b", Last: today.AddDate(0, 0, -index.DaysShown).UTC(), Total: 100},
	}, first, today)
	last := len(days) - 1
	if len(days) != index.DaysShown || days[last].Total != 6 || days[last].By["b"] != 4 || days[last-1].Total != 1 || days[0].Total != 0 {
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
	for _, picked := range []string{"", "gemini-4-neon"} {
		var sum int64
		for _, n := range day.split(shades, picked) {
			sum += n
		}
		if sum != day.Total {
			t.Errorf("picked %q: %d of %d", picked, sum, day.Total)
		}
	}
}

func modelTester(t *testing.T, v *Screen) *ui.Tester {
	t.Helper()
	pnModelState.picked.Set("")
	pnModelState.open.Set(false)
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
	if text := tt.Texts(); slices.Contains(text, "c") || !slices.Contains(text, "另外 2 个") {
		t.Fatal(text)
	}
	press(t, tt, "另外 2 个")
	if text := tt.Texts(); !slices.Contains(text, "c") || !slices.Contains(text, "收起") {
		t.Fatal(text)
	}
}

func TestAPickedModelHasTheLegendToItself(t *testing.T) {
	tt := modelTester(t, modelsScreen(t))
	press(t, tt, "gemini-4-neon")
	if text := tt.Texts(); slices.Contains(text, "opus-5-5") || !slices.Contains(text, "最高") || !slices.Contains(text, "12/21") {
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
	tip := pnModelDayTip(day, shades, "").text()
	if !strings.HasPrefix(tip, "12/21  7.75B\ngpt-6.3-astra  1.00B\n") || !strings.HasSuffix(tip, "\n另外 4 个") {
		t.Fatal(tip)
	}
	if tip = pnModelDayTip(day, shades, "b").text(); tip != "12/21  7.75B\nb  650.0M" {
		t.Fatal(tip)
	}
	if tip = pnModelDayTip(v.ModelDays[0], shades, "").text(); tip != "11/23  没有记录" {
		t.Fatal(tip)
	}
}
