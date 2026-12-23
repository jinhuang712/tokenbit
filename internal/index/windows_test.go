package index

import (
	"testing"
	"time"
)

func TestSelectWindowSamplesAuthenticatedTieAndFallback(t *testing.T) {
	now := instant
	u1, u2 := 40.0, 25.0
	reset := now.Add(2 * time.Hour)
	staleRPC := windowReading{
		Client: "codex", Profile: "p1", Subscription: "chatgpt", Account: "acct", Pool: "codex",
		Minutes: 300, AsOf: now.Add(-time.Minute), Reset: reset, Used: &u1, Fixed: true, Origin: "codex_rpc",
		file:        "quota:q1",
		unavailable: "network_error",
	}
	freshLog := windowReading{
		Client: "codex", Profile: "p1", Subscription: "chatgpt", Account: "acct", Pool: "codex",
		Minutes: 300, AsOf: now.Add(-2 * time.Minute), Reset: reset, Used: &u2, Fixed: true, Origin: "codex_log",
		file: "log1",
	}
	sel := selectWindowSamples([]windowReading{staleRPC, freshLog}, now, nil)
	if len(sel.samples) != 1 || sel.samples[0].Origin != "codex_log" || sel.reason != "" {
		t.Fatalf("expected fallback to fresh local observation, got samples=%+v reason=%q", sel.samples, sel.reason)
	}
}
