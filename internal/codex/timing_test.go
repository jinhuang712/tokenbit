package codex

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"
)

const timingHeader = `{"type":"session_meta","payload":{"id":"private-session"}}` + "\n"
const validTiming = `"started_at_ms":1700000000000,"completed_at_ms":1700000003000,"content_token_count":120,`

func messageRow(thread, turn, item, phase, timing string) string {
	return fmt.Sprintf(`{"timestamp":"2026-01-02T13:00:00+01:00","type":"event_msg","payload":{"type":"item_completed","thread_id":%q,"turn_id":%q,%s"item":{"type":"AgentMessage","id":%q,"phase":%s,"content":"private-content"}}}`+"\n", thread, turn, timing, item, phase)
}

func TestMessageTimingAcrossReads(t *testing.T) {
	context := `{"type":"turn_context","payload":{"turn_id":"private-first-turn","model":"context-model"}}` + "\n"
	first := messageRow("private-session", "private-first-turn", "private-first-item", `"final_answer"`, validTiming)
	start := `{"timestamp":"2026-01-02T12:01:00Z","type":"event_msg","payload":{"type":"task_started","turn_id":"private-second-turn"}}` + "\n"
	second := messageRow("", "private-second-turn", "private-second-item", `"commentary"`, validTiming)
	data := timingHeader + context + first + start + second

	var cursor Cursor
	events, err := cursor.Read(t.Context(), strings.NewReader(data[:len(data)-2]), nil)
	wantFirst := MessageTiming{
		ID: Hash("private-first-item"), Turn: Hash("private-first-turn"), Model: "context-model",
		Phase: "final_answer", At: time.Date(2026, 1, 2, 12, 0, 0, 0, time.UTC), Tokens: 120, DurationMS: 3000,
	}
	if err != nil || len(events) != 0 || !cursor.Partial || len(cursor.Messages) != 1 || cursor.Messages[0] != wantFirst {
		t.Fatalf("first read: events %+v, messages %+v, partial %v, error %v", events, cursor.Messages, cursor.Partial, err)
	}

	state, err := json.Marshal(cursor)
	if err != nil || strings.Contains(string(state), "private-") || strings.Contains(string(state), "Messages") {
		t.Fatalf("persisted cursor: %s (%v)", state, err)
	}
	cursor = Cursor{}
	if err := json.Unmarshal(state, &cursor); err != nil {
		t.Fatal(err)
	}
	// An exact replay retains its identity. The later turn has no matching model context.
	events, err = cursor.Read(t.Context(), strings.NewReader(data[cursor.Offset:]+first), nil)
	if err != nil || len(events) != 0 || cursor.Partial || len(cursor.Messages) != 2 || cursor.Messages[1] != wantFirst {
		t.Fatalf("resumed read: events %+v, messages %+v, partial %v, error %v", events, cursor.Messages, cursor.Partial, err)
	}
	wantSecond := MessageTiming{
		ID: Hash("private-second-item"), Turn: Hash("private-second-turn"),
		Phase: "commentary", At: wantFirst.At, Tokens: 120, DurationMS: 3000,
	}
	if got := cursor.Messages[0]; got != wantSecond {
		t.Fatalf("second message: got %+v, want %+v", got, wantSecond)
	}
	if _, err := cursor.Read(t.Context(), strings.NewReader(""), nil); err != nil || len(cursor.Messages) != 0 {
		t.Fatalf("empty read: messages %+v, error %v", cursor.Messages, err)
	}
}

func TestMessageTimingIncompleteObservations(t *testing.T) {
	cases := map[string]string{
		"missing":      "",
		"nonintegral":  `"started_at_ms":100,"completed_at_ms":200,"content_token_count":1.5,`,
		"zero count":   `"started_at_ms":100,"completed_at_ms":200,"content_token_count":0,`,
		"zero start":   `"started_at_ms":0,"completed_at_ms":200,"content_token_count":2,`,
		"reversed":     `"started_at_ms":200,"completed_at_ms":100,"content_token_count":2,`,
		"zero elapsed": `"started_at_ms":100,"completed_at_ms":100,"content_token_count":2,`,
		"overflow":     `"started_at_ms":100,"completed_at_ms":9223372036854775808,"content_token_count":2,`,
		"bad types":    `"started_at_ms":[],"completed_at_ms":"200","content_token_count":true,`,
	}
	for name, timing := range cases {
		t.Run(name, func(t *testing.T) {
			row := messageRow("", "turn", "item", `{"phase":"private-unknown"}`, timing)
			var cursor Cursor
			events, err := cursor.Read(t.Context(), strings.NewReader(timingHeader+row), nil)
			if err != nil || len(events) != 0 || cursor.Skipped != 0 || len(cursor.Messages) != 1 {
				t.Fatalf("events %+v, cursor %+v, error %v", events, cursor, err)
			}
			if got := cursor.Messages[0]; got.Tokens != 0 || got.DurationMS != 0 || got.Phase != "other" {
				t.Fatalf("incomplete message: %+v", got)
			}
		})
	}
}

