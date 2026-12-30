package pages

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jinhuang712/tokenbit/src/index"
)

func TestReportTellsTheLargestChanges(t *testing.T) {
	eachLanguage(t, func(bool) {
		v := reportScreen()
		v.Total.Priced = 50
		v.Weekly.Subscriptions[1].Partial = false
		want := []string{
			Say("用量 1.0M → 5.0M（5 倍），其中 gpt-6.3-astra 0 → 3.0M", "Usage 1.0M → 5.0M (5×), with gpt-6.3-astra 0 → 3.0M"),
			Say("等价估值 $100 → $450（4 倍），其中 ChatGPT $20 → $300", "API value $100 → $450 (4×), with ChatGPT $20 → $300"),
		}
		if got := weekStory(v); !slices.Equal(got, want) {
			t.Errorf("%q, not %q", got, want)
		}
	})
}

// Without all prices a change of the value is no measure, and a plan that lacks
// some is not named for it.
func TestReportDoesNotMeasureWhatLacksPrices(t *testing.T) {
	eachLanguage(t, func(bool) {
		v := reportScreen()
		incomplete := Say("（仅计有价格的请求，变化不完整）", " (priced requests only, so the change is incomplete)")
		if got, want := moneyStory(v).text, Say("等价估值 $100 → $450+", "API value $100 → $450+")+incomplete; got != want {
			t.Errorf("%q", got)
		}
		v.Weekly.Subscriptions[0].Partial, v.Weekly.Subscriptions[1].Partial = true, false
		v.Weekly.Subscriptions[1].USD = change(80, 90)
		if got := moneyStory(v).text; !strings.HasSuffix(got, incomplete) {
			t.Errorf("a plan that moved little, or lacks prices, is named: %q", got)
		}
		v.Total.USD, v.Total.Priced = nil, 0
		if got := moneyStory(v); !got.must || got.text != Say("等价估值缺少价格信息，无法比较", "API value has no prices to compare") {
			t.Errorf("%+v", got)
		}
	})
	row := moneyRow(func() *Screen { v := reportScreen(); v.Previous.Priced = 7; return v }())
	if row.moreBefore != "+" || row.more != "+" || row.tip != "上周同期：2 次请求缺少价格信息，未计入\n本周：1 次请求缺少价格信息，未计入\n缺价时不计算变化" {
		t.Errorf("%+v", row)
	}
}

func TestReportExplainsASpeedThatGoesTheOtherWay(t *testing.T) {
	one, all := 9., 80.
	models := func(speeds ...index.Change) []index.WeekModel {
		var out []index.WeekModel
		for i, speed := range speeds {
			out = append(out, index.WeekModel{Model: string(rune('a' + i)), Tokens: change(1, float64(100-i)), Speed: speed})
		}
		return out
	}
	slower, faster := change(140, 130), change(60, 90)
	for _, c := range []struct {
		all    index.Change
		models []index.WeekModel
		zh, en string
		must   bool
	}{
		{change(80, 110), models(slower, slower, faster), "平均速度 80 → 110（+38%），但用量最多的 2 个模型变慢；平均值还包含未列出的模型", "Average speed 80 → 110 tokens/s (+38%), but the 2 most used models slowed; the average has other models in it", true},
		{change(80, 110), models(slower, faster, faster), "平均速度 80 → 110（+38%），但 a 变慢；平均值还包含未列出的模型", "Average speed 80 → 110 tokens/s (+38%), but a slowed; the average has other models in it", true},
		{change(110, 80), models(faster, slower), "平均速度 110 → 80（−27%），但 a 变快", "Average speed 110 → 80 tokens/s (−27%), but a sped up", true},
		{change(80, 110), models(faster, index.Change{Now: &one}, slower), "平均速度 80 → 110（+38%）", "Average speed 80 → 110 tokens/s (+38%)", false},
		{change(100, 102), models(slower, slower), "平均速度 100 → 102（+2%）", "Average speed 100 → 102 tokens/s (+2%)", false},
		{index.Change{Now: &all}, models(slower), "", "", false},
	} {
		eachLanguage(t, func(bool) {
			v := &Screen{Weekly: &index.Weekly{Speed: c.all, Models: c.models}}
			if got := speedStory(v); got.text != Say(c.zh, c.en) || got.must != c.must {
				t.Errorf("%+v, not %q", got, Say(c.zh, c.en))
			}
		})
	}
}

