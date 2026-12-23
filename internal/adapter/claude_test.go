package adapter

import (
	"context"
	"encoding/json"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/jinhuang712/tokenbit/internal/codex"
	"github.com/jinhuang712/tokenbit/internal/meter"
)

func TestClaudeResumesAtCompleteLines(t *testing.T) {
	first := `{"type":"assistant","uuid":"row-1","sessionId":"session-abc","version":"2.1.347","timestamp":"2026-12-19T12:00:00Z","message":{"id":"msg_1","model":"claude-opus-5","content":"ignored private text","usage":{"input_tokens":5,"output_tokens":7,"cache_read_input_tokens":11,"cache_creation_input_tokens":23,"cache_creation":{"ephemeral_5m_input_tokens":13,"ephemeral_1h_input_tokens":10}}}}` + "\r\n"
	malformed := "{bad json}\n"
	last := `{"type":"assistant","uuid":"row-2","sessionId":"session-abc","timestamp":"2026-12-19T12:00:01Z","message":{"id":"msg_1","model":"claude-opus-5","usage":{"input_tokens":5,"output_tokens":8,"cache_read_input_tokens":11,"cache_creation_input_tokens":23,"cache_creation":{"ephemeral_5m_input_tokens":13,"ephemeral_1h_input_tokens":10}}}}`
	complete := first + malformed
	batch, err := Claude(context.Background(), strings.NewReader(complete+last), 93, 14)
	if err != nil {
		t.Fatal(err)
	}
	if batch.Offset != 93+int64(len(complete)) || batch.Line != 16 || !batch.Partial || batch.Gaps["malformed_record"] != 1 || len(batch.Events) != 1 {
		t.Fatalf("unexpected first batch: %+v", batch)
	}
	want := codex.Tokens{Input: 39, Cached: 11, Written: 23, Output: 7, Total: 46}
	event := batch.Events[0]
	if event.Tokens != want || event.WriteHour != 10 || event.NoUsage || event.NoCache || event.Version != "2.1.347" ||
		event.ID != "claude:"+meter.Hash("msg_1") || event.Session != meter.Hash("session-abc") {
		t.Fatalf("unexpected event: %+v", event)
	}
	raw, err := json.Marshal(event)
	if err != nil || strings.Contains(string(raw), "ignored private text") || strings.Contains(string(raw), "session-abc") || strings.Contains(string(raw), "row-1") {
		t.Fatalf("unexpected serialized event: %s", raw)
	}
	retry, err := Claude(context.Background(), strings.NewReader(last+"\n"), batch.Offset, batch.Line)
	if err != nil || retry.Partial || len(retry.Events) != 1 || retry.Line != 17 || retry.Offset != batch.Offset+int64(len(last)+1) {
		t.Fatalf("unexpected second batch: %+v (%v)", retry, err)
	}
	if retry.Events[0].ID != event.ID || retry.Events[0].Output != 8 || !retry.Events[0].Revised.After(event.Revised) {
		t.Fatalf("unexpected revision: %+v", retry.Events[0])
	}
}

