package pages

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jinhuang712/tokenbit/src/index"
)

func speedScreen(t *testing.T) *Screen {
	t.Helper()
	v := modelsScreen(t)
	v.Select.View = viewSpeed
	today := index.Midnight(overviewNow)
	for i := range v.Models {
		m := &v.Models[i]
		m.Output = 10_000
		m.Writing = &index.WritingSpeed{Replies: 20, Tokens: 9000, Millis: 90_000, TPS: float64(100 + 10*i), Share: .9}
		if m.Model == "gpt-6.2-sol" {
			m.Writing = nil
			continue
		}
		for _, ago := range []int{6, 2, 1} {
			v.SpeedDays = append(v.SpeedDays, index.SpeedDay{Model: m.Model, Day: today.AddDate(0, 0, -ago), TPS: m.Writing.TPS})
		}
	}
	return v
}

func lineNames(lines []dayLine) []string {
	var out []string
	for _, l := range lines {
		out = append(out, l.name)
	}
	return out
}

func TestSpeedLinesAreTheLargestOfEachMaker(t *testing.T) {
	v := speedScreen(t)
	got := lineNames(speedLines(v, ""))
	if want := []string{"claude-opus-5-5", "claude-fable-5-2", "gpt-6.3-astra", "gemini-4-neon", "gemini-4-hydrogen"}; !slices.Equal(got, want) {
		t.Fatal(got)
	}
	// A picked model comes last, on top of the others, also one without a line of its own.
	for _, picked := range []string{"claude-opus-5-5", "d"} {
		lines := speedLines(v, picked)
		last := len(lines) - 1
		if lines[last].name != picked || lines[last].tone == pnUnpickedLine || slices.Contains(lineNames(lines[:last]), picked) || lines[0].tone != pnUnpickedLine {
			t.Fatal(picked, lines)
		}
	}
}

func TestSpeedLineFadesOnlyOverDaysWithoutUse(t *testing.T) {
	line := speedLines(speedScreen(t), "")[0]
	if days := []int{line.points[0].day, line.points[1].day, line.points[2].day}; !slices.Equal(days, []int{23, 27, 28}) {
		t.Fatal(days)
	}
	dim := 0
	stops := lineStops(line)
	for i, stop := range stops {
		if i > 0 && stop.At < stops[i-1].At {
			t.Fatal("the stops go back", stops)
		}
		if stop.Color != line.tone {
			dim++
			if stop.At <= 0 || stop.At >= 4./5 {
				t.Fatal("a day with a figure is dim", stop)
			}
		}
	}
	if dim != 2 {
		t.Fatal(stops)
	}
}

func TestSpeedScaleHasAFewRoundLabels(t *testing.T) {
	for _, c := range []struct{ top, tick float64 }{{69, 20}, {120, 50}, {163, 50}, {330, 100}, {410, 200}, {9, 5}, {0, .5}} {
		_, tick := lineScale([]dayLine{{points: []dayPoint{{0, c.top}}}})
		if tick != c.tick {
			t.Errorf("up to %.0f: every %.1f, want %.1f", c.top, tick, c.tick)
		}
	}
}

func TestBarelyUsedModelsDoNotLeadTheSpeeds(t *testing.T) {
	v := speedScreen(t)
	var got []string
	for _, m := range speedRows(v.Models, 4) {
		got = append(got, m.Model)
	}
	if want := []string{"claude-fable-5-2", "claude-opus-5-5", "gemini-4-neon", "gpt-6.3-astra", "d", "c", "b", "a", "gemini-4-hydrogen"}; !slices.Equal(got, want) {
		t.Fatal(got)
	}
}

func TestSpeedViewPicksAndTells(t *testing.T) {
	v := speedScreen(t)
	tt := modelTester(t, v)
	if text := tt.Texts(); !slices.Contains(text, "每日速度") || !slices.Contains(text, "opus-5-5") || slices.Contains(text, "gpt-6.2-sol") {
		t.Fatal(text)
	}
	press(t, tt, "claude-fable-5-2")
	if text := tt.Texts(); slices.Contains(text, "opus-5-5") {
		t.Fatal(text)
	}
	lines := speedLines(v, "")
	if tip := speedDayTip(v.ModelDays[28].At, lines, 28).text(); !strings.HasPrefix(tip, "12/21\ngemini-4-hydrogen  140\nclaude-fable-5-2  130\n") {
		t.Fatal(tip)
	}
	if tip := speedDayTip(v.ModelDays[0].At, lines, 0).text(); tip != "11/23  没有可以计时的回复" {
		t.Fatal(tip)
	}
	m := v.Models[0]
	m.Writing.LeftOut = 3
	if tip := speedTip(m); tip != "20 次回复，输出 9,000 Token，用时 1 分 30 秒\n每小时的回复太少，没有按小时比较\n3 次回复的计时与平时相差 4 倍以上，没有计入\n10% 的输出没有计入，多数缺少开始时间" {
		t.Fatal(tip)
	}
	if got := pnLength(90 * time.Minute); got != "1 小时 30 分" {
		t.Fatal(got)
	}
}
