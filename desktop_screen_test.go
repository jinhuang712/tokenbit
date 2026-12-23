package main

import (
	"testing"
	"time"

	"github.com/jinhuang712/tokenbit/internal/index"
	"github.com/jinhuang712/tokenbit/internal/meter"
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
	v := toScreen(selection{}, r, now)
	if len(v.Windows) == 0 || v.Windows[0].Status != "每周窗口" || v.Windows[0].Origin != "Codex 查询" {
		t.Fatalf("unexpected weekly window projection: %+v", v.Windows)
	}
}
