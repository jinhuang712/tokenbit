package index

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestReadChangeCodexWindowWithoutResetStaysZeroAndValid(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "session.jsonl")
	at := time.Now().UTC().Truncate(time.Second)
	data := `{"type":"session_meta","payload":{"id":"s-zero-reset","creator_account_id":"acct","account_scoped":true}}` + "\n" +
		`{"type":"event_msg","timestamp":"` + at.Format(time.RFC3339) + `","payload":{"type":"token_count","rate_limits":{"limit_id":"codex","primary":{"window_minutes":300,"used_percent":42,"resets_at":0}}}}` + "\n"
	if err := os.WriteFile(path, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	ch, err := readChange(t.Context(), file{path: path, key: "k1", client: "codex", profile: "p1"}, stream{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if ch == nil || len(ch.windows) != 1 {
		t.Fatalf("expected 1 codex window, got %+v", ch)
	}
	w := ch.windows[0]
	if !w.Reset.IsZero() || w.Fixed || !w.Valid() {
		t.Fatalf("expected zero reset, Fixed=false, Valid=true; got Reset=%v Fixed=%v Valid=%v", w.Reset, w.Fixed, w.Valid())
	}
	if !ch.state.CodexZeroResetChecked {
		t.Fatal("expected CodexZeroResetChecked=true on newly indexed cursor")
	}
	// Simulate an upgraded pre-fix cursor on the unchanged file: it must replay once.
	legacy := ch.state
	legacy.CodexZeroResetChecked = false
	replayed, err := readChange(t.Context(), file{path: path, key: "k1", client: "codex", profile: "p1"}, legacy, nil)
	if err != nil || replayed == nil || !replayed.replace || len(replayed.windows) != 1 || !replayed.state.CodexZeroResetChecked {
		t.Fatalf("expected legacy codex cursor to replay once for zero-reset windows: replayed=%+v err=%v", replayed, err)
	}
}

// A new version reads every log once more. A log that is empty, or whose
// writer died within a line, must pass that: it is not a rewrite in progress.
func TestLogsAreReadAgainUnlessARewriteIsCaughtHalfway(t *testing.T) {
	const line, whole = `{"type":"user"}` + "\n", `{"sessionId":"s","messages":[]}`
	for _, c := range []struct {
		name, client, before, now string
		refused                   bool
	}{
		{name: "empty log", client: "claude"},
		{name: "unfinished last line", client: "claude", before: line + line[:9], now: line + line[:9]},
		{name: "emptied log", client: "claude", before: line, refused: true},
		{name: "half of a shorter log", client: "claude", before: line + line, now: line[:9], refused: true},
		{name: "half of a longer snapshot", client: "gemini", before: whole, now: `{"sessionId":"s","messages":[{"id":"a","type":"user"`, refused: true},
	} {
		t.Run(c.name, func(t *testing.T) {
			v := file{client: c.client, key: "log", profile: "default", path: filepath.Join(t.TempDir(), "log.json")}
			writeProfileFixture(t, v.path, c.before)
			first, err := readChange(t.Context(), v, stream{}, nil)
			if err != nil || first == nil {
				t.Fatal("first read", err)
			}
			writeProfileFixture(t, v.path, c.now)
			old := first.state
			old.OutputRead = false
			again, err := readChange(t.Context(), v, old, nil)
			if refused := err != nil; refused != c.refused || !refused && (again == nil || !again.replace) {
				t.Fatalf("read again: %+v %v", again, err)
			}
		})
	}
}