func TestMessageTimingIgnoresUnrelatedItems(t *testing.T) {
	row := messageRow("", "turn", "item", `"private-phase"`, validTiming)
	input := timingHeader + messageRow("other-session", "turn", "other-thread", `"final_answer"`, validTiming) +
		messageRow("", "", "no-turn", `"final_answer"`, validTiming) +
		messageRow("", "turn", "", `"final_answer"`, validTiming) +
		strings.Replace(row, `"timestamp":`, `"unknown":`, 1) +
		strings.Replace(row, `"AgentMessage"`, `"ToolCall"`, 1) +
		strings.Replace(row, `"event_msg"`, `"response_item"`, 1)
	var cursor Cursor
	events, err := cursor.Read(t.Context(), strings.NewReader(input), nil)
	if err != nil || len(events) != 0 || cursor.Skipped != 0 || len(cursor.Messages) != 0 {
		t.Fatalf("events %+v, cursor %+v, error %v", events, cursor, err)
	}
}

func TestMessageTimingSkipsInheritedHistory(t *testing.T) {
	row := messageRow("", "inherited", "item", `"final_answer"`, validTiming)
	local := messageRow("", "local", "local-item", `"final_answer"`, validTiming)
	start := func(turn string) string {
		return fmt.Sprintf(`{"type":"event_msg","payload":{"type":"task_started","turn_id":%q}}`+"\n", turn)
	}
	tests := []struct {
		name   string
		input  string
		parent func(string) map[string]bool
	}{
		{
			name: "ordinal",
			input: `{"type":"session_meta","payload":{"id":"private-session","forked_from_id":"parent","subagent_history_start_ordinal":1}}` +
				"\n" + row + local,
		},
		{
			name: "legacy",
			input: `{"type":"session_meta","payload":{"id":"private-session","forked_from_id":"parent"}}` +
				"\n" + start("inherited") + row + start("local") + local + row,
			parent: func(string) map[string]bool { return map[string]bool{Hash("inherited"): true} },
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var cursor Cursor
			events, err := cursor.Read(t.Context(), strings.NewReader(tt.input), tt.parent)
			if err != nil || len(events) != 0 || cursor.Skipped != 0 ||
				len(cursor.Messages) != 1 || cursor.Messages[0].ID != Hash("local-item") {
				t.Fatalf("events %+v, cursor %+v, error %v", events, cursor, err)
			}
		})
	}
}

func TestRequestTurnRequiresExplicitModel(t *testing.T) {
	context := `{"type":"turn_context","payload":{"turn_id":"turn","model":"fallback-model"}}` + "\n"
	request := func(id, turn, model string) string {
		return fmt.Sprintf(`{"timestamp":"2026-01-02T12:00:00Z","type":"token_usage_record","payload":{"response_id":%q,"turn_id":%q,"model":%q,"started_at_ms":"bad","usage":{"input_tokens":4,"output_tokens":1,"total_tokens":5}}}`+"\n", id, turn, model)
	}
	data := timingHeader + context + request("explicit", "turn", "actual-model") +
		request("omitted-model", "turn", "") + request("invalid-model", "turn", "invalid model") +
		request("omitted-turn", "", "actual-model")
	var cursor Cursor
	events, err := cursor.Read(t.Context(), strings.NewReader(data), nil)
	if err != nil || len(events) != 4 || cursor.Skipped != 0 || len(cursor.Messages) != 0 {
		t.Fatalf("events %+v, cursor %+v, error %v", events, cursor, err)
	}
	if got := events[0]; got.Turn != Hash("turn") || got.Model != "actual-model" || got.Identity != "r:"+Hash("explicit") {
		t.Fatalf("request with explicit model: %+v", got)
	}
	for _, got := range events[1:3] {
		if got.Turn != "" || got.Model != "fallback-model" {
			t.Fatalf("request with fallback model: %+v", got)
		}
	}
	if got := events[3]; got.Turn != "" || got.Model != "actual-model" {
		t.Fatalf("request without a turn: %+v", got)
	}
}
