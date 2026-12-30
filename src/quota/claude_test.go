package quota

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/jinhuang712/tokenbit/src/meter"
)

var claudeFixtureSource = Source{
	Client: "claude", Profile: "fixture-profile", Account: "fixture-account", Subscription: "fixture-subscription",
}

func claudeTranscriptFixture(t *testing.T, root string) string {
	t.Helper()
	transcript := filepath.Join(root, "fixture-project", "fixture-transcript.jsonl")
	if err := os.MkdirAll(filepath.Dir(transcript), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(transcript, []byte("fixture transcript contents"), 0600); err != nil {
		t.Fatal(err)
	}
	return transcript
}

func claudePayload(transcript, limits string) *strings.Reader {
	path, _ := json.Marshal(transcript)
	return strings.NewReader(fmt.Sprintf(`{"transcript_path":%s,"session_id":"fixture-secret","api_key":"fixture-key","rate_limits":%s}`, path, limits))
}

func TestClaudeCaptureAndRead(t *testing.T) {
	dataDir := t.TempDir()
	root := filepath.Join(t.TempDir(), "projects")
	transcript := claudeTranscriptFixture(t, root)
	s := claudeFixtureSource
	now := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)
	fiveReset := now.Add(4 * time.Hour).Unix()
	weekReset := now.Add(4 * 24 * time.Hour).Unix()
	rates := fmt.Sprintf(`{"five_hour":{"used_percentage":23.5,"resets_at":%d},"seven_day":{"used_percentage":0,"resets_at":%d},"spend_limit":{"used_percentage":100,"resets_at":%d}}`, fiveReset, weekReset, weekReset)

	line, err := CaptureClaude(dataDir, s, root, claudePayload(transcript, rates), now)
	if err != nil || line != "Claude 5h 23.5% | weekly 0.0%" {
		t.Fatalf("capture = %q, %v", line, err)
	}
	capturePath := filepath.Join(claudeRelayDir(dataDir), s.ID()+".json")
	sanitized, err := os.ReadFile(capturePath)
	if err != nil {
		t.Fatal(err)
	}
	for _, private := range []string{"fixture-", "transcript_path", "session_id", "api_key", "spend_limit"} {
		if strings.Contains(string(sanitized), private) {
			t.Fatalf("private field %q leaked into capture", private)
		}
	}
	if runtime.GOOS != "windows" {
		info, err := os.Stat(capturePath)
		if err != nil || info.Mode().Perm() != 0600 {
			t.Fatalf("capture permissions: %v, %v", info, err)
		}
	}

	for _, observed := range []time.Time{now, now.Add(time.Minute)} {
		res := ReadClaude(dataDir, s, observed)
		if res.Code != "" || len(res.Samples) != 2 {
			t.Fatalf("read = %+v", res)
		}
		for i, want := range []struct {
			period string
			used   float64
			reset  int64
		}{
			{"5h", 23.5, fiveReset},
			{"weekly", 0, weekReset},
		} {
			got := res.Samples[i]
			if !got.AsOf.Equal(now) || got.Reset.Unix() != want.reset || *got.Used != want.used || !got.Fixed || got.Pool != "claude" ||
				got.Period != want.period || got.Origin != "claude_statusline" || got.Profile != s.Profile || got.Account != s.Account || got.Subscription != s.Subscription {
				t.Fatalf("sample = %+v", got)
			}
		}
	}

	if _, err := CaptureClaude(dataDir, s, root, claudePayload(transcript, rates), now.Add(meter.WindowTTL)); err != nil {
		t.Fatal(err)
	}
	if res := ReadClaude(dataDir, s, now.Add(meter.WindowTTL+time.Second)); res.Code != "relay_stale" || len(res.Samples) != 0 {
		t.Fatalf("repeated payload renewed stale capture: %+v", res)
	}

	newAt := now.Add(meter.WindowTTL + 2*time.Second)
	weeklyOnly := fmt.Sprintf(`{"seven_day":{"used_percentage":15,"resets_at":%d}}`, weekReset)
	if _, err := CaptureClaude(dataDir, s, root, claudePayload(transcript, weeklyOnly), newAt); err != nil {
		t.Fatal(err)
	}
	res := ReadClaude(dataDir, s, newAt)
	if res.Code != "" || len(res.Samples) != 1 || res.Samples[0].Period != "weekly" || !res.Samples[0].AsOf.Equal(newAt) {
		t.Fatalf("partial read = %+v", res)
	}
}

