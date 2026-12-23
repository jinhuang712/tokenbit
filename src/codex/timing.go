package codex

import (
	"bytes"
	"encoding/json"
	"slices"
	"strconv"
	"time"
)

// MessageTiming carries metering metadata for a completed assistant message.
type MessageTiming struct {
	ID, Turn, Model, Phase string
	At                     time.Time
	Tokens, DurationMS     int64
}

type timingInteger int64

func (n *timingInteger) UnmarshalJSON(data []byte) error {
	*n = 0
	if value, err := strconv.ParseInt(string(data), 10, 64); err == nil {
		*n = timingInteger(value)
	}
	return nil
}

// replyClock follows the reply that is being written, across the items of one
// request. It starts at the recorded start of the first item. A reply that
// opens with a tool call has none, and stays without a duration.
type replyClock struct {
	From, Until int64 `json:",omitempty"` // Unix milliseconds
	Opened      bool  `json:",omitempty"`
}

func (r *replyClock) item(from, until int64) {
	if !r.Opened && from > 0 {
		r.From = from
	}
	r.Opened = true
	r.Until = max(r.Until, until)
}

// close ends the reply when its request is billed.
func (r *replyClock) close() int64 {
	from, until := r.From, r.Until
	*r = replyClock{}
	if from <= 0 || until <= from {
		return 0
	}
	return until - from
}

const replyHeadBytes = 200 // the kind of a record is at its start

// Reasoning and messages report their own start; a tool call only its end.
var replyItems = map[string]bool{
	"reasoning": false, "message": false,
	"function_call": true, "custom_tool_call": true, "local_shell_call": true,
}

// readReplyItem notes when an item of the reply was finished. The results of
// tools are told apart by the head of the line, with their bodies unread.
func (c *Cursor) readReplyItem(line []byte) {
	if c.inherited() || !isReplyItem(line[:min(len(line), replyHeadBytes)]) {
		return
	}
	var rec struct {
		At      time.Time `json:"timestamp"`
		Type    string    `json:"type"`
		Payload struct {
			Type string `json:"type"`
			Role string `json:"role"`
		} `json:"payload"`
	}
	if json.Unmarshal(line, &rec) != nil || rec.Type != "response_item" || rec.At.IsZero() {
		return
	}
	call, output := replyItems[rec.Payload.Type]
	switch {
	case !output:
	case rec.Payload.Type != "message" || rec.Payload.Role == "assistant":
		c.Reply.Opened = c.Reply.Opened || call
		c.Reply.Until = max(c.Reply.Until, rec.At.UnixMilli())
	case rec.Payload.Role == "user":
		c.Reply = replyClock{} // what was being written was never finished
	}
}

func isReplyItem(head []byte) bool {
	if !bytes.Contains(head, []byte(`"response_item"`)) {
		return false
	}
	for kind := range replyItems {
		if bytes.Contains(head, []byte(`"type":"`+kind+`"`)) {
			return true
		}
	}
	return false
}

// inherited reports whether the lines still repeat the thread this one was
// forked from.
func (c *Cursor) inherited() bool {
	return c.Session == "" || c.Parent != "" && c.FirstLocalTurn == 0
}

func (c *Cursor) readMessageTiming(line []byte) {
	if c.inherited() || !bytes.Contains(line, []byte(`"AgentMessage"`)) && !bytes.Contains(line, []byte(`"Reasoning"`)) {
		return
	}
	var rec struct {
		At      time.Time `json:"timestamp"`
		Type    string    `json:"type"`
		Payload struct {
			Type      string        `json:"type"`
			Thread    string        `json:"thread_id"`
			Turn      string        `json:"turn_id"`
			Started   timingInteger `json:"started_at_ms"`
			Completed timingInteger `json:"completed_at_ms"`
			Tokens    timingInteger `json:"content_token_count"`
			Item      struct {
				Type  string          `json:"type"`
				ID    string          `json:"id"`
				Phase json.RawMessage `json:"phase"`
			} `json:"item"`
		} `json:"payload"`
	}
	if err := json.Unmarshal(line, &rec); err != nil {
		return
	}
	p := rec.Payload
	if rec.Type != "event_msg" || p.Type != "item_completed" || p.Thread != "" && Hash(p.Thread) != c.Session {
		return
	}
	if p.Item.Type == "AgentMessage" || p.Item.Type == "Reasoning" {
		c.Reply.item(int64(p.Started), int64(p.Completed))
	}
	if p.Item.Type != "AgentMessage" || rec.At.IsZero() || p.Item.ID == "" || p.Turn == "" {
		return
	}
	turn := Hash(p.Turn)
	if c.FirstLocalTurn > 1 && slices.Contains(c.Started[:c.FirstLocalTurn-1], turn) {
		return
	}

	var phase string
	_ = json.Unmarshal(p.Item.Phase, &phase)
	switch phase {
	case "commentary", "final_answer":
	default:
		phase = "other"
	}
	timing := MessageTiming{ID: Hash(p.Item.ID), Turn: turn, Phase: phase, At: rec.At.UTC()}
	if c.ModelTurn == turn {
		timing.Model = c.Model
	}
	if p.Tokens > 0 && p.Started > 0 && p.Completed > p.Started {
		timing.Tokens = int64(p.Tokens)
		timing.DurationMS = int64(p.Completed - p.Started)
	}
	c.Messages = append(c.Messages, timing)
}
