package adapter

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"path/filepath"
	"strings"
	"time"

	"github.com/jinhuang712/tokenbit/internal/codex"
	"github.com/jinhuang712/tokenbit/internal/meter"
)

type geminiMetadata struct {
	Session string          `json:"sessionId"`
	Project string          `json:"projectHash"`
	Updated time.Time       `json:"lastUpdated"`
	History []geminiMessage `json:"messages"`
}

type geminiMessage struct {
	ID     string       `json:"id"`
	Type   string       `json:"type"`
	At     time.Time    `json:"timestamp"`
	Model  string       `json:"model"`
	Tokens *geminiUsage `json:"tokens"`
}

type geminiUsage struct {
	Input   *int64 `json:"input"`
	Output  *int64 `json:"output"`
	Cached  *int64 `json:"cached"`
	Thought *int64 `json:"thoughts"`
	Tool    *int64 `json:"tool"`
	Total   *int64 `json:"total"`
}

const maxGeminiSnapshotBytes = 32 << 20

type geminiCollector struct {
	batch    meter.Batch
	metadata geminiMetadata
	indices  map[string]int
	reasons  []string
}

func (g *geminiCollector) addMessage(message geminiMessage, line int64) {
	if message.Type != "gemini" {
		return
	}
	event, reason := message.event(line)
	if event.ID == "" {
		if reason != "" {
			g.batch.Gap(reason)
		}
		return
	}
	if index, exists := g.indices[event.ID]; exists {
		g.mergeExisting(index, event, reason)
		return
	}
	g.indices[event.ID] = len(g.batch.Events)
	g.batch.Events = append(g.batch.Events, event)
	g.reasons = append(g.reasons, reason)
}

func (g *geminiCollector) mergeExisting(index int, event meter.Event, reason string) {
	previous := g.batch.Events[index]
	if !previous.NoUsage && event.NoUsage {
		return
	}
	if event.Model == "" {
		event.Model = previous.Model
	}
	g.batch.Events[index] = event
	g.reasons[index] = reason
}

func (g *geminiCollector) applyMetadata(meta *geminiMetadata, line int64) {
	if meta == nil {
		return
	}
	if meta.Session != "" {
		g.metadata.Session = meta.Session
	}
	if meta.Project != "" {
		g.metadata.Project = meta.Project
	}
	if meta.Updated.After(g.metadata.Updated) {
		g.metadata.Updated = meta.Updated
	}
	for _, message := range meta.History {
		g.addMessage(message, line)
	}
}

func (g *geminiCollector) readJSONL(ctx context.Context, r io.Reader) error {
	return readChatLines(ctx, r, &g.batch, func(row []byte) {
		var record struct {
			geminiMetadata
			geminiMessage
			Set *geminiMetadata `json:"$set"`
		}
		if err := json.Unmarshal(row, &record); err != nil {
			g.batch.Gap("malformed_record")
			return
		}
		g.applyMetadata(&record.geminiMetadata, g.batch.Line)
		g.applyMetadata(record.Set, g.batch.Line)
		// Rewinds and content patches change the visible conversation.
		// They do not retract requests already reported by the log.
		g.addMessage(record.geminiMessage, g.batch.Line)
	})
}

func (g *geminiCollector) readSnapshot(ctx context.Context, r io.Reader) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	partial, err := decodeGeminiSnapshot(r, &g.metadata)
	if err != nil {
		return err
	}
	if partial {
		g.batch.Partial = true
		return nil
	}
	for index, message := range g.metadata.History {
		if err := ctx.Err(); err != nil {
			return err
		}
		g.addMessage(message, int64(index)+1)
	}
	return nil
}

func decodeGeminiSnapshot(r io.Reader, metadata *geminiMetadata) (partial bool, err error) {
	limited := &io.LimitedReader{R: r, N: maxGeminiSnapshotBytes + 1}
	decoder := json.NewDecoder(limited)
	if err := decoder.Decode(metadata); err != nil {
		if limited.N > 0 && (errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF)) {
			return true, nil
		}
		return false, errors.New("invalid_gemini_snapshot")
	}
	if _, err := decoder.Token(); !errors.Is(err, io.EOF) || metadata.History == nil || limited.N == 0 {
		return false, errors.New("invalid_gemini_snapshot")
	}
	return false, nil
}

func (g *geminiCollector) finalize(name string) meter.Batch {
	session := meter.Hash(g.metadata.Session)
	if session == "" {
		session = meter.Hash(strings.TrimSuffix(filepath.Base(name), filepath.Ext(name)))
	}
	project := geminiProjectHash(g.metadata.Project)
	revised := g.metadata.Updated
	if !revised.IsZero() {
		revised = revised.UTC()
		if !validJSONTime(revised) {
			revised = time.Time{}
		}
	}
	for i := range g.batch.Events {
		if g.reasons[i] != "" {
			g.batch.Gap(g.reasons[i])
		}
		g.batch.Events[i].Session = session
		g.batch.Events[i].Project = project
		g.batch.Events[i].Revised = revised
	}
	return g.batch
}

// Gemini stores a SHA-256 digest of the project root. Meter stores its
// first 12 bytes, matching the other adapters for the same root.
func geminiProjectHash(raw string) string {
	if len(raw) == 64 {
		if digest, err := hex.DecodeString(raw); err == nil {
			return hex.EncodeToString(digest[:12])
		}
	}
	return "unknown"
}

// Gemini reads a complete Gemini CLI session. Legacy JSON is a snapshot;
// JSONL contains append-only message revisions and conversation controls.
func Gemini(ctx context.Context, r io.Reader, name string) (meter.Batch, error) {
	c := geminiCollector{indices: make(map[string]int)}
	var err error
	if strings.EqualFold(filepath.Ext(name), ".jsonl") {
		err = c.readJSONL(ctx, r)
	} else {
		err = c.readSnapshot(ctx, r)
	}
	if err != nil {
		return c.batch, err
	}
	return c.finalize(name), nil
}

func (m geminiMessage) event(line int64) (meter.Event, string) {
	if m.ID == "" {
		return meter.Event{}, "missing_request_id"
	}
	if m.At.IsZero() {
		return meter.Event{}, "missing_timestamp"
	}
	at := m.At.UTC()
	if !validJSONTime(at) {
		return meter.Event{}, "invalid_timestamp"
	}
	event := meter.Event{
		ID: "gemini:" + meter.Hash(m.ID), At: at, Line: line,
		Client: "gemini", Provider: "google", Model: chatLabel(m.Model), Basis: "request",
	}
	u := m.Tokens
	if u == nil || u.Input == nil || u.Output == nil {
		event.NoUsage = true
		return event, "missing_usage"
	}

	input, validInput := tokenSum(*u.Input, count(u.Tool))
	output, validOutput := tokenSum(*u.Output, count(u.Thought))
	total, validTotal := tokenSum(input, output)
	cached := count(u.Cached)
	if !validInput || !validOutput || !validTotal || count(u.Total) < 0 || cached < 0 || cached > *u.Input {
		event.NoUsage = true
		return event, "invalid_usage"
	}
	event.Tokens = codex.Tokens{
		Input: input, Cached: cached, Output: output, Reasoning: count(u.Thought), Total: total,
	}
	event.NoCache = u.Cached == nil
	if reported := count(u.Total); reported != 0 && reported != total {
		return event, "token_total_mismatch"
	}
	return event, ""
}
