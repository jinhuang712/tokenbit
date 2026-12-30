package pages

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/tokenbit/src/index"
)

func openAt(t *testing.T, v *Screen, width, height, zoom float32) *ui.Tester {
	t.Helper()
	tt := ui.NewTesterWith(func() { panel(v, func(Selection) {}, func(string) {}) }, width, height, ui.TesterOptions{Now: pnNow(v)})
	t.Cleanup(tt.Close)
	tt.SetZoom(zoom)
	settle(t, tt)
	return tt
}

// inSight is the row of that name, and not the text in it. It has no size where
// nothing of it shows.
func inSight(tt *ui.Tester, name string) (out ui.AccessInfo) {
	for _, a := range tt.AccessAll() {
		if a.Name == name && a.Bounds.W > out.Bounds.W {
			out = a
		}
	}
	return out
}

func widest(t *testing.T, tt *ui.Tester, name string) ui.AccessInfo {
	t.Helper()
	out := inSight(tt, name)
	if out.Bounds.W == 0 {
		t.Fatalf("no %q in %q", name, tt.Texts())
	}
	return out
}

// foldModels has the page of the models as it opens.
func foldModels(t *testing.T) {
	t.Helper()
	fold := func() { pnModelState.picked.Set(nil); pnModelState.open.Set(false) }
	fold()
	t.Cleanup(fold)
}

// ---- the models ----

func usedModel(name string) index.ModelRow {
	return index.ModelRow{Model: name, Total: 196_900_000, Count: 1463, Priced: 1463, Input: 195_000_000, Cached: 192_500_000, Written: 2_500_000, Output: 1_900_000}
}

func TestAModelCardSetsItsFiguresApart(t *testing.T) {
	const long = "a-maker/a-model-whose-name-is-longer-than-its-column"
	eachLanguage(t, func(bool) {
		m := usedModel("claude-opus-5-6")
		want := Say("请求数 1,463\n每次平均用量 134.6K\n输入 Token 195.0M\n缓存读取 192.5M\n缓存写入 2.5M", "Requests 1,463\nTokens / req. 134.6K\nInput tokens 195.0M\nCache read 192.5M\nCache write 2.5M")
		if got := cardTexts(modelCard(m)); got != want {
			t.Errorf("%q, want %q", got, want)
		}
		checkCard(t, m.Model, modelCard(m), modelTip(m))
		m.Priced = 1400
		if got := cardTexts(modelCard(m)); got != want+"\n"+unpricedText(63) {
			t.Errorf("%q", got)
		}
		m.Priced, m.Model = 0, long
		if got := cardTexts(modelCard(m)); !strings.HasPrefix(got, long+"\n") || !strings.HasSuffix(got, Say("暂无该模型的价格", "This model has no price")) {
			t.Errorf("%q", got)
		}
		checkCard(t, long, modelCard(m), long+"\n"+modelTip(m))
		m.Model = strings.Repeat("x", 400)
		const lines = 4
		if c := modelCard(m); !strings.HasPrefix(c.about, m.Model+"\n") || c.parts[0][0].height(tipFits[0], c.width-2*tipPadX) > lines*tipFits[0].text {
			t.Errorf("%v high for a name without end, and a reader hears %q", c.height(), c.about)
		}
	})
}

func TestASpeedCardSaysWhatItRestsOn(t *testing.T) {
	m := speedScreen(t).Models[0]
	m.Writing.LeftOut = 3
	const want = "回复数 20\n输出 Token 9,000\n输出用时 1 分 30 秒\n每小时的回复较少，未按小时统计\n3 次回复的计时与平时相差 4 倍以上，未计入\n10% 的输出未计入，主要原因是缺少开始时间"
	if got := cardTexts(speedCard(m)); got != want {
		t.Errorf("%q", got)
	}
	m.Writing.Hourly = &index.HourlySpeed{Hours: 12, At: overviewNow}
	if got := cardTexts(speedCard(m)); !strings.Contains(got, "\n统计小时数 12\n最新一小时 12 月 22 日 16:15\n") {
		t.Errorf("%q", got)
	}
	checkCard(t, "speed", speedCard(m), speedTip(m))
}

