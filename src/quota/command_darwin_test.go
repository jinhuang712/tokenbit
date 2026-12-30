package quota

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/jinhuang712/tokenbit/src/meter"
)

// These are synthetic command-line tools. Run through the actual macOS
// sandbox with no provider credentials and test the application wire format.
func TestIsolatedCommands(t *testing.T) {
	bin, home := t.TempDir(), t.TempDir()
	t.Setenv("PATH", bin+":/usr/bin:/bin")
	t.Setenv("HOME", home)
	t.Setenv("TOKENBIT_GO_KEY", "test-only-never-inherit")
	t.Setenv("ANTHROPIC_API_KEY", "test-only-never-inherit")
	install := func(name, body string) {
		t.Helper()
		script := "#!/bin/sh\nset -eu\n[ -z \"${TOKENBIT_GO_KEY:-}${ANTHROPIC_API_KEY:-}\" ]\n" + body
		if err := os.WriteFile(filepath.Join(bin, name), []byte(script), 0700); err != nil {
			t.Fatal(err)
		}
	}
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	t.Run("agy", func(t *testing.T) {
		install("agy", `
if [ "$1" = "--help" ]; then echo '  usage   Show account quota usage' >&2; exit 0; fi
[ "$*" = 'usage --json' ]
if (echo bad > "$HOME/leak"); then exit 1; fi
echo allowed > "$TMPDIR/temp"
echo '{"command":{"name":"usage","data":{"groups":[{"name":"Gemini Models","buckets":[{"window":"weekly","remaining_fraction":0.75}]}]}}}'
`)
		result := Antigravity(ctx, Source{Client: "antigravity-cli", Account: CurrentAgy})
		if result.Code != "" || len(result.Samples) != 1 || *result.Samples[0].Used != 25 {
			t.Fatal(result)
		}
		if _, err := os.Stat(filepath.Join(home, "leak")); !os.IsNotExist(err) {
			t.Fatal("sandbox allowed external write")
		}
		install("agy", "echo 'No subcommands here'")
		if result := Antigravity(ctx, Source{Client: "antigravity-cli", Account: CurrentAgy}); result.Code != "usage_unavailable" {
			t.Fatal(result)
		}
	})
	t.Run("codex", func(t *testing.T) {
		auth := filepath.Join(home, "auth.json")
		if err := os.WriteFile(auth, []byte("dummy"), 0600); err != nil {
			t.Fatal(err)
		}
		install("codex", `
[ "$1" = app-server ]
[ "$HOME" = "$CODEX_HOME" ]
[ "$(cat auth.json)" = dummy ]
if (echo bad > auth.json); then exit 1; fi
read -r line
printf '{"id":1,"result":{"codexHome":"%s"}}\n' "$CODEX_HOME"
read -r line
read -r line
echo '{"id":2,"result":{"account":{"type":"chatgpt"},"workspaceRouting":{"chatgptAccountId":"synthetic"}}}'
read -r line
echo '{"id":3,"result":{"accountId":"synthetic","rateLimitsByLimitId":{"codex":{"primary":{"windowDurationMins":10080,"usedPercent":27}}}}}'
read -r line
echo '{"id":4,"result":{"account":{"type":"chatgpt"},"workspaceRouting":{"chatgptAccountId":"synthetic"}}}'
`)
		src := Source{Profile: "test", Account: meter.Hash("synthetic"), Client: "codex", Subscription: "chatgpt"}
		result := Codex(ctx, src, home)
		if result.Code != "" || len(result.Samples) != 1 || *result.Samples[0].Used != 27 {
			t.Fatal(result)
		}
		if b, err := os.ReadFile(auth); err != nil || string(b) != "dummy" {
			t.Fatal("auth file modified")
		}
	})
	t.Run("claude", func(t *testing.T) {
		testIsolatedClaudeSDK(t, ctx, home, install)
	})
}