func TestClaudeDeduplicatesCopiesAndKeepsUsageEvidence(t *testing.T) {
	root, err := filepath.Abs("example-project")
	if err != nil {
		t.Fatal(err)
	}
	cwd, err := json.Marshal(root + string(filepath.Separator) + ".")
	if err != nil {
		t.Fatal(err)
	}
	input := `{"type":"assistant","uuid":"row-1","sessionId":"main","cwd":` + string(cwd) + `,"timestamp":"2026-12-19T12:00:00Z","message":{"id":"msg_1","model":"claude-opus-5"}}` + "\n" +
		`{"type":"progress","sessionId":"copied","data":{"message":{"type":"assistant","uuid":"row-2","timestamp":"2026-12-19T12:00:01Z","message":{"id":"msg_1","model":"claude-opus-5","usage":{"input_tokens":0,"output_tokens":0,"cache_read_input_tokens":0,"cache_creation_input_tokens":0}}}}}` + "\n" +
		`{"type":"assistant","uuid":"row-3","sessionId":"main","timestamp":"2026-12-19T12:00:02Z","message":{"id":"msg_1","model":"claude-opus-5","usage":{"input_tokens":0,"output_tokens":0}}}` + "\n" +
		`{"type":"assistant","uuid":"row-4","sessionId":"main","timestamp":"2026-12-19T12:00:03Z","message":{"id":"msg_2","model":"C:/Users/private/token","usage":{"input_tokens":0,"output_tokens":0}}}` + "\n" +
		`{"type":"assistant","uuid":"row-5","sessionId":"main","timestamp":"2026-12-19T12:00:04Z","message":{"id":"msg_3","model":"claude-opus-5","usage":{"input_tokens":3}}}` + "\n" +
		`{"type":"assistant","uuid":"row-6","sessionId":"main","timestamp":"2026-12-19T12:00:05Z","message":{"id":"msg_4","model":"<synthetic>","usage":{"input_tokens":0,"output_tokens":0}}}` + "\n"
	batch, err := Claude(context.Background(), strings.NewReader(input), 0, 0)
	if err != nil || len(batch.Events) != 3 || batch.Gaps["missing_usage"] != 1 {
		t.Fatalf("unexpected batch: %+v (%v)", batch, err)
	}
	event := batch.Events[0]
	wantMirrors := []string{meter.Hash("row-1"), meter.Hash("row-2"), meter.Hash("row-3")}
	if event.NoUsage || event.NoCache || event.Total != 0 || event.Line != 1 || event.Project != meter.Hash(root) ||
		event.Session != meter.Hash("main") || !reflect.DeepEqual(event.MirrorIDs, wantMirrors) {
		t.Fatalf("unexpected merged event: %+v", event)
	}
	if event = batch.Events[1]; event.NoUsage || !event.NoCache || event.Model != "" || event.Project != "unknown" {
		t.Fatalf("unexpected incomplete cache evidence: %+v", event)
	}
	if event = batch.Events[2]; !event.NoUsage {
		t.Fatalf("unexpected usage for incomplete message: %+v", event)
	}
}

func TestClaudeOversizedLineRecovery(t *testing.T) {
	oversized := strings.Repeat("x", chatMaxLine+1)
	record := `{"type":"assistant","timestamp":"2026-12-19T12:00:00Z","message":{"id":"msg_1","usage":{"input_tokens":1,"output_tokens":1}}}` + "\n"
	batch, err := Claude(context.Background(), strings.NewReader(oversized+"\n"+record), 0, 0)
	if err != nil || batch.Partial || batch.Line != 2 || batch.Offset != int64(len(oversized)+1+len(record)) ||
		batch.Gaps["oversized_record"] != 1 || len(batch.Events) != 1 {
		t.Fatalf("unexpected completed oversized line handling: %+v (%v)", batch, err)
	}
	batch, err = Claude(context.Background(), strings.NewReader(record+oversized), 0, 0)
	if err != nil || !batch.Partial || batch.Line != 1 || batch.Offset != int64(len(record)) || len(batch.Gaps) != 0 {
		t.Fatalf("unexpected partial oversized line handling: %+v (%v)", batch, err)
	}
}

func TestClaudeRejectsYear10000UTCTimestamp(t *testing.T) {
	line := `{"type":"assistant","timestamp":"9999-12-31T23:59:59-01:00","message":{"id":"msg_overflow","usage":{"input_tokens":1,"output_tokens":1}}}` + "\n"
	batch, err := Claude(context.Background(), strings.NewReader(line), 0, 0)
	if err != nil || len(batch.Events) != 0 || batch.Gaps["invalid_timestamp"] != 1 {
		t.Fatalf("expected invalid_timestamp gap and 0 events, got %+v err=%v", batch, err)
	}
}