// The tips of the rows are whole in a large window and in the smallest, at each
// zoom.
func TestTheTipsOfTheModelsFitTheWindow(t *testing.T) {
	foldModels(t)
	speed, usage := speedScreen(t), modelsScreen(t)
	for i := range speed.Models {
		if w := speed.Models[i].Writing; w != nil {
			w.LeftOut, w.Hourly = 3, &index.HourlySpeed{Hours: 1234, At: overviewNow}
		}
		usage.Models[i].Priced = 3
	}
	for name, v := range map[string]*Screen{"usage": usage, "speed": speed} {
		eachLanguage(t, func(en bool) {
			zoomedWindows(func(zoom, width, height float32) {
				tt, seen := openAt(t, v, width, height, zoom), 0
				for _, m := range v.Models {
					if row, ok := tt.AccessNamed(m.Model); ok && row.Bounds.H > (pnModelPageRow-1)*zoom { // all of it is in sight
						checkTip(t, fmt.Sprintf("%s of %s, English %v, at %v", name, m.Model, en, zoom), tt, row.Bounds, ui.Rect{W: width, H: height})
						seen++
					}
				}
				if seen == 0 {
					t.Errorf("%s at %v: no row in sight", name, zoom)
				}
			})
		})
	}
}

// New figures every few seconds leave a tip where it is, for the pointer and for
// the keyboard, and it tells the new ones.
func TestTheTipOfAModelStaysAsFiguresComeIn(t *testing.T) {
	foldModels(t)
	counted := func(count int64) *Screen {
		v := modelsScreen(t)
		v.Models[0].Count = count
		return v
	}
	for _, how := range []string{"the pointer", "the keyboard"} {
		w := openPage(t, counted(10))
		name := w.view.Peek().Models[0].Model
		if how == "the pointer" {
			w.MoveTo(widest(t, w.Tester, name).Bounds.Center())
			w.Advance(time.Second)
		} else {
			for range 60 {
				if w.Key(0, ui.KeyTab); widest(t, w.Tester, name).Focused {
					break
				}
			}
		}
		if _, _, ok := shownTip(w.Tester); !ok {
			t.Fatalf("no tip for %s: %q", how, w.Texts())
		}
		for count := int64(20); count < 23; count++ {
			w.view.Set(counted(count))
			for frame := range 30 {
				w.Frame()
				if _, texts, _ := shownTip(w.Tester); !slices.ContainsFunc(texts, func(s spot) bool { return s.name == fmt.Sprint(count) }) {
					t.Fatalf("the tip of %s does not tell the new figure at frame %d: %v", how, frame, texts)
				}
			}
		}
	}
}

// However many models share the last row, its tip names a few and says what a
// click does. One who does not see it hears of all.
func TestTheTipOfTheSharedRowIsBounded(t *testing.T) {
	const all = 60
	foldModels(t)
	for name, v := range map[string]*Screen{"models": modelsScreen(t), "subscription": subscriptionScreen()} {
		v.Models = nil
		for i := range all {
			v.Models = append(v.Models, usedModel(fmt.Sprintf("a-maker/a-model-with-a-rather-long-name-%02d", i)))
		}
		eachLanguage(t, func(bool) {
			pnModelState.open.Set(false)
			shown, leads := pnModelPageRows, Say("点按展开这 %d 个", "Click to show all %d")
			if name == "subscription" {
				shown, leads = pnModelRows-1, Say("点按前往「模型分析」查看这 %d 个", "Click to see all %d in Models")
			}
			leads = fmt.Sprintf(leads, all-shown)
			var went []Selection
			tt := ui.NewTesterWith(func() { panel(v, func(sel Selection) { went = append(went, sel) }, func(string) {}) }, leastWidth, MinHeight, ui.TesterOptions{Now: v.Now})
			defer tt.Close()
			settle(t, tt)
			tt.Scroll(ui.Point{X: 600, Y: 400}, 0, 1000)
			settle(t, tt)
			row := widest(t, tt, restTitle(all-shown))
			_, said := checkTip(t, name, tt, row.Bounds, ui.Rect{W: leastWidth, H: MinHeight})
			if len(said) != 2*restCardMost+1 || said[len(said)-1] != leads {
				t.Errorf("%s: %q", name, said)
			}
			if lines := strings.Split(row.Description, "\n"); len(lines) != all-shown+1 || lines[0] != v.Models[shown].Model+"  196.9M" {
				t.Errorf("%s: a reader hears %q", name, row.Description)
			}
			tt.ClickAt(row.Bounds.Center())
			settle(t, tt)
			if opened := pnModelState.open.Peek(); opened != (name == "models") || opened == (len(went) == 1 && went[0].Page == "models") {
				t.Errorf("%s: a click opens the others in place: %v, and leads to %v", name, opened, went)
			}
		})
	}
}
