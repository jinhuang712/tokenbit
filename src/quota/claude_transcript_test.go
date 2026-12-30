package quota

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestALongOutputHidesNoAnswer(t *testing.T) {
	line := func(size int) string {
		return `{"type":"user","text":"` + strings.Repeat("x", size) + "\"}\n"
	}
	for _, tc := range []struct {
		name  string
		after string
		found bool
	}{
		{"one long line", line(3 << 20), true},
		{"many lines", strings.Repeat(line(1000), 3000), true},
		{"to the edge of a step", line(claudeTailChunk - len(line(0))), true},
		{"more than anybody reads", strings.Repeat(line(1<<20), 17), false},
	} {
		h := newClaudeHome(t)
		h.drawing("busy", 0, h.answer(9*time.Minute)+h.answer(time.Minute)+tc.after, map[string]any{"seven_day": h.window(85, 48*time.Hour)})
		if got := h.read(); (len(got) == 1 && got[0].AsOf.Equal(h.now.Add(-time.Minute))) != tc.found {
			t.Errorf("%s: %+v", tc.name, got)
		}
	}
}

func TestAnAnswerIsFoundWhereverAStepEnds(t *testing.T) {
	h := newClaudeHome(t)
	want := h.now.Add(-time.Minute)
	for over := range 2 * len(h.answer(time.Minute)) {
		data := h.answer(9*time.Minute) + h.answer(time.Minute) + strings.Repeat("x", claudeTailChunk-over)
		if got := claudeAnswerBefore(strings.NewReader(data), int64(len(data)), h.now); !got.Equal(want) {
			t.Fatalf("%d bytes over the edge: %s", over, got)
		}
	}
	if got := claudeAnswerBefore(strings.NewReader("x"), 5, h.now); !got.IsZero() {
		t.Error("a transcript that shrank", got)
	}
}

// After a request that failed, Claude Code writes down words of its own.
func TestAFailedRequestIsNoAnswer(t *testing.T) {
	h := newClaudeHome(t)
	at := h.now.Add(-time.Minute).Format(time.RFC3339)
	for line, answers := range map[string]bool{
		`{"type":"assistant","timestamp":%q,"message":{"model":"claude-opus-5-5"}}`:                           true,
		`{"type":"assistant","timestamp":%q,"isApiErrorMessage":false,"message":{"model":"claude-opus-5-5"}}`: true,
		`{"type":"assistant","timestamp":%q,"isApiErrorMessage":true,"message":{"model":"claude-opus-5-5"}}`:  false,
		`{"type":"assistant","timestamp":%q,"message":{"model":"<synthetic>"}}`:                               false,
		`{"type":"assistant","timestamp":%q,"isApiErrorMessage":true,"message":{"model":"<synthetic>"}}`:      false,
	} {
		data, want := h.answer(9*time.Minute)+fmt.Sprintf(line, at)+"\n", 9*time.Minute
		if answers {
			want = time.Minute
		}
		if got := claudeAnswerBefore(strings.NewReader(data), int64(len(data)), h.now); !got.Equal(h.now.Add(-want)) {
			t.Errorf("%s: %s", line, got)
		}
		h.drawing("failed", 0, data, map[string]any{"seven_day": h.window(85, 48*time.Hour)})
		if got := h.read(); len(got) != 1 || !got[0].AsOf.Equal(h.now.Add(-want)) {
			t.Errorf("%s, by the plugin: %+v", line, got)
		}
	}
}

func TestProjectsBehindALink(t *testing.T) {
	h := newClaudeHome(t)
	outside := filepath.Join(filepath.Dir(h.path), "elsewhere")
	if err := errors.Join(os.MkdirAll(outside, 0o700), os.MkdirAll(h.path, 0o700)); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, h.projects()); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	h.session("busy", time.Minute, 85)
	actual := filepath.Join(outside, "work", "busy.jsonl")
	until := h.now
	if lastClaudeAnswer(h.projects(), actual, until).IsZero() || lastClaudeAnswer(outside, filepath.Join(h.projects(), "work", "busy.jsonl"), until).IsZero() {
		t.Error("a transcript is lost behind the link")
	}
	if len(h.read()) != 1 {
		t.Error("the session is lost behind the link")
	}
	stray := filepath.Join(filepath.Dir(h.path), "stray.jsonl")
	if err := errors.Join(os.WriteFile(stray, []byte(h.answer(time.Minute)), 0o600), os.Symlink(stray, filepath.Join(outside, "work", "stray.jsonl"))); err != nil {
		t.Fatal(err)
	}
	if !lastClaudeAnswer(h.projects(), filepath.Join(h.projects(), "work", "stray.jsonl"), until).IsZero() {
		t.Error("a link leads out of the projects")
	}
}

// Windows connects to another computer as soon as such a path is looked up, so
// it is turned down for what it is and not for what is there.
func TestNoTranscriptIsLookedUpOnTheNetwork(t *testing.T) {
	h := newClaudeHome(t)
	h.session("busy", time.Minute, 85)
	actual := filepath.Join(h.projects(), "work", "busy.jsonl")
	if !isClaudeTranscript(h.projects(), actual) {
		t.Fatal("the transcript itself")
	}
	for _, path := range []string{`\\server\share\transcript.jsonl`, "//server/share/transcript.jsonl", `/\server/share/transcript.jsonl`, `\/server/share/transcript.jsonl`} {
		if !isNetworkPath(path) {
			t.Errorf("%s is taken for a local path", path)
		}
		projects := path[:strings.LastIndexAny(path, `/\`)]
		for _, pair := range [][2]string{{h.projects(), path}, {projects, actual}, {projects, path}} {
			if _, _, err := findClaudeTranscript(pair[0], pair[1]); !errors.Is(err, errClaudeScope) {
				t.Errorf("%q: %v", pair, err)
			}
		}
	}
	// Here these lead to the very same files, and are still not followed.
	if isClaudeTranscript(h.projects(), "/"+actual) || isClaudeTranscript("/"+h.projects(), actual) {
		t.Error("a path with two slashes is looked up")
	}
	for _, path := range []string{"", "/", `\`, "/a", "a//b", `C:\\a`, h.projects(), actual} {
		if isNetworkPath(path) {
			t.Errorf("%q is taken for a network path", path)
		}
	}
}
