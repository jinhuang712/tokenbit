package pages

import (
	"strings"
	"testing"
	"time"

	"github.com/jinhuang712/tokenbit/src/index"
	"github.com/jinhuang712/tokenbit/src/meter"
	"github.com/jinhuang712/tokenbit/src/quota"
)

func TestToScreenWindowLabels(t *testing.T) {
	now := time.Date(2026, 5, 10, 12, 0, 0, 0, time.UTC)
	from, until := now.Add(-time.Hour), now
	rem := 75.0
	r := index.Report{
		Filter: index.Filter{From: &from, Until: &until},
		Windows: []meter.Window{{
			Client: "codex", Profile: "p1", Subscription: "chatgpt", Account: "personal",
			Pool: "codex", Minutes: 10080, AsOf: now.Add(-time.Minute), Reset: now.Add(24 * time.Hour),
			Origin: "codex_rpc", Remaining: &rem,
		}},
	}
	v := NewScreen(Selection{}, r, now)
	if len(v.Windows) == 0 || v.Windows[0].Status != "每周窗口" || v.Windows[0].Origin != "Codex 查询" {
		t.Fatalf("unexpected weekly window projection: %+v", v.Windows)
	}
}

// A reading whose origin has no words would show an empty one.
func TestEveryClaudeOriginHasWords(t *testing.T) {
	now := time.Date(2026, 5, 10, 12, 0, 0, 0, time.UTC)
	rem := 75.0
	for origin, want := range map[string]string{
		"claude_usage_cache": "Claude 用量缓存", "claude_statusline": "Claude 状态栏", "claude_sdk": "Claude 查询", "claude_history": "Claude 桌面历史",
	} {
		w := meter.Window{Client: "claude", Subscription: "claude", Account: "personal", Pool: "claude", Minutes: 300, AsOf: now, Origin: origin, Remaining: &rem}
		v := NewScreen(Selection{}, index.Report{Filter: index.Filter{From: &now, Until: &now}, Windows: []meter.Window{w}}, now)
		if len(v.Windows) != 1 || v.Windows[0].Origin != want {
			t.Errorf("%s: %+v", origin, v.Windows)
		}
	}
	if got := windowOriginLabels["claude_usage_cache"].en; got != "Claude usage cache" {
		t.Error(got)
	}
	if got := windowOriginLabels["claude_sdk"].en; got != "asked Claude" {
		t.Error(got)
	}
}

// The binding of a folder has no row of its own once its login has one.
func TestAnyClaudeReadingAnswersForItsFolder(t *testing.T) {
	now := time.Date(2026, 5, 10, 12, 0, 0, 0, time.UTC)
	rem := 75.0
	state := quota.State{Client: "claude", Subscription: "claude", Profile: "p", Account: "claude-p", Enabled: true, Code: "ok"}
	for _, tc := range []struct {
		origin, profile string
		rows            int
	}{
		{"claude_usage_cache", "p", 1}, {"claude_statusline", "p", 1}, {"claude_sdk", "p", 1}, {"claude_history", "p", 2}, {"claude_usage_cache", "q", 2}, {"claude_sdk", "q", 2},
	} {
		w := meter.Window{Client: "claude", Subscription: "claude", Account: "org-a", Profile: tc.profile, Pool: "claude", Minutes: 300, AsOf: now, Origin: tc.origin, Remaining: &rem}
		v := NewScreen(Selection{}, index.Report{Filter: index.Filter{From: &now, Until: &now}, Windows: []meter.Window{w}, Quota: []quota.State{state}}, now)
		if len(v.Windows) != tc.rows {
			t.Errorf("%s of %s: %+v", tc.origin, tc.profile, v.Windows)
		}
	}
}

func TestQuotaScreenNamesThePool(t *testing.T) {
	now := time.Now()
	used := float64(10)
	sample := meter.Sample{Client: "antigravity-cli", Account: "agy-current", Subscription: "google-ai-ultra", Origin: "agy_usage", AsOf: now, Minutes: 300, Pool: "claude-gpt", Used: &used}
	r := index.Report{Filter: index.Filter{From: &now, Until: &now}, Windows: []meter.Window{meter.Forecast([]meter.Sample{sample}, time.Time{}, now)}}
	v := NewScreen(Selection{}, r, now)
	a := v.Windows[0]
	if a.Remaining == nil || *a.Remaining != 90 || !a.Reset.IsZero() || a.Stale || a.Status != "Claude/GPT · 5 小时" {
		t.Fatal(a)
	}
}

// After an early reset that is on record, the time that the last reading told
// is the one of a window that is gone.
func TestAConfirmedResetLeavesTheNextOneUnknown(t *testing.T) {
	now, remaining := overviewNow, 20.0
	w := meter.Window{Stale: true, Remaining: &remaining}
	w.Client, w.Subscription, w.Account, w.Pool, w.Minutes, w.Origin = "codex", "chatgpt", "one", "codex", 10080, "codex_rpc"
	w.AsOf, w.Reset = now.Add(-time.Hour), now.Add(48*time.Hour)
	for reason, want := range map[string]string{"awaiting_reset_observation": "重置时间未知", "expired": "周四 12/24 16:15重置"} {
		w.Reason = reason
		v := NewScreen(Selection{}, index.Report{Windows: []meter.Window{w}}, now)
		a := pnAccounts(v)[0].windows[0]
		if label := pnWindowLabel(a, now); !strings.HasSuffix(label, want) || a.Ended {
			t.Errorf("%s: %q", reason, label)
		}
	}
}
