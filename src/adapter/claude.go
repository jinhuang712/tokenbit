package adapter

import (
	"bufio"
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"io"
	"math"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/jinhuang712/tokenbit/src/codex"
	"github.com/jinhuang712/tokenbit/src/meter"
)

type claudeRecord struct {
	claudeMessage
	Session    string          `json:"sessionId"`
	IsAPIError json.RawMessage `json:"isApiErrorMessage"`
	Quota      json.RawMessage `json:"quotaLimits"`
	CWD        string          `json:"cwd"`
	Version    string          `json:"version"`
	Data       *struct {
		Message claudeMessage `json:"message"`
	} `json:"data"`

	Thinking claudeMillis `json:"thinkingDurationMs"`
	ToolCall claudeMillis `json:"toolInputStreamMs"`
}

type claudeMessage struct {
	Type    string    `json:"type"`
	At      time.Time `json:"timestamp"`
	UUID    string    `json:"uuid"`
	Request string    `json:"requestId"`
	Cost    *float64  `json:"costUSD"`
	Message *struct {
		ID    string       `json:"id"`
		Role  string       `json:"role"`
		Model string       `json:"model"`
		Usage *claudeUsage `json:"usage"`

		Content claudeOpening `json:"content"`
	} `json:"message"`
}

type claudeUsage struct {
	Input         *int64 `json:"input_tokens"`
	Output        *int64 `json:"output_tokens"`
	Cached        *int64 `json:"cache_read_input_tokens"`
	Written       *int64 `json:"cache_creation_input_tokens"`
	CacheCreation *struct {
		FiveMinutes *int64 `json:"ephemeral_5m_input_tokens"`
		Hour        *int64 `json:"ephemeral_1h_input_tokens"`
	} `json:"cache_creation"`

	BillingAccount codex.AccountDigest `json:"billing_account_id"`
}

// Claude reads complete lines from a Claude Code transcript positioned at offset.
func Claude(ctx context.Context, r io.Reader, offset, line int64) (meter.Batch, error) {
	batch, _, err := ClaudeWithRoute(ctx, r, offset, line, ClaudeState{})
	return batch, err
}

// ClaudeWithRoute goes on from the state that an earlier read left, or from the
// route that the transcript starts with, and answers with the new state.
func ClaudeWithRoute(ctx context.Context, r io.Reader, offset, line int64, state ClaudeState) (meter.Batch, ClaudeState, error) {
	state.Route = cmp.Or(state.Route, ClaudeLogin)
	c := claudeReader{batch: meter.Batch{Offset: offset, Line: line}, state: state, indices: map[string]int{}}
	err := readChatLines(ctx, r, &c.batch, c.read)
	for _, reason := range c.reasons {
		if reason != "" {
			c.batch.Gap(reason)
		}
	}
	return c.batch, c.state, err
}

type claudeReader struct {
	batch   meter.Batch
	state   ClaudeState
	indices map[string]int // of the events, by their ID
	reasons []string       // why an event has no usage
}

func (c *claudeReader) read(row []byte) {
	if c.state.follow(row) {
		return
	}
	var record claudeRecord
	if err := json.Unmarshal(row, &record); err != nil {
		c.batch.Gap("malformed_record")
		return
	}
	record.readRejection(&c.batch, c.state.Route)
	event, reason := record.event(c.batch.Line, c.state.Route)
	if event.ID != "" {
		c.state.Answer()
		c.add(event, reason)
	} else if reason != "" {
		c.batch.Gap(reason)
	}
}

func (c *claudeReader) add(event meter.Event, reason string) {
	index, exists := c.indices[event.ID]
	if !exists {
		c.indices[event.ID] = len(c.batch.Events)
		c.batch.Events = append(c.batch.Events, event)
		c.reasons = append(c.reasons, reason)
		return
	}
	MergeClaude(&c.batch.Events[index], event)
	if !c.batch.Events[index].NoUsage {
		c.reasons[index] = ""
	}
}

func (r claudeRecord) event(line int64, route ClaudeRoute) (meter.Event, string) {
	entry := r.selectEntry()
	if !isAssistantEntry(entry) {
		return meter.Event{}, ""
	}
	if entry.At.IsZero() {
		return meter.Event{}, "missing_timestamp"
	}
	if !validJSONTime(entry.At.UTC()) {
		return meter.Event{}, "invalid_timestamp"
	}
	id := claudeEventID(entry)
	if id == "" {
		return meter.Event{}, "missing_request_id"
	}
	event := r.baseEvent(entry, id, line)
	event.Provider, event.Connection = route.Provider, route.Connection
	return populateClaudeUsage(event, entry)
}