func TestClaudeCaptureScope(t *testing.T) {
	dataDir := t.TempDir()
	parent := t.TempDir()
	root := filepath.Join(parent, "projects")
	inside := claudeTranscriptFixture(t, root)
	otherRoot := filepath.Join(parent, "projects-other")
	outside := claudeTranscriptFixture(t, otherRoot)
	now := time.Now()
	s := claudeFixtureSource
	rates := fmt.Sprintf(`{"five_hour":{"used_percentage":9,"resets_at":%d}}`, now.Add(time.Hour).Unix())
	if _, err := CaptureClaude(dataDir, s, root, claudePayload(outside, rates), now); err != errClaudeScope {
		t.Fatalf("cross-profile capture = %v", err)
	}
	if _, err := CaptureClaude(dataDir, s, root, claudePayload(inside, rates), now); err != nil {
		t.Fatal(err)
	}

	other := s
	other.Profile = "fixture-other-profile"
	if res := ReadClaude(dataDir, other, now); res.Code != "relay_missing" || len(res.Samples) != 0 {
		t.Fatalf("separate profile read = %+v", res)
	}
	otherPath := filepath.Join(claudeRelayDir(dataDir), other.ID()+".json")
	saved, err := os.ReadFile(filepath.Join(claudeRelayDir(dataDir), s.ID()+".json"))
	if err != nil {
		t.Fatal(err)
	}
	copied, err := createClaudeTemp(claudeRelayDir(dataDir)) // private, as a capture is
	if err != nil {
		t.Fatal(err)
	}
	_, err = copied.Write(saved)
	if err := errors.Join(err, copied.Close(), os.Rename(copied.Name(), otherPath)); err != nil {
		t.Fatal(err)
	}
	if res := ReadClaude(dataDir, other, now); res.Code != "relay_scope_mismatch" || len(res.Samples) != 0 {
		t.Fatalf("copied capture read = %+v", res)
	}

	t.Run("symlink escape", func(t *testing.T) {
		escaped := filepath.Join(root, "escaped.jsonl")
		if err := os.Symlink(outside, escaped); err != nil {
			t.Skipf("symlinks unavailable: %v", err)
		}
		if _, err := CaptureClaude(dataDir, s, root, claudePayload(escaped, rates), now); err != errClaudeScope {
			t.Fatalf("escaped capture = %v", err)
		}
	})
	t.Run("canonical root", func(t *testing.T) {
		alias := filepath.Join(parent, "alias")
		if err := os.Symlink(root, alias); err != nil {
			t.Skipf("symlinks unavailable: %v", err)
		}
		if _, err := CaptureClaude(dataDir, s, alias, claudePayload(inside, rates), now); err != nil {
			t.Fatalf("canonical capture = %v", err)
		}
	})
}