func testIsolatedClaudeSDK(t *testing.T, ctx context.Context, home string, install func(name, body string)) {
	t.Helper()
	claudeDir := filepath.Join(home, ".claude")
	projects := filepath.Join(claudeDir, "projects")
	if err := os.MkdirAll(projects, 0700); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC().Truncate(time.Second)
	fiveReset := now.Add(2 * time.Hour).Format(time.RFC3339)
	weekReset := now.Add(48 * time.Hour).Format(time.RFC3339)
	install("claude", `
[ "$1" = "-p" ]
[ -z "${CLAUDE_CONFIG_DIR:-}" ]
[ "${DISABLE_AUTOUPDATER:-}" = "1" ]
[ "${DISABLE_TELEMETRY:-}" = "1" ]
if (echo bad > "$HOME/leak"); then exit 1; fi
echo allowed > "$TMPDIR/temp"
echo '{"type":"system","subtype":"ui_invalidate"}'
read -r line
echo '{"type":"control_response","response":{"subtype":"success","request_id":"1","response":{"stored_login_organization_uuid":"0A1B2C3D-0000-4000-8000-00000000000A"}}}'
read -r line
printf '{"type":"control_response","response":{"subtype":"success","request_id":"2","response":{"rate_limits_available":true,"rate_limits":{"five_hour":{"utilization":7,"utilization_precise":6.5,"resets_at":"%s"},"seven_day":{"utilization":58,"utilization_precise":57.3,"resets_at":"%s"}}}}}\n' "`+fiveReset+`" "`+weekReset+`"
`)
	src := Source{Profile: "p", Account: "claude-p", Client: "claude", Subscription: "claude"}
	got := readClaudeWithSDK(ctx, src, claudeReadTarget{dir: t.TempDir(), projects: projects, now: now})
	wantOrg := "org-" + meter.Hash("0a1b2c3d-0000-4000-8000-00000000000a")
	if got.Code != "" || got.Subject != wantOrg || len(got.Samples) != 2 {
		t.Fatalf("sdk result: %+v", got)
	}
	if *got.Samples[0].Used != 6.5 || *got.Samples[1].Used != 57.3 || got.Samples[0].Origin != claudeSDKOrigin || got.Samples[0].Account != wantOrg || got.Samples[0].Fixed {
		t.Fatalf("unexpected sdk samples: %+v", got.Samples)
	}
	if _, err := os.Stat(filepath.Join(home, "leak")); !os.IsNotExist(err) {
		t.Fatal("sandbox allowed external write")
	}
	testIsolatedClaudeSDKFallbackAndLocalFirst(t, ctx, home, projects, install)
}

func testIsolatedClaudeSDKFallbackAndLocalFirst(t *testing.T, ctx context.Context, home, projects string, install func(name, body string)) {
	t.Helper()
	now := time.Now().UTC().Truncate(time.Second)
	src := Source{Profile: "p", Account: "claude-p", Client: "claude", Subscription: "claude"}
	// Older CLI without get_usage gracefully falls back to local status.
	install("claude", `
read -r line
echo '{"type":"control_response","response":{"subtype":"success","request_id":"1","response":{}}}'
read -r line
echo '{"type":"control_response","response":{"subtype":"error","request_id":"2","error":"get_usage is not supported in this context"}}'
`)
	got := readClaudeWithSDK(ctx, src, claudeReadTarget{dir: t.TempDir(), projects: projects, now: now})
	if got.Code != "relay_missing" || len(got.Samples) != 0 {
		t.Fatalf("unsupported fallback: %+v", got)
	}
	// Fresh local /usage cache short-circuits before spawning claude.
	install("claude", "exit 99\n")
	const acctID = "00000000-0000-4000-8000-000000000001"
	cache := `{"oauthAccount":{"accountUuid":"` + acctID + `","organizationUuid":"` + testOrganization + `"},"cachedUsageUtilization":{"fetchedAtMs":` + strconvInt64(now.Add(-time.Minute).UnixMilli()) + `,"accountUuid":"` + acctID + `","utilization":{"seven_day":{"utilization":42,"resets_at":"` + now.Add(48*time.Hour).Format(time.RFC3339) + `"}}}}`
	if err := os.WriteFile(filepath.Join(home, ".claude.json"), []byte(cache), 0600); err != nil {
		t.Fatal(err)
	}
	got = readClaudeWithSDK(ctx, src, claudeReadTarget{dir: t.TempDir(), projects: projects, now: now})
	if got.Code != "" || len(got.Samples) != 1 || got.Samples[0].Origin != "claude_usage_cache" || *got.Samples[0].Used != 42 {
		t.Fatalf("local-first cache: %+v", got)
	}
	// Custom CLAUDE_CONFIG_DIR is forwarded explicitly to claude.
	customDir := filepath.Join(home, "alt-claude")
	customProjects := filepath.Join(customDir, "projects")
	if err := os.MkdirAll(customProjects, 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CLAUDE_CONFIG_DIR", customDir)
	install("claude", `
[ "${CLAUDE_CONFIG_DIR:-}" = "`+customDir+`" ]
read -r line
echo '{"type":"control_response","response":{"subtype":"success","request_id":"1","response":{"stored_login_organization_uuid":"0A1B2C3D-0000-4000-8000-00000000000A"}}}'
read -r line
printf '{"type":"control_response","response":{"subtype":"success","request_id":"2","response":{"rate_limits_available":true,"rate_limits":{"seven_day":{"utilization":19,"resets_at":"%s"}}}}}\n' "`+now.Add(48*time.Hour).Format(time.RFC3339)+`"
`)
	got = readClaudeWithSDK(ctx, src, claudeReadTarget{dir: t.TempDir(), projects: customProjects, now: now})
	if got.Code != "" || len(got.Samples) != 1 || got.Samples[0].Origin != claudeSDKOrigin || *got.Samples[0].Used != 19 {
		t.Fatalf("custom config dir sdk: %+v", got)
	}
}