func (r claudeRecord) selectEntry() claudeMessage {
	if r.Type == "progress" && r.Data != nil {
		return r.Data.Message
	}
	return r.claudeMessage
}

func isAssistantEntry(entry claudeMessage) bool {
	msg := entry.Message
	if msg == nil || msg.Model == "<synthetic>" {
		return false
	}
	if entry.Type == "assistant" {
		return true
	}
	return entry.Type == "" && (msg.Role == "assistant" || (msg.ID != "" && msg.Usage != nil))
}

func claudeEventID(entry claudeMessage) string {
	switch {
	case entry.Message.ID != "":
		return "claude:" + meter.Hash(entry.Message.ID)
	case entry.Request != "":
		return "claude:request:" + meter.Hash(entry.Request)
	case entry.UUID != "":
		return "claude:row:" + meter.Hash(entry.UUID)
	default:
		return ""
	}
}

func (r claudeRecord) baseEvent(entry claudeMessage, id string, line int64) meter.Event {
	at := entry.At.UTC()
	event := meter.Event{
		ID: id, Session: meter.Hash(r.Session), At: at, Line: line,
		Client: "claude", Project: "unknown",
		Model: chatLabel(entry.Message.Model), Basis: "request", Version: chatLabel(r.Version),
	}
	if filepath.IsAbs(r.CWD) {
		event.Project = meter.Hash(filepath.Clean(r.CWD))
	}
	if entry.UUID != "" {
		event.MirrorIDs = append(event.MirrorIDs, meter.Hash(entry.UUID))
	}
	if r.UUID != "" && entry.UUID != r.UUID {
		event.MirrorIDs = append(event.MirrorIDs, meter.Hash(r.UUID))
	}
	if entry.Message.Usage != nil {
		event.Account = string(entry.Message.Usage.BillingAccount)
	}
	r.timeOutput(&event, entry)
	return event
}

func populateClaudeUsage(event meter.Event, entry claudeMessage) (meter.Event, string) {
	msg := entry.Message
	switch {
	case msg.ID == "" && entry.Request == "":
		event.NoUsage = true
		return event, "missing_request_id"
	case msg.Usage == nil || msg.Usage.Input == nil || msg.Usage.Output == nil:
		event.NoUsage = true
		return event, "missing_usage"
	}
	tokens, hour, noCache, valid := msg.Usage.tokens()
	if !valid {
		event.NoUsage = true
		return event, "invalid_usage"
	}
	event.Tokens = tokens
	event.Revised = event.At
	event.WriteHour = hour
	event.NoCache = noCache
	if validCost(entry.Cost) {
		event.ReportedUSD = entry.Cost
	}
	return event, ""
}

func validJSONTime(t time.Time) bool {
	y := t.Year()
	return y >= 0 && y <= 9999
}

func validCost(cost *float64) bool {
	return cost != nil && !math.IsNaN(*cost) && !math.IsInf(*cost, 0) && *cost >= 0
}

func (u claudeUsage) tokens() (codex.Tokens, int64, bool, bool) {
	written, hour := count(u.Written), int64(0)
	writeKnown := u.Written != nil
	if u.CacheCreation != nil {
		breakdown := u.CacheCreation
		hour = count(breakdown.Hour)
		sum, valid := tokenSum(count(breakdown.FiveMinutes), hour)
		if !valid || (writeKnown && sum > written) {
			return codex.Tokens{}, 0, false, false
		}
		if !writeKnown {
			written = sum
			writeKnown = breakdown.FiveMinutes != nil && breakdown.Hour != nil
		}
	}
	cached := count(u.Cached)
	input, valid := tokenSum(*u.Input, cached, written)
	if !valid {
		return codex.Tokens{}, 0, false, false
	}
	total, valid := tokenSum(input, *u.Output)
	return codex.Tokens{Input: input, Cached: cached, Written: written, Output: *u.Output, Total: total},
		hour, u.Cached == nil || !writeKnown, valid
}

// MergeClaude reconciles streaming rows within a read and across checkpoints.
func MergeClaude(current *meter.Event, next meter.Event) {
	mergeClaudeAccount(current, next)
	mergeClaudeRoute(current, next)
	mergeClaudeOutput(current, next)
	mergeClaudeMetadata(current, next)
	if claudeUsageSupersedes(*current, next) {
		current.Tokens = next.Tokens
		current.Revised = next.Revised
		current.NoUsage, current.NoCache = next.NoUsage, next.NoCache
		current.WriteHour = next.WriteHour
		if next.ReportedUSD != nil {
			current.ReportedUSD = next.ReportedUSD
		}
	}
}