func TestReportTellsAQuotaInPoints(t *testing.T) {
	one, previous := 9., 90.
	plan := func(sub string, quota index.Change) index.WeekSubscription {
		return index.WeekSubscription{Subscription: sub, Quota: quota}
	}
	for _, c := range []struct {
		plans []index.WeekSubscription
		want  string
	}{
		{nil, ""},
		{[]index.WeekSubscription{plan("chatgpt", change(90, 60))}, ""}, // it is the figure itself
		{[]index.WeekSubscription{plan("claude", change(10, 20)), plan("chatgpt", change(90, 60))}, "，两周均为 ChatGPT"},
		{[]index.WeekSubscription{plan("claude", change(20, 60)), plan("chatgpt", change(90, 30))}, "，ChatGPT → Claude"},
		{[]index.WeekSubscription{plan("claude", change(55, 60)), plan("chatgpt", index.Change{Before: &previous})}, "，ChatGPT → Claude"},
	} {
		if got := quotaStory(&index.Weekly{Quota: change(90, 60), Subscriptions: c.plans}); got.text != "最高周额度使用率 90% → 60%（−30 个百分点）"+c.want || got.size != 30 {
			t.Errorf("%+v, not %q", got, c.want)
		}
	}
	if got := quotaStory(&index.Weekly{Quota: index.Change{Now: &one}}); got.text != "" {
		t.Errorf("%+v", got)
	}
	english(t)
	if got := pointsText(98, 64) + pointsText(5, 5.2); got != "−34 pp0 pp" {
		t.Error(got)
	}
}

func TestReportWithoutAWeekToCompare(t *testing.T) {
	v := reportScreen()
	v.Previous = stats{}
	check := func(want ...string) {
		t.Helper()
		if got := weekStory(v); !slices.Equal(got, want) {
			t.Errorf("%q, not %q", got, want)
		}
	}
	check("上周同期没有用量记录，无法比较")
	v.Select.Week = 1
	check("前一周没有用量记录，无法比较")
	v.Total = stats{}
	check()
	still := 100.0
	v.Total = stats{Token: 1_000_000, Requests: 9, Priced: 9, USD: &still}
	v.Previous = v.Total
	v.Weekly = &index.Weekly{Speed: change(100, 101)}
	check("与前一周相比变化不大")
	v.Weekly = nil
	check()
}

func TestReportNamesTheDaysThatItCompares(t *testing.T) {
	eachLanguage(t, func(bool) {
		v := reportScreen()
		for week, want := range [][]string{
			{Say("上周同期", "Last week by now"), Say("12/14 – 12/15 16:15", "Dec 14 – Dec 15, 16:15"), Say("本周", "This week"), Say("12/21 – 12/22 16:15", "Dec 21 – Dec 22, 16:15")},
			{Say("前一周", "The week before"), Say("12/07 – 12/13", "Dec 7 – Dec 13"), Say("上周", "Last week"), Say("12/14 – 12/20", "Dec 14 – Dec 20")},
		} {
			if v.Select.Week = week; week == 1 {
				v.From, v.Until = v.From.AddDate(0, 0, -7), v.From
			}
			tt := openAt(t, v, leastWidth, MinHeight, 1)
			checkTexts(t, "the report", tt, systemButtons["none"])
			for _, text := range want {
				if !tt.HasExactText(text) {
					t.Errorf("week %d: no %q in %q", week, text, tt.Texts())
				}
			}
		}
	})
	if got := weekSpan(time.Time{}, overviewNow); got != "" {
		t.Error(got)
	}
}

func TestWeeklyPeaksAndIncompletePrices(t *testing.T) {
	v := reportScreen()
	latest := 98.5
	w := v.Weekly
	w.Quota = change(64, latest)
	w.Subscriptions[0].Quota = change(64, 75)
	w.Subscriptions[1].Quota = index.Change{Now: &latest}
	w.Subscriptions[2].Quota = change(5, 60)
	if line := quotaStory(w).text; line != "最高周额度使用率 64% → 99%（+35 个百分点），ChatGPT → Claude" {
		t.Error(line)
	}
	v.Previous.Priced, v.Total.Priced = v.Previous.Requests-1, v.Total.Requests
	sub := &w.Subscriptions[1]
	sub.PartialBefore, sub.PartialNow = true, false
	row := moneyRow(v)
	if part := row.parts[1]; part.moreBefore != "+" || part.more != "" || part.change != "—" || row.change != "—" {
		t.Error(row)
	}
	if line := moneyStory(v).text; !strings.Contains(line, "$100+ → $450（") || strings.Contains(line, "ChatGPT") {
		t.Error(line)
	}
	if got := moneyFigure(.01); got != "$0.01" || moneyChange(.001, 50) != "—" {
		t.Fatal(got)
	}
}
