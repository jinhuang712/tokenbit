package pages

import (
	"fmt"
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/tokenbit/src/index"
)

// ultra is the login with two pools of two windows.
func ultra() []Allowance {
	var out []Allowance
	for i, pool := range []string{"gemini", "claude-gpt"} {
		for j, minutes := range []int64{300, 10080} {
			a := left("antigravity-cli", "google-ai-ultra", "agy", minutes, float64(61+10*i+j))
			a.Pool = pool
			out = append(out, a)
		}
	}
	return out
}

// pairs are accounts of one and of two windows.
func pairs() []Allowance {
	return []Allowance{
		left("claude", "claude", "one", 300, 41), left("claude", "claude", "one", 10080, 52),
		left("codex", "chatgpt", "two", 10080, 33),
	}
}

func figuredScreen(windows []Allowance) *Screen {
	usd, hit := 5280.07, .982
	return charted(&Screen{
		Now: overviewNow, From: index.Midnight(overviewNow), Until: overviewNow, Days: overviewDays(), Windows: windows,
		Total: stats{Token: 16_715_192_378, Output: 71_500_129, Requests: 100, Priced: 100, USD: &usd, Hit: &hit},
	})
}

// quotaStarts are where the windows of each account start, from the left.
func quotaStarts(t *testing.T, tt *ui.Tester, v *Screen) [][]float32 {
	t.Helper()
	var rows [][]float32
	for _, a := range pnAccounts(v) {
		var row []float32
		for _, w := range a.windows {
			box, ok := tt.Find(pnWindowLabel(w, overviewNow))
			if !ok {
				t.Fatal("no window", w.name(), tt.Texts())
			}
			row = append(row, box.X)
		}
		rows = append(rows, row)
	}
	return rows
}

// figureStart is where a figure at the top of the page starts, with its icon.
func figureStart(t *testing.T, tt *ui.Tester, name string) float32 {
	t.Helper()
	const icon = 15 + 7 // and the space after it
	box, ok := tt.Find(name)
	if !ok {
		t.Fatal("no figure", name, tt.Texts())
	}
	return box.X - icon
}

// eachQuotaWidth draws the overview in windows of several widths.
func eachQuotaWidth(t *testing.T, v *Screen, check func(name string, tt *ui.Tester, width float32)) {
	t.Helper()
	p := openOverview(t, v)
	for _, width := range []float32{leastWidth, WindowWidth, 1308, 1746, 2560} {
		p.Resize(width, 1440)
		settle(t, p.Tester)
		name := fmt.Sprint(width, " wide")
		checkTexts(t, name, p.Tester, ui.TitleBar{})
		check(name, p.Tester, width)
	}
}

func TestFewQuotasStandBelowTheFigures(t *testing.T) {
	for name, windows := range map[string][]Allowance{"one and two": pairs(), "one each": pairs()[1:]} {
		v := figuredScreen(windows)
		eachQuotaWidth(t, v, func(at string, tt *ui.Tester, _ float32) {
			figures := []float32{figureStart(t, tt, "等价估值"), figureStart(t, tt, "缓存命中")}
			for i, row := range quotaStarts(t, tt, v) {
				if !slices.EqualFunc(row, figures[:len(row)], nearPt) {
					t.Errorf("%s, %s: row %d has its windows at %v, and the figures are at %v", name, at, i, row, figures)
				}
			}
		})
	}
}

// One account with more windows sets the columns of all.
func TestManyQuotasShareFourColumns(t *testing.T) {
	openCode := []Allowance{
		left("opencode", "opencode-go", "go", 300, 83), left("opencode", "opencode-go", "go", 10080, 57), left("opencode", "opencode-go", "go", 43200, 24),
	}
	for name, windows := range map[string][]Allowance{
		"three": slices.Concat(pairs(), openCode), "four": slices.Concat(pairs(), ultra()), "both": slices.Concat(pairs(), openCode, ultra()),
	} {
		v := figuredScreen(windows)
		eachQuotaWidth(t, v, func(at string, tt *ui.Tester, width float32) {
			gutter := pnGutter(width, pnPageMax)
			start := pnSideWidth + gutter + pnLeadWidth
			step := (width - gutter - start) / pnQuotaCells
			columns := []float32{start, start + step, start + 2*step, start + 3*step}
			for i, row := range quotaStarts(t, tt, v) {
				if !slices.EqualFunc(row, columns[:len(row)], nearPt) {
					t.Errorf("%s, %s: row %d has its windows at %v, not %v", name, at, i, row, columns)
				}
			}
		})
	}
}

func TestTheColumnsOfTheQuotas(t *testing.T) {
	few, four := []float32{pnFigureMidShare, pnFigureMidShare, pnFigureEndShare}, []float32{1, 1, 1, 1}
	for most, want := range [][]float32{few, few, few, four, four, {1, 1, 1, 1, 1}} {
		accounts := []pnAccount{{windows: make([]Allowance, min(most, 1))}, {windows: make([]Allowance, most)}}
		if got := pnQuotaColumns(accounts); !slices.Equal(got, want) {
			t.Errorf("%d windows: %v, not %v", most, got, want)
		}
	}
}
