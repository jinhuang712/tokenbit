package adapter

import (
	"encoding/json"
	"math"
	"strconv"
	"time"

	"github.com/jinhuang712/tokenbit/internal/meter"
)

// Claude Code writes a row when a block of the reply is complete, and with it
// how long a thinking block or the input of a tool call took. The first row of
// a reply so has a start, unless the reply opens with text.

type claudeMillis float64

func (m *claudeMillis) UnmarshalJSON(data []byte) error {
	*m = 0
	if v, err := strconv.ParseFloat(string(data), 64); err == nil && v > 0 && !math.IsInf(v, 0) {
		*m = claudeMillis(v)
	}
	return nil
}

// claudeOpening is the kind of the first block. The content of a row can also
// be plain text, and its body is never kept.
type claudeOpening string

func (c *claudeOpening) UnmarshalJSON(data []byte) error {
	*c = ""
	var blocks []struct {
		Type string `json:"type"`
	}
	if json.Unmarshal(data, &blocks) == nil && len(blocks) > 0 {
		*c = claudeOpening(blocks[0].Type)
	}
	return nil
}

func (r claudeRecord) timeOutput(event *meter.Event, entry claudeMessage) {
	var took claudeMillis
	switch entry.Message.Content {
	case "thinking":
		took = r.Thinking
	case "tool_use":
		took = r.ToolCall
	}
	event.OutputUntil = event.At
	if took > 0 {
		event.OutputFrom = event.At.Add(-time.Duration(float64(took) * float64(time.Millisecond)))
	}
	event.OutputMS = outputMillis(*event)
}

// mergeClaudeOutput runs before the merge moves the time of the event: the
// earliest row alone says when the reply began.
func mergeClaudeOutput(current *meter.Event, next meter.Event) {
	if next.At.Before(current.At) || current.At.Equal(next.At) && current.OutputFrom.IsZero() {
		current.OutputFrom = next.OutputFrom
	}
	if next.OutputUntil.After(current.OutputUntil) {
		current.OutputUntil = next.OutputUntil
	}
	current.OutputMS = outputMillis(*current)
}

func outputMillis(e meter.Event) int64 {
	if e.OutputFrom.IsZero() || !e.OutputUntil.After(e.OutputFrom) {
		return 0
	}
	return e.OutputUntil.Sub(e.OutputFrom).Milliseconds()
}
