package quota

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/jinhuang712/tokenbit/src/meter"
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
	source := Source{Client: "claude", Profile: "p", Account: "claude-p", Subscription: "claude"}
	return presentClaudeSamples(claudeSamples(h.projects(), readClaudeLogin(h.path), source, h.now))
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

// drawing is a status line that was drawn some time ago, over a transcript.
func (h claudeHome) drawing(name string, ago time.Duration, transcript string, limits map[string]any) {
	h.t.Helper()
	file := filepath.Join(h.projects(), "work", name+".jsonl")
	if err := errors.Join(os.MkdirAll(filepath.Dir(file), 0o700), os.WriteFile(file, []byte(transcript), 0o600)); err != nil {
		h.t.Fatal(err)
	}
	h.write(filepath.Join(h.path, "plugins", "claude-super-statusline", "samples", name+".json"), map[string]any{
		"capturedAt": h.now.Add(-ago).UnixMilli(),
		"payload":    map[string]any{"transcript_path": file, "rate_limits": limits},
	})
}

func (h claudeHome) answer(ago time.Duration) string {
	return fmt.Sprintf("{\"type\":\"assistant\",\"timestamp\":%q}\n", h.now.Add(-ago).Format(time.RFC3339Nano))
}

func (h claudeHome) window(used any, left time.Duration) map[string]any {
	return map[string]any{"used_percentage": used, "resets_at": h.now.Add(left).Unix()}
}

// While Claude Code works, its transcript is ahead of the status line.
func TestAnAnswerAfterTheStatusLineHidesNothing(t *testing.T) {
	for _, tc := range []struct {
		name       string
		transcript func(h claudeHome) string
		want       time.Duration // of the reading, below zero for none
	}{
		{"a later answer", func(h claudeHome) string { return h.answer(3*time.Minute) + h.answer(5*time.Second) }, 3 * time.Minute},
		{"written a moment later", func(h claudeHome) string { return h.answer(3*time.Minute) + h.answer(58500*time.Millisecond) }, time.Minute},
		{"just as late as it may be", func(h claudeHome) string { return h.answer(58 * time.Second) }, time.Minute},
		{"only a later answer", func(h claudeHome) string { return h.answer(57 * time.Second) }, -1},
		{"an answer without a time", func(h claudeHome) string { return h.answer(3*time.Minute) + "{\"type\":\"assistant\"}\n" }, 3 * time.Minute},
		{"what only mentions an answer", func(h claudeHome) string {
			return h.answer(3*time.Minute) + fmt.Sprintf("{\"type\":\"user\",\"role\":\"assistant\",\"timestamp\":%q}\n", h.now.Add(-2*time.Minute).Format(time.RFC3339))
		}, 3 * time.Minute},
	} {
		h := newClaudeHome(t)
		h.drawing("busy", time.Minute, tc.transcript(h), map[string]any{"seven_day": h.window(85, 48*time.Hour)})
		got := h.read()
		if tc.want < 0 {
			if len(got) != 0 {
				t.Errorf("%s: %+v", tc.name, got)
			}
			continue
		}
		if len(got) != 1 || !got[0].AsOf.Equal(h.now.Add(-tc.want)) {
			t.Errorf("%s: %+v, want one of %s ago", tc.name, got, tc.want)
		}
	}
}

func TestSessionsAgreeOnTheWindowThatRuns(t *testing.T) {
	type session struct {
		ago  time.Duration
		used float64
		left time.Duration
	}
	for _, tc := range []struct {
		name     string
		sessions []session
		want     int
	}{
		{"the higher counter of a window", []session{{2 * time.Minute, 60, 4 * time.Hour}, {time.Minute, 50, 4 * time.Hour}}, 0},
		{"the newer of equal counters", []session{{10 * time.Minute, 60, 4 * time.Hour}, {time.Minute, 60, 4 * time.Hour}}, 1},
		{"a login whose window ends earlier", []session{{5 * time.Minute, 90, 4 * time.Hour}, {time.Minute, 10, 2 * time.Hour}}, 1},
		{"a window that began anew", []session{{5 * time.Minute, 90, time.Minute}, {time.Minute, 1, 4 * time.Hour}}, 1},
		{"the later reset of one moment", []session{{time.Minute, 90, 2 * time.Hour}, {time.Minute, 1, 4 * time.Hour}}, 1},
		{"a window that ended", []session{{time.Minute, 90, -time.Second}, {5 * time.Minute, 1, 4 * time.Hour}}, 1},
		{"one that is too old", []session{{16 * time.Minute, 90, 4 * time.Hour}, {5 * time.Minute, 1, 4 * time.Hour}}, 1},
		{"three of two windows", []session{{time.Minute, 50, 4 * time.Hour}, {3 * time.Minute, 60, 4 * time.Hour}, {2 * time.Minute, 10, 2 * time.Hour}}, 1},
	} {
		for _, backward := range []bool{false, true} {
			h := newClaudeHome(t)
			for i, one := range tc.sessions {
				name := fmt.Sprint(i)
				if backward {
					name = fmt.Sprint(9 - i) // the files are read by name
				}
				h.drawing(name, 0, h.answer(one.ago), map[string]any{"five_hour": h.window(one.used, one.left)})
			}
			want := tc.sessions[tc.want]
			if got := h.read(); len(got) != 1 || *got[0].Used != want.used || !got[0].AsOf.Equal(h.now.Add(-want.ago)) || !got[0].Reset.Equal(h.now.Add(want.left)) {
				t.Errorf("%s: %+v", tc.name, got)
			}
		}
	}
}

func TestAnEmptyWindowOfASessionStandsAlone(t *testing.T) {
	for name, five := range map[string]func(h claudeHome) any{
		"without a percentage": func(h claudeHome) any { return h.window(nil, time.Hour) },
		"without a reset":      func(claudeHome) any { return map[string]any{"used_percentage": 0, "resets_at": nil} },
		"that has ended":       func(h claudeHome) any { return h.window(97, -time.Hour) },
	} {
		h := newClaudeHome(t)
		h.drawing("busy", 0, h.answer(time.Minute), map[string]any{"five_hour": five(h), "seven_day": h.window(85, 48*time.Hour)})
		if got := h.read(); len(got) != 1 || *got[0].Used != 85 {
			t.Errorf("a window %s: %+v", name, got)
		}
	}
}