func TestClaudeMalformedAndExpired(t *testing.T) {
	dataDir := t.TempDir()
	root := filepath.Join(t.TempDir(), "projects")
	transcript := claudeTranscriptFixture(t, root)
	now := time.Now().Truncate(time.Second)
	reset := now.Add(time.Minute).Unix()
	s := claudeFixtureSource
	for _, tc := range []struct {
		name  string
		input *strings.Reader
		want  error
	}{
		{"malformed", strings.NewReader(`{"fixture-private":`), errClaudeInput},
		{"oversized", strings.NewReader(strings.Repeat(" ", claudeInputLimit+1)), errClaudeInput},
		{"absent", claudePayload(transcript, "{}"), errClaudeWindows},
		{"null", claudePayload(transcript, `{"five_hour":null,"seven_day":null}`), errClaudeWindows},
		{"incomplete", claudePayload(transcript, fmt.Sprintf(`{"five_hour":{"resets_at":%d}}`, reset)), errClaudeInput},
		{"invalid percentage", claudePayload(transcript, fmt.Sprintf(`{"five_hour":{"used_percentage":101,"resets_at":%d}}`, reset)), errClaudeInput},
		{"invalid seconds", claudePayload(transcript, fmt.Sprintf(`{"five_hour":{"used_percentage":2,"resets_at":%d}}`, reset*1000)), errClaudeInput},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := CaptureClaude(dataDir, s, root, tc.input, now)
			if err != tc.want || got != "" {
				t.Fatalf("capture = %q, %v, want %v", got, err, tc.want)
			}
			if res := ReadClaude(dataDir, s, now); res.Code != "relay_missing" || len(res.Samples) != 0 {
				t.Fatalf("invalid data saved: %+v", res)
			}
		})
	}
	valid := fmt.Sprintf(`{"five_hour":{"used_percentage":9,"resets_at":%d}}`, reset)
	if _, err := CaptureClaude(dataDir, s, root, claudePayload(transcript, valid), now); err != nil {
		t.Fatal(err)
	}
	if res := ReadClaude(dataDir, s, now.Add(-time.Second)); res.Code != "relay_invalid" || len(res.Samples) != 0 {
		t.Fatalf("future read = %+v", res)
	}
	if res := ReadClaude(dataDir, s, time.Unix(reset, 0)); res.Code != "relay_stale" || len(res.Samples) != 0 {
		t.Fatalf("expired read = %+v", res)
	}
	path := filepath.Join(claudeRelayDir(dataDir), s.ID()+".json")
	for _, invalid := range []string{"{", strings.Repeat(" ", claudeCaptureLimit+1)} {
		if err := os.WriteFile(path, []byte(invalid), 0600); err != nil {
			t.Fatal(err)
		}
		if res := ReadClaude(dataDir, s, now); res.Code != "relay_invalid" || len(res.Samples) != 0 {
			t.Fatalf("invalid stored read = %+v", res)
		}
	}
}

func TestClaudeConcurrentRedraw(t *testing.T) {
	used := func(v float64, reset int64) *claudeReading {
		return &claudeReading{claudeUsage: claudeUsage{Used: &v, Reset: reset}}
	}
	current := used(40, 200)
	for _, old := range []*claudeReading{nil, used(100, 150), used(10, 200), used(40, 200)} {
		if retainedClaudeReading(current, old) != current {
			t.Fatal("cached redraw replaced reading")
		}
	}
	for _, next := range []*claudeReading{used(45, 200), used(1, 300)} {
		if retainedClaudeReading(current, next) != next {
			t.Fatal("lost new observation")
		}
	}
}

func TestCaptureClaudeContextInterruptsBlockedStdin(t *testing.T) {
	dataDir := t.TempDir()
	root := t.TempDir()
	s := Source{Client: "claude", Profile: "p1", Account: "a1", Subscription: "claude-pro"}
	pr, pw := io.Pipe()
	defer func() {
		_ = pw.Close()
		_ = pr.Close()
	}()
	ctx, cancel := context.WithTimeout(t.Context(), 80*time.Millisecond)
	defer cancel()

	start := time.Now()
	_, err := CaptureClaudeContext(ctx, ClaudeCaptureTarget{
		Dir: dataDir, Source: s, ProjectsRoot: root, Now: time.Now().UTC(),
	}, pr)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("got %v, want context.DeadlineExceeded", err)
	}
	if time.Since(start) > time.Second {
		t.Fatalf("CaptureClaudeContext blocked for %v after cancel", time.Since(start))
	}
	if res := ReadClaude(dataDir, s, time.Now().UTC()); res.Code != "relay_missing" {
		t.Fatalf("canceled capture should not persist: %+v", res)
	}
}

