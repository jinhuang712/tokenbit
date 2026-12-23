package codex

import (
	"encoding/json"
	"strings"
	"testing"
)

const (
	replyHeader    = `{"timestamp":"2026-01-02T12:00:00Z","type":"session_meta","payload":{"id":"s","model_provider":"openai"}}` + "\n" + `{"type":"turn_context","payload":{"turn_id":"t","model":"gpt-5.5"}}` + "\n"
	replyThinking  = `{"timestamp":"2026-01-02T12:00:03Z","type":"event_msg","payload":{"type":"item_completed","turn_id":"t","item":{"type":"Reasoning","id":"i"},"started_at_ms":1767355201000,"completed_at_ms":1767355203000}}` + "\n"
	replyThought   = `{"timestamp":"2026-01-02T12:00:03Z","type":"response_item","payload":{"type":"reasoning","summary":[]}}` + "\n"
	replyCall      = `{"timestamp":"2026-01-02T12:00:05Z","type":"response_item","payload":{"type":"function_call","name":"shell"}}` + "\n"
	replyCallEnded = `{"timestamp":"2026-01-02T12:00:30Z","type":"response_item","payload":{"type":"function_call_output","output":"{\"type\":\"message\"}"}}` + "\n"
	replyPrompt    = `{"timestamp":"2026-01-02T12:00:40Z","type":"response_item","payload":{"type":"message","role":"user"}}` + "\n"
)

func replyBill(id string) string {
	return `{"timestamp":"2026-01-02T12:00:06Z","type":"token_usage_record","payload":{"response_id":"` + id + `","model":"gpt-5.5","turn_id":"t","usage":{"input_tokens":10,"cached_input_tokens":0,"output_tokens":45,"total_tokens":55}}}` + "\n"
}

func TestReplyTimeRunsFromTheFirstItemToTheLast(t *testing.T) {
	for _, c := range []struct {
		name, lines string
		want        []int64
	}{
		{"thinking, then a call", replyThinking + replyThought + replyCall + replyBill("a"), []int64{4000}},
		{"the thought is logged first", replyThought + replyThinking + replyBill("a"), []int64{2000}},
		{"opens with a call", replyCall + replyThinking + replyBill("a"), []int64{0}},
		{"a result of a tool is no output", replyThinking + replyCallEnded + replyBill("a"), []int64{2000}},
		{"the next reply starts anew", replyThinking + replyCall + replyBill("a") + replyCallEnded + replyCall + replyBill("b"), []int64{4000, 0}},
		{"a reply that was cut off", replyThinking + replyPrompt + replyCall + replyBill("a"), []int64{0}},
	} {
		t.Run(c.name, func(t *testing.T) {
			var cursor Cursor
			events, err := cursor.Read(t.Context(), strings.NewReader(replyHeader+c.lines), nil)
			if err != nil || len(events) != len(c.want) {
				t.Fatal(events, err)
			}
			for i, want := range c.want {
				if events[i].OutputMS != want {
					t.Errorf("reply %d took %d ms, want %d", i, events[i].OutputMS, want)
				}
			}
		})
	}
}

func TestReplyTimeAcrossReads(t *testing.T) {
	var cursor Cursor
	if _, err := cursor.Read(t.Context(), strings.NewReader(replyHeader+replyThinking), nil); err != nil {
		t.Fatal(err)
	}
	state, err := json.Marshal(cursor)
	if err != nil {
		t.Fatal(err)
	}
	cursor = Cursor{}
	if err := json.Unmarshal(state, &cursor); err != nil {
		t.Fatal(err)
	}
	events, err := cursor.Read(t.Context(), strings.NewReader(replyCall+replyBill("a")), nil)
	if err != nil || len(events) != 1 || events[0].OutputMS != 4000 {
		t.Fatalf("%+v %v", events, err)
	}
}
