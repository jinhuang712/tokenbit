package index

import (
	"testing"
	"time"

	"github.com/jinhuang712/tokenbit/src/meter"
)

// An adapter can read a quota of its own with the login of a built-in tool. That
// says nothing about the quota of the tool.
func TestAReadingOfAnAdapterIsNoneOfTheToolWhoseLoginItUses(t *testing.T) {
	reading := func(sub string) []meter.Window {
		return []meter.Window{{Client: "codex", Profile: "p", Subscription: sub}}
	}
	tool, own := Source{Client: "codex", Profile: "p", Status: "ready"}, Source{Adapter: "acme", Client: "codex", Profile: "p", Status: "ready"}
	for _, tc := range []struct {
		src       Source
		sub, want string
	}{
		{tool, "chatgpt", "observed"}, {tool, "a plan of the owner", "observed"}, {tool, "ext.acme.pro", "no_account_snapshot"},
		{own, "ext.acme.pro", "observed"}, {own, "ext.other.pro", "no_account_snapshot"}, {own, "chatgpt", "no_account_snapshot"},
	} {
		if got := sourceWindowStatus(tc.src, reading(tc.sub)); got != tc.want {
			t.Errorf("%q with a reading of %s: %s, want %s", tc.src.Adapter, tc.sub, got, tc.want)
		}
	}
}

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
