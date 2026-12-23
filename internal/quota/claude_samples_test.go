package quota

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/jinhuang712/tokenbit/internal/meter"
)

const testOrganization = "0A1B2C3D-0000-4000-8000-00000000000A"

// claudeHome is a folder of Claude Code with the plugin in it.
type claudeHome struct {
	t    *testing.T
	path string
	now  time.Time
}

func newClaudeHome(t *testing.T) claudeHome {
	t.Helper()
	h := claudeHome{t, filepath.Join(t.TempDir(), ".claude"), time.Now().UTC().Truncate(time.Second)}
	h.write(h.path+".json", map[string]any{"oauthAccount": map[string]any{"organizationUuid": testOrganization, "emailAddress": "someone@example.com"}})
	return h
}

func (h claudeHome) projects() string { return filepath.Join(h.path, "projects") }

func (h claudeHome) write(file string, value any) {
	h.t.Helper()
	data, err := json.Marshal(value)
	if err != nil {
		h.t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		h.t.Fatal(err)
	}
	if err := os.WriteFile(file, data, 0o600); err != nil {
		h.t.Fatal(err)
	}
}

// session is one that last got an answer some time ago, and whose status line
// was drawn again just now.
func (h claudeHome) session(name string, ago time.Duration, week float64) {
	h.t.Helper()
	transcript := filepath.Join(h.projects(), "work", name+".jsonl")
	lines := fmt.Sprintf("{\"type\":\"assistant\",\"timestamp\":%q}\n{\"type\":\"worktree-state\"}\n", h.now.Add(-ago).Format(time.RFC3339))
	if err := errors.Join(os.MkdirAll(filepath.Dir(transcript), 0o700), os.WriteFile(transcript, []byte(lines), 0o600)); err != nil {
		h.t.Fatal(err)
	}
	h.write(filepath.Join(h.path, "plugins", "claude-super-statusline", "samples", name+".json"), map[string]any{
		"capturedAt": h.now.UnixMilli(),
		"payload": map[string]any{
			"transcript_path": transcript,
			"rate_limits":     map[string]any{"seven_day": map[string]any{"used_percentage": week, "resets_at": h.now.Add(48 * time.Hour).Unix()}},
		},
	})
}

func (h claudeHome) read() []meter.Sample {
	return claudeSamples(h.projects(), Source{Client: "claude", Profile: "p", Account: "claude-p", Subscription: "claude"}, h.now)
}

func TestSuperStatuslineGivesTheQuotaOfTheLogin(t *testing.T) {
	h := newClaudeHome(t)
	h.session("idle", 10*time.Minute, 53)
	h.session("busy", time.Minute, 85)
	h.session("fixture-full", time.Minute, 99)
	h.session("yesterday", 20*time.Hour, 97)
	got := h.read()
	if len(got) != 1 {
		t.Fatalf("got %d readings, want the week alone", len(got))
	}
	one := got[0]
	if *one.Used != 85 || one.Minutes != 10080 || !one.AsOf.Equal(h.now.Add(-time.Minute)) || !one.Reset.Equal(h.now.Add(48*time.Hour)) {
		t.Errorf("read %.0f%% of %d minutes at %s until %s", *one.Used, one.Minutes, one.AsOf, one.Reset)
	}
	if want := "org-" + meter.Hash("0a1b2c3d-0000-4000-8000-00000000000a"); one.Account != want {
		t.Errorf("the account is %q, want the one that Claude Desktop names %q", one.Account, want)
	}
}

// Without any session in use there is nothing to install, only to wait for.
func TestAnIdlePluginIsNotAMissingOne(t *testing.T) {
	h := newClaudeHome(t)
	source := Source{Client: "claude", Profile: "p", Account: "claude-p", Subscription: "claude"}
	if got := source.Read(t.Context(), t.TempDir(), h.projects(), ""); got.Code != "relay_missing" {
		t.Error("without the plugin", got.Code)
	}
	h.session("yesterday", 20*time.Hour, 97)
	if got := source.Read(t.Context(), t.TempDir(), h.projects(), ""); got.Code != "relay_stale" {
		t.Error("with an idle plugin", got.Code)
	}
}

func TestSuperStatuslineNeedsALoginAndItsOwnTranscripts(t *testing.T) {
	h := newClaudeHome(t)
	h.session("busy", time.Minute, 85)
	stray := filepath.Join(h.path, "plugins", "claude-super-statusline", "samples", "stray.json")
	h.write(stray, map[string]any{"capturedAt": h.now.UnixMilli(), "payload": map[string]any{
		"transcript_path": h.path + ".json",
		"rate_limits":     map[string]any{"seven_day": map[string]any{"used_percentage": 100, "resets_at": h.now.Add(48 * time.Hour).Unix()}},
	}})
	if got := h.read(); len(got) != 1 || *got[0].Used != 85 {
		t.Errorf("a transcript outside the projects counts: %d readings", len(got))
	}
	h.write(h.path+".json", map[string]any{})
	if got := h.read(); len(got) != 0 {
		t.Errorf("%d readings without a login", len(got))
	}
}
