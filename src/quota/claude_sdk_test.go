package quota

import (
	"encoding/json"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/jinhuang712/tokenbit/src/meter"
)

func strconvInt64(v int64) string { return strconv.FormatInt(v, 10) }

func TestParseClaudeSDKUsage(t *testing.T) {
	now := time.Date(2026, 12, 28, 15, 0, 0, 0, time.UTC)
	org := hashClaudeOrg(testOrganization)
	fiveReset := now.Add(2 * time.Hour).Format(time.RFC3339)
	weekReset := now.Add(48 * time.Hour).Format(time.RFC3339)

	t.Run("precise and fallback values", func(t *testing.T) {
		raw := json.RawMessage(`{"rate_limits_available":true,"rate_limits":{"five_hour":{"utilization":7,"utilization_precise":6.5,"resets_at":"` + fiveReset + `"},"seven_day":{"utilization":58,"resets_at":"` + weekReset + `"}}}`)
		got := parseClaudeSDKUsage(testClaudeSource, org, raw, now)
		if got.Code != "" || got.Subject != org || len(got.Samples) != 2 {
			t.Fatalf("%+v", got)
		}
		if *got.Samples[0].Used != 6.5 || *got.Samples[1].Used != 58 || got.Samples[0].Origin != claudeSDKOrigin || got.Samples[0].Account != org || got.Samples[0].Fixed {
			t.Fatalf("%+v", got.Samples)
		}
	})

	t.Run("missing reset and owner-named account", func(t *testing.T) {
		named := testClaudeSource
		named.Account = "work"
		raw := json.RawMessage(`{"rate_limits_available":true,"rate_limits":{"five_hour":{"utilization":0,"resets_at":null},"seven_day":{"utilization":12,"resets_at":"` + weekReset + `"}}}`)
		got := parseClaudeSDKUsage(named, org, raw, now)
		if got.Code != "" || len(got.Samples) != 2 || got.Samples[0].Account != "work" || !got.Samples[0].Reset.IsZero() {
			t.Fatalf("%+v", got)
		}
	})

	t.Run("unavailable and corrupt cases", func(t *testing.T) {
		if got := parseClaudeSDKUsage(testClaudeSource, "", json.RawMessage(`{"rate_limits_available":false}`), now); got.Code != "auth_unavailable" {
			t.Errorf("logged out: %+v", got)
		}
		if got := parseClaudeSDKUsage(testClaudeSource, org, json.RawMessage(`{"rate_limits_available":false}`), now); got.Code != "no_windows" || got.Subject != org {
			t.Errorf("no windows: %+v", got)
		}
		if got := parseClaudeSDKUsage(testClaudeSource, org, json.RawMessage(`{`), now); got.Code != "invalid_response" {
			t.Errorf("malformed json: %+v", got)
		}
		if got := parseClaudeSDKUsage(testClaudeSource, org, json.RawMessage(`{"rate_limits_available":true,"rate_limits":{"five_hour":{"utilization":150,"resets_at":"`+fiveReset+`"}}}`), now); got.Code != "no_windows" {
			t.Errorf("out of range: %+v", got)
		}
	})
}

func TestMapClaudeSDKError(t *testing.T) {
	for msg, want := range map[string]string{
		"get_usage is not supported in this context": "usage_unavailable",
		"unknown control subtype":                    "usage_unavailable",
		"HTTP 429 rate_limit exceeded":               "rate_limited",
		"401 unauthorized token":                     "auth_unavailable",
		"not logged in":                              "auth_unavailable",
		"request timed out":                          "timeout",
		"fetch failed: ENOTFOUND":                    "network_error",
		"something unexpected":                       "provider_error",
	} {
		if got := mapClaudeSDKError(msg); got != want {
			t.Errorf("%q -> %q, want %q", msg, got, want)
		}
	}
}

func TestIsActiveClaudeHome(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home) // where Windows has it
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	if !isActiveClaudeHome(filepath.Join(home, ".claude")) {
		t.Error("default ~/.claude should be active")
	}
	if isActiveClaudeHome(filepath.Join(home, "archive")) {
		t.Error("unrelated archive dir should not be active")
	}
	custom := filepath.Join(home, "custom-claude")
	t.Setenv("CLAUDE_CONFIG_DIR", custom)
	if !isActiveClaudeHome(custom) || isActiveClaudeHome(filepath.Join(home, ".claude")) {
		t.Error("custom CLAUDE_CONFIG_DIR should take precedence")
	}
}

func TestClaudeSDKScheduleAndBackoff(t *testing.T) {
	now := time.Date(2026, 12, 28, 15, 0, 0, 0, time.UTC)
	src := Source{Client: "claude", Profile: "p", Account: "claude-p", Subscription: "claude"}

	sdkSample := src.Sample("claude", now, now.Add(2*time.Hour), 300, 20)
	sdkSample.Origin = claudeSDKOrigin
	state := State{Enabled: true, Source: src}
	state.Record(now, Result{Samples: []meter.Sample{sdkSample}})
	if state.Code != "ok" || state.Next.Sub(now) != defaultRefreshDelay {
		t.Fatalf("sdk normal schedule: %+v", state)
	}
	if state.Due(now.Add(5*time.Second), true) || !state.Due(now.Add(manualRefreshCooldown), true) {
		t.Fatalf("sdk manual cooldown not enforced: %+v", state)
	}

	// SDK failures apply backoff and RetryAt instead of polling every 30s.
	state.Record(now, Result{Code: "rate_limited", RetryAfter: 2 * time.Minute})
	if state.Next.Sub(now) != 2*time.Minute || !state.RetryAt.Equal(now.Add(2*time.Minute)) {
		t.Fatalf("sdk rate_limited backoff: %+v", state)
	}
	if state.Due(now.Add(time.Minute), true) {
		t.Fatalf("sdk ignored RetryAt during manual refresh: %+v", state)
	}

	// Local-only readings keep the fast 30s local poll and zero manual cooldown.
	localSample := src.Sample("claude", now, now.Add(2*time.Hour), 300, 25)
	localSample.Origin = "claude_statusline"
	state = State{Enabled: true, Source: src}
	state.Record(now, Result{Samples: []meter.Sample{localSample}})
	if state.Next.Sub(now) != claudeRelayInterval || !state.Due(now.Add(time.Second), true) {
		t.Fatalf("local claude schedule: %+v", state)
	}
	state.Record(now, Result{Code: "relay_stale"})
	if state.Next.Sub(now) != claudeRelayInterval || !state.RetryAt.IsZero() || !state.Due(now.Add(time.Second), true) {
		t.Fatalf("local claude stale schedule: %+v", state)
	}
}
