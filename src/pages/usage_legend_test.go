package pages

import (
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestIsolatingUsageKeepsTotalsAndRestoresTheChart(t *testing.T) {
	naming(t, acme())
	v := NewScreen(Selection{timeRange: lastDays(30)}, acmeReport(), overviewNow)
	w := openOverview(t, v)
	w.Advance(time.Second)
	all := v.Usage[len(v.Usage)-1]
	for key, want := range map[string]string{"Acme  近 30 天 180.0M": "9.0M", "Codex  近 30 天 100.0M": "5.0M"} {
		for _, peak := range []string{want, "21.0M"} {
			if err := w.Click(key); err != nil {
				t.Fatal(err)
			}
			w.MoveTo(away)
			w.Advance(time.Second)
			last := v.Usage[len(v.Usage)-1]
			if !w.HasExactText("近 30 天每日用量，最高 12/03 "+peak) || all.Total != last.Total || last.Others["ext.acme.app"] != 9e6 || last.Tools[toolChatGPT] != 5e6 {
				t.Errorf("%s: expected peak %s, got %v", key, peak, w.Texts())
			}
		}
	}
}

// The legend is short, and says on hover why a part of the chart is dim.
func TestTheHintOfTheLastDayExplainsItself(t *testing.T) {
	forgetScroll(t)
	eachLanguage(t, func(bool) {
		hint, why := Say("近 24 小时", "Last 24h"), Say("昨日的用量淡显，合计从今天零点开始", "Yesterday is dimmed. Totals start at midnight today.")
		for _, c := range []struct {
			sel   Selection
			shows bool
		}{
			{Selection{}, true}, {Selection{Subscription: bothPlans}, true}, {Selection{Subscription: "claude"}, true},
			{Selection{timeRange: lastDays(7)}, false},
		} {
			at := c.sel.at(overviewNow)
			v := charted(&Screen{Select: c.sel, Now: overviewNow, From: at.from, Until: at.until, Days: overviewDays(), Total: stats{Requests: 1}})
			w := openPage(t, v)
			hints := slices.DeleteFunc(w.AccessAll(), func(a ui.AccessInfo) bool { return a.Role != ui.RoleText || a.Name != hint })
			if (len(hints) == 1) != c.shows || w.HasText(why) {
				t.Fatalf("%+v: %d hints in %q", c.sel, len(hints), w.Texts())
			}
			if !c.shows {
				continue
			}
			if hints[0].Description != why {
				t.Errorf("a reader hears %q", hints[0].Description)
			}
			w.MoveTo(hints[0].Bounds.Center())
			settle(t, w.Tester)
			if !w.HasExactText(why) {
				t.Errorf("%+v: the hint does not explain itself: %q", c.sel, w.Texts())
			}
		}
	})
}
