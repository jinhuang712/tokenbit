package pages

import (
	"slices"
	"strings"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"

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
			v.SpeedDays = append(v.SpeedDays, index.SpeedDay{Model: m.Model, At: today.AddDate(0, 0, -ago), TPS: m.Writing.TPS})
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

func TestSpeedLinesAreTheLargestOfEachMakerAndTheFastest(t *testing.T) {
	v := speedScreen(t)
	got := lineNames(speedLines(v, ""))
	if want := []string{"claude-opus-5-5", "claude-fable-5-2", "gpt-6.3-astra", "gemini-4-neon", "gemini-4-hydrogen", "d"}; !slices.Equal(got, want) {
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

// A line has the colour that its model has in the chart of the usage.
func TestSpeedLinesHaveTheColoursOfTheUsage(t *testing.T) {
	for name, c := range map[string]struct {
		models, want []string
		tones        []s.Color
	}{
		"one maker": {
			[]string{"claude-a", "claude-b", "claude-c", "claude-d"}, []string{"claude-a", "claude-b", "claude-d"},
			pnBuckets[bucketTerracotta].tones[:],
		},
		"extra makers": {
			[]string{"deepseek-a", "gpt-a", "kimi-a", "deepseek-b", "unknown"}, []string{"gpt-a", "deepseek-a", "deepseek-b", "kimi-a", "unknown"},
			[]s.Color{pnBuckets[bucketJade].base(), pnBuckets[bucketAmethyst].base(), pnBuckets[bucketAmethyst].variance(1), pnBuckets[bucketRose].base(), pnBuckets[bucketOchre].base()},
		},
	} {
		lines := speedLines(screenOf(viewSpeed, c.models...), "")
		if got := lineNames(lines); !slices.Equal(got, c.want) {
			t.Errorf("%s: %v", name, got)
			continue
		}
		for i, line := range lines {
			if line.tone != c.tones[i] {
				t.Errorf("%s: %s is %v, want %v", name, line.name, line.tone, c.tones[i])
			}
		}
	}
}

func TestSpeedLegendTellsTheWholeName(t *testing.T) {
	v := screenOf(viewSpeed, longNames...)
	checkSmallest(t, "speeds of long names", v)
	tt := modelTester(t, v)
	named := func() (n int) {
		for _, text := range tt.Texts() {
			if text == longNames[0] {
				n++
			}
		}
		return n
	}
	before := named()
	if err := tt.Hover(shortModel(longNames[0])); err != nil {
		t.Fatal(err)
	}
	tt.Advance(2 * time.Second)
	if after := named(); after != before+1 {
		t.Errorf("the name shows %d times, and %d under the pointer", before, after)
	}
}

func TestSpeedLineBreaksAtMissingSamples(t *testing.T) {
	points := []dayPoint{{0, 100}, {4, 120}, {5, 118}, {7, 92}}
	for _, want := range [][]dayPoint{points[:1], points[1:3], points[3:]} {
		run, rest := continuous(points)
		if !slices.Equal(run, want) {
			t.Fatalf("got %v, want %v", run, want)
		}
		points = rest
	}
	if len(points) != 0 {
		t.Errorf("unexpected trailing points %v", points)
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
	if tip := speedDayTip(v.Line.head(5), lines, 5).text(); !strings.HasPrefix(tip, "12/21\nd  190\ngemini-4-hydrogen  140\nclaude-fable-5-2  130\n") {
		t.Fatal(tip)
	}
	if tip := speedDayTip(v.Line.head(1), lines, 1).text(); tip != "12/17  暂无速度数据" {
		t.Fatal(tip)
	}
	m := v.Models[0]
	m.Writing.LeftOut = 3
	if tip := speedTip(m); tip != "20 次回复，输出 9,000 Token，用时 1 分 30 秒\n每小时的回复较少，未按小时统计\n3 次回复的计时与平时相差 4 倍以上，未计入\n10% 的输出未计入，主要原因是缺少开始时间" {
		t.Fatal(tip)
	}
	if got := pnLength(90 * time.Minute); got != "1 小时 30 分" {
		t.Fatal(got)
	}
}

// Replies can have times and still be too few in each hour or day. The chart
// then says so, and does not deny what the table below it shows.
func TestFewRepliesAreNotNone(t *testing.T) {
	const none = "没有可计时的回复"
	for _, c := range []struct {
		name    string
		r       timeRange
		replies int
		shows   string
	}{
		{"hours", timeRange{}, 20, "每小时的回复较少，未按小时统计"},
		{"days", lastDays(7), 6, "每天的回复较少，未按天统计"},
		{"a few", timeRange{}, 3, "可计时的回复较少，暂不统计"},
		{"none", timeRange{}, 0, "今天" + none},
	} {
		v := modelsOver(Selection{Page: "models", View: viewSpeed, timeRange: c.r}, overviewNow.Add(-time.Hour))
		v.SpeedDays = nil
		if c.replies == 0 {
			v.Models[0].Writing = nil
		} else {
			v.Models[0].Writing.Replies = c.replies
		}
		text := modelTester(t, v).Texts()
		if !slices.Contains(text, c.shows) {
			t.Errorf("%s: %q is missing from %v", c.name, c.shows, text)
		}
		if says := strings.Contains(strings.Join(text, " "), none); says != (c.replies == 0) {
			t.Errorf("%s: it says that there are none: %v", c.name, says)
		}
		if row := slices.Contains(text, "gpt-6.3-astra"); row != (c.replies >= fewestReplies) {
			t.Errorf("%s: the table has the model: %v", c.name, row)
		}
	}
}
