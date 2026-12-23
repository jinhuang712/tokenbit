package adapter

import (
	"fmt"
	"strings"
	"testing"
)

func claudeBlock(second int, content, times string, output int) string {
	return fmt.Sprintf(`{"type":"assistant","uuid":"row-%d","sessionId":"s","timestamp":"2026-12-19T12:00:%02dZ"%s,"message":{"id":"m","model":"claude-opus-5-5","content":%s,"usage":{"input_tokens":5,"output_tokens":%d,"cache_read_input_tokens":0,"cache_creation_input_tokens":0}}}`+"\n", second, second, times, content, output)
}

func TestClaudeOutputTime(t *testing.T) {
	const thinking, text, call = `[{"type":"thinking","thinking":"private"}]`, `[{"type":"text","text":"private"}]`, `[{"type":"tool_use","input":{}}]`
	for _, c := range []struct {
		name string
		rows []string
		want int64
	}{
		{"thinking, then text", []string{claudeBlock(10, thinking, `,"thinkingDurationMs":4500`, 1), claudeBlock(12, text, "", 90)}, 6500},
		{"one call", []string{claudeBlock(10, call, `,"toolInputStreamMs":1500`, 90)}, 1500},
		{"rows out of order", []string{claudeBlock(12, text, "", 90), claudeBlock(10, thinking, `,"thinkingDurationMs":4500`, 1)}, 6500},
		{"opens with text", []string{claudeBlock(10, text, "", 1), claudeBlock(12, call, `,"toolInputStreamMs":1500`, 90)}, 0},
		{"odd duration", []string{claudeBlock(10, thinking, `,"thinkingDurationMs":"4500"`, 90)}, 0},
		{"plain text content", []string{claudeBlock(10, `"private"`, `,"thinkingDurationMs":4500`, 90)}, 0},
		{"no content", []string{claudeBlock(10, `[]`, `,"thinkingDurationMs":-1`, 90)}, 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			whole, err := Claude(t.Context(), strings.NewReader(strings.Join(c.rows, "")), 0, 0)
			if err != nil || len(whole.Events) != 1 || whole.Events[0].Output != 90 || whole.Events[0].OutputMS != c.want {
				t.Fatalf("%+v %v", whole.Events, err)
			}
			// The rows can also arrive one read at a time.
			joined := whole.Events[0]
			for i, row := range c.rows {
				part, err := Claude(t.Context(), strings.NewReader(row), 0, 0)
				if err != nil || len(part.Events) != 1 {
					t.Fatal(part, err)
				}
				if i == 0 {
					joined = part.Events[0]
				} else {
					MergeClaude(&joined, part.Events[0])
				}
			}
			if joined.OutputMS != c.want {
				t.Fatalf("joined over reads: %d ms, want %d", joined.OutputMS, c.want)
			}
		})
	}
}
