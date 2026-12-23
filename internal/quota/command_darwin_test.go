package quota

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/jinhuang712/tokenbit/internal/meter"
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
}
