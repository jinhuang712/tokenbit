package pages

import (
	"testing"
	"time"

	"github.com/jinhuang712/tokenbit/src/index"
	"github.com/jinhuang712/tokenbit/src/meter"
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
