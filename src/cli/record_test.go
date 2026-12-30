package cli

import (
	"bytes"
	"encoding/json"
	"io"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jinhuang712/tokenbit/src/meter"
)

type settingStep struct {
	line string
	want string // part of the answer, or of the reason when it starts with !
}

// runSettings runs commands in turn, on settings that begin empty.
func runSettings(t *testing.T, dir string, steps []settingStep) {
	t.Helper()
	t.Setenv("TOKENBIT_DATA_DIR", dir)
	for _, step := range steps {
		var out bytes.Buffer
		code := runQuery(t.Context(), strings.Fields(step.line), &out, io.Discard)
		var doc map[string]any
		if err := json.Unmarshal(out.Bytes(), &doc); err != nil {
			t.Fatal(step.line, out.String())
		}
		reason, refused := strings.CutPrefix(step.want, "!")
		if refused {
			if message, _ := doc["message"].(string); code != exitInvalidArg || !strings.Contains(message, reason) {
				t.Errorf("%s\n  got %d %s", step.line, code, out.String())
			}
			continue
		}
		if code != exitOK || !strings.Contains(out.String(), step.want) {
			t.Errorf("%s\n  got %d %s\n want %s", step.line, code, out.String(), step.want)
		}
	}
}

func TestPaymentCommand(t *testing.T) {
	dir := t.TempDir()
	runSettings(t, dir, []settingStep{
		{"payment", `"payments":[]`},
		{"payment add --subscription claude --at 2026-12-01 --usd 200", `"before":[]`},
		{"payment list", `"usd":200`},
		{"payment add --subscription claude --at 2026-12-01 --usd 100", "!already recorded"},
		{"payment add --subscription claude --at 2026-12-01 --usd 19.99 --kind extra", `"usd":19.99`},
		{"payment add --subscription claude --usd 20", "!--at is required"},
		{"payment add --subscription claude --at 2126-12-01 --usd 20", "!future"},
		{"payment add --subscription claude --at 2026-12-02", "!--usd is required"},
		{"payment add --subscription claude --at 2026-12-02 --usd 1.999", "!two decimals"},
		{"payment add --at 2026-12-02 --usd 20", "!--subscription is required"},
		{"payment add --subscription claude --at 2026-12-02 --usd 20 --kind gift", "!--kind is"},
		{"payment remove --subscription claude --at 2026-12-01", "!several records match"},
		{"payment remove --subscription claude --at 2026-12-01 --kind extra", `"after":[{"subscription":"claude","kind":"subscription"`},
		{"payment remove --subscription claude --at 2026-12-03", "!no record matches"},
		{"payment drop", "!use list, add or remove"},
	})
	p, err := meter.ReadPreferences(dir)
	if err != nil || len(p.Payments) != 1 || p.Payments[0].Cents != 20000 || !p.Payments[0].At.Equal(time.Date(2026, 12, 1, 0, 0, 0, 0, time.Local)) {
		t.Fatal(p.Payments, err)
	}
}

func TestBillingAndAliasCommands(t *testing.T) {
	runSettings(t, t.TempDir(), []settingStep{
		{"billing", `"billing_days":{}`},
		{"billing set --subscription claude --day 12", `"after":{"claude":12}`},
		{"billing set --subscription claude --account claude-work --day 3", `"claude:claude-work":3`},
		{"billing set --subscription claude --day 32", "!1 to 31"},
		{"billing set --subscription claude", "!1 to 31"},
		{"billing remove --subscription claude", `"after":{"claude:claude-work":3}`},
		{"billing remove --subscription claude", "!no billing day"},
		{"alias", `"account_aliases":{}`},
		{"alias set --account claude-work --name Work", `"after":{"claude-work":"Work"},"before":{}`},
		{"alias set --account claude-work --name me@example.com", "!--name is"},
		{"alias set --name Work", "!--account is"},
		{"alias remove --account claude-work", `"after":{}`},
		{"alias remove --account claude-work", "!has no name"},
	})
}

func TestResetCommand(t *testing.T) {
	const window = " --subscription chatgpt --account chatgpt-work --pool codex --window-minutes 10080"
	runSettings(t, t.TempDir(), []settingStep{
		{"reset add --at 2026-12-20T10:00:00Z --before 80" + window, `"before_used_percent":80,"after_used_percent":0`},
		{"reset add --at 2026-12-20T10:00:00Z --before 70" + window, "!already recorded"},
		{"reset add --at 2026-12-21T10:00:00Z --before 10 --after 20" + window, "!the use must fall"},
		{"reset add --at 2026-12-21T10:00:00Z --before 10 --kind free" + window, "!--kind is"},
		{"reset add --at 2026-12-21T10:00:00Z --before 10 --subscription chatgpt", "!as in tokenbit windows"},
		{"reset add --at 2026-12-21T10:00:00Z --before 90 --kind paid --usd 40" + window, `"usd":40`},
		{"reset remove --at 2026-12-20T10:00:00Z" + window, `"after":[{"subscription":"chatgpt","account":"chatgpt-work","pool":"codex","window_minutes":10080,"kind":"paid"`},
		{"reset remove --at 2026-12-20T10:00:00Z" + window, "!no record matches"},
	})
}

func TestBindingCommand(t *testing.T) {
	const route = " --client claude --connection default --profile default"
	dir := t.TempDir()
	runSettings(t, dir, []settingStep{
		{"binding", `"bindings":[]`},
		{"binding set --from 2026-12-01 --subscription claude --account claude-work" + route, `"assign_account":"claude-work"`},
		{"binding set --from 2026-12-10 --subscription claude --account claude-home" + route, `"assign_account":"claude-home"`},
		{"binding set --subscription claude --account claude-home" + route, "!--from are required"},
		{"binding set --from 2026-12-10 --account claude-home" + route, "!--subscription and --account"},
		{"binding set --from 2026-12-10 --until 2026-12-09 --subscription claude --account claude-home" + route, "!must precede"},
		{"binding remove --from 2026-12-11" + route, "!no record matches"},
	})
	p, err := meter.ReadPreferences(dir)
	if err != nil || len(p.Bindings) != 2 || !p.Bindings[0].Until.Equal(p.Bindings[1].From) {
		t.Fatal(p.Bindings, err)
	}
	runSettings(t, dir, []settingStep{{"binding remove --from 2026-12-10" + route, `"after":[{"profile":"default","creator":"unknown","assign_account":"claude-work"`}})
}

func TestProfileCommand(t *testing.T) {
	folder := filepath.Join(t.TempDir(), "logs")
	runSettings(t, t.TempDir(), []settingStep{
		{"profile", `"profiles":[]`},
		{"profile add --client codex --name work --path " + folder, "!existing absolute --path"},
		{"profile add --client codex --name work --path " + t.TempDir(), `"name":"work"`},
		{"profile add --client codex --name work --path " + t.TempDir(), "!a new --name"},
		{"profile remove --client codex --name work", `"after":[]`},
		{"profile remove --client codex --name work", "!no added folder"},
	})
}

func TestHelpTellsWhichCommandsWrite(t *testing.T) {
	for name := range settingDocs {
		doc, ok := commandHelp(name)
		if !ok || doc["read_only"] != false || withoutIndex(t.Context(), name) == nil {
			t.Error(name, doc)
		}
	}
	if doc, ok := commandHelp("usage"); !ok || doc["read_only"] != true {
		t.Error(doc)
	}
}
