package pages

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func planScreen() *Screen {
	v := subscriptionScreen()
	v.Select = Selection{Subscription: "chatgpt", Account: "b", timeRange: lastDays(7)}
	v.Found = found("chatgpt", "claude", "google-ai-ultra", "opencode-go")
	w := left("codex", "chatgpt", "b", weeklyWindowMinutes, 31)
	w.Reset = overviewNow.Add(153*time.Hour + 39*time.Minute)
	w.Risk, w.Fixed, w.Exhaust, w.Key = true, true, overviewNow.Add(6*time.Hour), "mute"
	v.Windows = append(v.Windows, left("codex", "chatgpt", "a", weeklyWindowMinutes, 87), w)
	v.From = overviewNow.AddDate(0, 0, -6)
	return v
}

func TestPlanWindowLayout(t *testing.T) {
	v := planScreen()
	v.Aliases = map[string]string{"b": "A very long account name to test the header"}
	eachLanguage(t, func(bool) {
		checkSmallest(t, "account pace", v)
		tt := openAt(t, v, WindowWidth, 1200, 1)
		checkTexts(t, "plan page", tt, ui.TitleBar{})
	})
}