func TestClaudeResetForms(t *testing.T) {
	now := time.Now().Truncate(time.Second)
	reset := now.Add(time.Hour)
	for form, want := range map[string]int64{
		fmt.Sprint(reset.Unix()):                                            reset.Unix(),
		fmt.Sprintf("%d.0", reset.Unix()):                                   reset.Unix(),
		fmt.Sprintf("%d.75", reset.Unix()):                                  reset.Unix(),
		fmt.Sprintf("%q", reset.UTC().Format(time.RFC3339)):                 reset.Unix(),
		fmt.Sprintf("%q", reset.Format("2006-01-02T15:04:05.000000-07:00")): reset.Unix(),
		"null": 0,
	} {
		var got claudeUsage
		if err := json.Unmarshal(fmt.Appendf(nil, `{"used_percentage":2,"resets_at":%s}`, form), &got); err != nil || got.Reset != want || *got.Used != 2 {
			t.Errorf("%s: %+v, %v", form, got, err)
		}
	}
	for _, form := range []string{`""`, `"soon"`, `"1798176600"`, "true", "{}", "[1]", "1e300"} {
		if err := json.Unmarshal(fmt.Appendf(nil, `{"used_percentage":2,"resets_at":%s}`, form), new(claudeUsage)); err == nil {
			t.Errorf("%s passes for a reset", form)
		}
	}

	dataDir, root := t.TempDir(), filepath.Join(t.TempDir(), "projects")
	transcript := claudeTranscriptFixture(t, root)
	limits := fmt.Sprintf(`{"five_hour":{"used_percentage":2,"resets_at":%d.0}}`, reset.Unix())
	if _, err := CaptureClaude(dataDir, claudeFixtureSource, root, claudePayload(transcript, limits), now); err != nil {
		t.Fatal(err)
	}
	saved, err := os.ReadFile(filepath.Join(claudeRelayDir(dataDir), claudeFixtureSource.ID()+".json"))
	if err != nil || !strings.Contains(string(saved), fmt.Sprintf(`"resets_at":%d,`, reset.Unix())) {
		t.Fatalf("saved %s, %v", saved, err)
	}
	if got := ReadClaude(dataDir, claudeFixtureSource, now); len(got.Samples) != 1 || !got.Samples[0].AsOf.Equal(now) || !got.Samples[0].Reset.Equal(reset) {
		t.Fatalf("read back %+v", got)
	}
}

func TestClaudeCaptureKeepsTheOtherWindow(t *testing.T) {
	root := filepath.Join(t.TempDir(), "projects")
	transcript := claudeTranscriptFixture(t, root)
	now := time.Now().Truncate(time.Second)
	five, week := now.Add(time.Hour).Unix(), now.Add(48*time.Hour).Unix()
	good := fmt.Sprintf(`{"used_percentage":15,"resets_at":%d}`, week)
	for _, tc := range []struct{ name, five, kept string }{
		{"no percentage", fmt.Sprintf(`{"used_percentage":null,"resets_at":%d}`, five), "weekly"},
		{"no reset", `{"used_percentage":0,"resets_at":null}`, "weekly"},
		{"a reset of zero", `{"used_percentage":0,"resets_at":0}`, "weekly"},
		{"a reset that passed", fmt.Sprintf(`{"used_percentage":99,"resets_at":%d}`, now.Unix()), "weekly"},
		{"too much", fmt.Sprintf(`{"used_percentage":100.5,"resets_at":%d}`, five), ""},
		{"too little", fmt.Sprintf(`{"used_percentage":-1,"resets_at":%d}`, five), ""},
		{"milliseconds", fmt.Sprintf(`{"used_percentage":2,"resets_at":%d}`, five*1000), ""},
		{"milliseconds without a percentage", fmt.Sprintf(`{"resets_at":%d}`, five*1000), ""},
	} {
		dataDir := t.TempDir()
		line, err := CaptureClaude(dataDir, claudeFixtureSource, root, claudePayload(transcript, fmt.Sprintf(`{"five_hour":%s,"seven_day":%s}`, tc.five, good)), now)
		if tc.kept == "" {
			if !errors.Is(err, errClaudeInput) {
				t.Errorf("%s: %q, %v", tc.name, line, err)
			}
			continue
		}
		got := ReadClaude(dataDir, claudeFixtureSource, now)
		if err != nil || line != "Claude weekly 15.0%" || len(got.Samples) != 1 || got.Samples[0].Period != tc.kept {
			t.Errorf("%s: %q, %v, %+v", tc.name, line, err, got)
		}
		// A window that empties for a moment does not wipe the one on record.
		full := fmt.Sprintf(`{"five_hour":{"used_percentage":40,"resets_at":%d},"seven_day":%s}`, five, good)
		for _, limits := range []string{full, fmt.Sprintf(`{"five_hour":%s,"seven_day":%s}`, tc.five, good)} {
			if _, err := CaptureClaude(dataDir, claudeFixtureSource, root, claudePayload(transcript, limits), now); err != nil {
				t.Fatal(tc.name, err)
			}
		}
		if got := ReadClaude(dataDir, claudeFixtureSource, now); len(got.Samples) != 2 || *got.Samples[0].Used != 40 {
			t.Errorf("%s after a full one: %+v", tc.name, got)
		}
	}
}
