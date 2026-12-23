package adapter

import (
	"context"
	"crypto/sha256"
	"fmt"
	"strings"
	"testing"

	"github.com/jinhuang712/tokenbit/internal/codex"
	"github.com/jinhuang712/tokenbit/internal/meter"
)

func TestGeminiMigrationAndMessageRevisions(t *testing.T) {
	root := "/example/project"
	meta := fmt.Sprintf(`"sessionId":"session-copy","projectHash":"%x","lastUpdated":"2026-12-19T12:02:00Z"`, sha256.Sum256([]byte(root)))
	pending := `{"type":"gemini","id":"msg_1","timestamp":"2026-12-19T12:00:00Z","model":"gemini-3-pro","tokens":null}`
	first := `{"type":"gemini","id":"msg_1","timestamp":"2026-12-19T12:00:00Z","model":"gemini-3-pro","tokens":{"input":13,"output":3,"cached":7,"thoughts":2,"tool":5,"total":23}}`
	activity := `{"type":"gemini","id":"msg_2","timestamp":"2026-12-19T12:00:01Z","model":"gemini-3-pro"}`
	user := `{"type":"user","id":"msg_3","timestamp":"2026-12-19T12:00:02Z","content":[{"text":"discarded"}]}`
	json := "{" + meta + ",\"messages\":[" + first + "," + activity + "," + user + "]}"
	jsonl := strings.Join([]string{
		"{" + meta + "}",
		pending,
		`{"$set":{"messages":[` + activity + `]}}`,
		first,
		`{"$patch":{"id":"msg_1","content":"discarded"}}`,
		`{"$rewindTo":"msg_1"}`,
		user,
		"",
	}, "\n")
	legacy, err := Gemini(context.Background(), strings.NewReader(json), "legacy.json")
	if err != nil {
		t.Fatal(err)
	}
	current, err := Gemini(context.Background(), strings.NewReader(jsonl), "current.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	want := codex.Tokens{Input: 18, Cached: 7, Output: 5, Reasoning: 2, Total: 23}
	for _, batch := range []meter.Batch{legacy, current} {
		if len(batch.Events) != 2 || batch.Gaps["missing_usage"] != 1 || batch.Partial {
			t.Fatalf("unexpected batch: %+v", batch)
		}
		event := batch.Events[0]
		if event.ID != "gemini:"+meter.Hash("msg_1") || event.Session != meter.Hash("session-copy") ||
			event.Project != meter.Hash(root) || event.Tokens != want || event.NoUsage || event.NoCache {
			t.Fatalf("unexpected usage event: %+v", event)
		}
		if event = batch.Events[1]; event.ID != "gemini:"+meter.Hash("msg_2") || !event.NoUsage {
			t.Fatalf("unexpected activity event: %+v", event)
		}
	}
	if got := current.Events[0].Line; got != 4 || current.Offset != int64(len(jsonl)) {
		t.Fatalf("unexpected JSONL position: %+v", current)
	}
}

func TestGeminiDistinguishesMissingFromZero(t *testing.T) {
	input := `{"sessionId":"s","projectHash":"not-a-project-digest"}` + "\n" +
		`{"type":"gemini","id":"a","timestamp":"2026-12-19T12:00:00Z","tokens":{"input":0,"output":0,"cached":0}}` + "\n" +
		`{"type":"gemini","id":"b","timestamp":"2026-12-19T12:00:01Z","tokens":{"input":0,"output":0,"cached":null}}` + "\n" +
		`{"type":"gemini","id":"c","timestamp":"2026-12-19T12:00:02Z","tokens":{"input":0,"cached":0}}` + "\n" +
		`{"type":"gemini","id":"d","timestamp":"2026-12-19T12:00:03Z","tokens":{"input":2,"output":0,"cached":4}}` + "\n" +
		`{"type":"gemini","id":"tail","timestamp":"2026-12-19T12:00:04Z","tokens":{"input":1,"output":2}}`
	batch, err := Gemini(context.Background(), strings.NewReader(input), "gemini.jsonl")
	if err != nil || len(batch.Events) != 4 || batch.Gaps["missing_usage"] != 1 || batch.Gaps["invalid_usage"] != 1 || !batch.Partial {
		t.Fatalf("unexpected batch: %+v (%v)", batch, err)
	}
	if a, b, c, d := batch.Events[0], batch.Events[1], batch.Events[2], batch.Events[3]; a.NoCache || a.NoUsage ||
		b.NoUsage || !b.NoCache || !c.NoUsage || !d.NoUsage || a.Project != "unknown" {
		t.Fatalf("unexpected usage coverage: %+v", batch.Events)
	}
	if got, want := batch.Offset, int64(strings.LastIndexByte(input, '\n')+1); got != want {
		t.Fatalf("offset = %d, want %d", got, want)
	}
	partial, err := Gemini(context.Background(), strings.NewReader(`{"messages":[`), "gemini.json")
	if err != nil || !partial.Partial || len(partial.Events) != 0 {
		t.Fatalf("unexpected partial snapshot: %+v (%v)", partial, err)
	}
	oversized := `{"messages":[]}` + strings.Repeat(" ", maxGeminiSnapshotBytes)
	if _, err := Gemini(context.Background(), strings.NewReader(oversized), "oversized.json"); err == nil {
		t.Fatal("accepted oversized legacy snapshot")
	}
}

func TestGeminiRejectsYear10000UTCTimestamps(t *testing.T) {
	input := `{"sessionId":"s1","lastUpdated":"9999-12-31T23:59:59-01:00","messages":[` +
		`{"type":"gemini","id":"bad","timestamp":"9999-12-31T23:59:59-01:00","tokens":{"input":1,"output":1}},` +
		`{"type":"gemini","id":"ok","timestamp":"2026-12-19T12:00:00Z","tokens":{"input":2,"output":3}}]}`
	batch, err := Gemini(context.Background(), strings.NewReader(input), "session.json")
	if err != nil || len(batch.Events) != 1 || batch.Gaps["invalid_timestamp"] != 1 || !batch.Events[0].Revised.IsZero() {
		t.Fatalf("expected bad event skipped and invalid lastUpdated cleared, got %+v err=%v", batch, err)
	}
}