func mergeClaudeAccount(current *meter.Event, next meter.Event) {
	switch {
	case current.AccountConflict || next.AccountConflict,
		current.Account != "" && next.Account != "" && current.Account != next.Account:
		current.Account, current.AccountConflict = "", true
	case current.Account == "":
		current.Account = next.Account
	}
}

func mergeClaudeMetadata(current *meter.Event, next meter.Event) {
	for _, id := range next.MirrorIDs {
		if !slices.Contains(current.MirrorIDs, id) {
			current.MirrorIDs = append(current.MirrorIDs, id)
		}
	}
	// One response can span several transcript rows. Its first observed row
	// supplies the timestamp, and later complete rows can supply usage.
	if next.At.Before(current.At) {
		current.At, current.Line = next.At, next.Line
		if next.Session != "" {
			current.Session = next.Session
		}
	}
	if current.Project == "" || current.Project == "unknown" {
		current.Project = next.Project
	}
	if current.Model == "" || current.Model == "unknown" {
		current.Model = next.Model
	}
	if current.Version == "" {
		current.Version = next.Version
	}
}

func claudeUsageSupersedes(current, next meter.Event) bool {
	if next.NoUsage {
		return false
	}
	if current.NoUsage || current.NoCache && !next.NoCache {
		return true
	}
	return current.NoCache == next.NoCache && !next.Revised.Before(current.Revised)
}

// Both harnesses can embed tool and message bodies in JSONL rows. A row
// beyond the metadata reader's budget is skipped once its newline arrives.
const chatMaxLine = 16 << 20

func readChatLines(ctx context.Context, src io.Reader, batch *meter.Batch, consume func([]byte)) error {
	r := bufio.NewReaderSize(src, 64<<10)
	var size int64
	var buffered []byte
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		fragment, err := r.ReadSlice('\n')
		size += int64(len(fragment))
		switch err {
		case bufio.ErrBufferFull:
			if size <= chatMaxLine {
				buffered = append(buffered, fragment...)
			} else {
				buffered = nil
			}
			continue
		case io.EOF:
			batch.Partial = size != 0
			return nil
		case nil:
		default:
			return err
		}

		batch.Offset += size
		batch.Line++
		if size > chatMaxLine {
			batch.Gap("oversized_record")
		} else {
			row := fragment
			if len(buffered) != 0 {
				buffered = append(buffered, fragment...)
				row = buffered
			}
			if row = bytes.TrimSpace(row); len(row) != 0 {
				consume(row)
			}
		}
		size = 0
		buffered = buffered[:0]
	}
}

func chatLabel(value string) string {
	if strings.Contains(value, "/") || strings.HasPrefix(value, "sk-") || strings.HasPrefix(value, "AIza") {
		return ""
	}
	return meter.Label(value)
}

func count(value *int64) int64 {
	if value == nil {
		return 0
	}
	return *value
}

func tokenSum(counts ...int64) (int64, bool) {
	var total int64
	for _, n := range counts {
		if n < 0 || n > math.MaxInt64-total {
			return 0, false
		}
		total += n
	}
	return total, true
}

// Index only the structured envelope. Free-form messages can quote limit
// errors from other tools, and overageResetsAt is a different budget. Only the
// login has the quota of a subscription, whatever another endpoint answers.
func (r claudeRecord) readRejection(batch *meter.Batch, route ClaudeRoute) {
	if route.Connection != ClaudeLogin.Connection || len(r.Quota) == 0 || r.Type != "assistant" || !bytes.Equal(r.IsAPIError, []byte("true")) || r.Message == nil || r.Message.Model != "<synthetic>" || r.Session == "" || r.At.IsZero() {
		return
	}
	var q struct {
		Status string `json:"status"`
		Period string `json:"rateLimitType"`
		Reset  int64  `json:"resetsAt"`
	}
	if json.Unmarshal(r.Quota, &q) != nil || q.Status != "rejected" {
		return
	}
	var duration time.Duration
	switch q.Period {
	case "five_hour":
		duration = 5 * time.Hour
	case "seven_day", "seven_day_overage_included":
		duration = 7 * 24 * time.Hour
	default:
		return
	}
	reset := time.Unix(q.Reset, 0).UTC()
	if !reset.After(r.At) || reset.Sub(r.At) > duration+time.Minute {
		return
	}
	batch.Rejections = append(batch.Rejections, meter.LimitRejection{
		Client: "claude", Origin: "claude_log", Account: meter.Unknown,
		Session: meter.Hash(r.Session), Period: q.Period, AsOf: r.At.UTC(), Reset: reset,
	})
}
