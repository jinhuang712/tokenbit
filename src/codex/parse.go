package codex

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"math"
	"path/filepath"
)

const codexMaxLine = 16 << 20

type streamReader struct {
	c           *Cursor
	parentTurns func(string) map[string]bool
	parent      map[string]bool
}

type scannedLine struct {
	data     []byte
	length   int64
	oversize bool
}

// readBoundedLine reads one newline-terminated line while bounding memory for
// giant non-metering tool outputs. On io.EOF, length > 0 indicates a partial tail.
func readBoundedLine(ctx context.Context, r *bufio.Reader) (scannedLine, error) {
	line, err := r.ReadSlice('\n')
	if !errors.Is(err, bufio.ErrBufferFull) {
		return scannedLine{data: line, length: int64(len(line))}, err
	}
	var buf []byte
	for {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return scannedLine{}, ctxErr
		}
		buf = append(buf, line...)
		if !errors.Is(err, bufio.ErrBufferFull) {
			return scannedLine{data: buf, length: int64(len(buf))}, err
		}
		if len(buf) >= codexMaxLine {
			return drainOversizeLine(ctx, r, int64(len(buf)))
		}
		line, err = r.ReadSlice('\n')
	}
}

func drainOversizeLine(ctx context.Context, r *bufio.Reader, total int64) (scannedLine, error) {
	for {
		if err := ctx.Err(); err != nil {
			return scannedLine{}, err
		}
		line, err := r.ReadSlice('\n')
		total += int64(len(line))
		if !errors.Is(err, bufio.ErrBufferFull) {
			return scannedLine{length: total, oversize: err == nil}, err
		}
	}
}

func hasMeteringKeyword(line []byte) bool {
	return bytes.Contains(line, []byte(`"token_count"`)) ||
		bytes.Contains(line, []byte(`"token_usage_record"`)) ||
		bytes.Contains(line, []byte(`"session_meta"`)) ||
		bytes.Contains(line, []byte(`"turn_context"`)) ||
		bytes.Contains(line, []byte(`"task_started"`))
}

func (sr *streamReader) readAll(ctx context.Context, src *bufio.Reader) ([]Event, error) {
	var events []Event
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		line, err := readBoundedLine(ctx, src)
		if errors.Is(err, io.EOF) {
			sr.c.Partial = line.length > 0
			return events, nil
		}
		if err != nil {
			return nil, err
		}
		ev, err := sr.consumeLine(line)
		if err != nil {
			return nil, err
		}
		if ev != nil {
			events = append(events, *ev)
		}
	}
}

func (sr *streamReader) consumeLine(line scannedLine) (*Event, error) {
	sr.c.Line++
	sr.c.Offset += line.length
	if line.oversize {
		sr.c.gap("oversize_line")
		return nil, nil
	}
	return sr.processLine(line.data)
}

func parseRecord(line []byte) (record, bool) {
	var rec record
	return rec, json.Unmarshal(line, &rec) == nil
}

func (sr *streamReader) processLine(line []byte) (*Event, error) {
	if sr.c.Line <= sr.c.InheritedThrough {
		sr.observeInheritedCounter(line)
		return nil, nil
	}
	if !hasMeteringKeyword(line) {
		if bytes.Contains(line, []byte(`"item_completed"`)) {
			sr.c.readMessageTiming(line)
		} else {
			sr.c.readReplyItem(line)
		}
		return nil, nil
	}
	rec, ok := parseRecord(line)
	if !ok {
		sr.c.gap("malformed_record")
		return nil, nil
	}
	switch rec.Type {
	case "session_meta":
		return nil, sr.applySessionMeta(&rec)
	case "turn_context":
		sr.applyTurnContext(&rec)
		return nil, nil
	case "token_usage_record":
		return sr.applyUsageRecord(&rec)
	case "event_msg":
		return sr.applyEventMsg(&rec, line)
	}
	return nil, nil
}

func (sr *streamReader) observeInheritedCounter(line []byte) {
	if !bytes.Contains(line, []byte(`"token_count"`)) {
		return
	}
	var inherited record
	if json.Unmarshal(line, &inherited) != nil || inherited.Type != "event_msg" || inherited.Payload.Type != "token_count" {
		return
	}
	if info := inherited.Payload.Info; info != nil && info.Total != nil && info.Total.valid() {
		sr.c.InheritedCounter = true
		sr.c.Previous = info.Total.value()
		sr.c.High = info.Total.Total
	}
}

func (sr *streamReader) applySessionMeta(rec *record) error {
	c := sr.c
	p := rec.Payload
	if c.Session != "" {
		c.gap("unexpected_session_header")
		return errors.New("ambiguous_session")
	}
	if p.ID == "" {
		return errors.New("missing_session_id")
	}
	c.Session = Hash(p.ID)
	c.AccountScoped = p.AccountScoped
	applySessionLabels(c, p.Cwd, p.Account, p.Provider, p.Version)
	return sr.applyForkHeader(rec)
}

func applySessionLabels(c *Cursor, cwd, account, provider, version string) {
	if cwd != "" {
		c.Project = Hash(filepath.Clean(cwd))
	}
	if account != "" {
		c.Account = Hash(account)
	}
	if modelID.MatchString(provider) {
		c.Provider = provider
	}
	if modelID.MatchString(version) {
		c.Version = version
	}
}

func (sr *streamReader) applyForkHeader(rec *record) error {
	c := sr.c
	p := rec.Payload
	if p.Fork == "" {
		return nil
	}
	switch {
	case p.Boundary != nil && *p.Boundary >= 0 && *p.Boundary < math.MaxInt64:
		// Inherited ordinals are zero-based. Line numbers here start at one.
		c.InheritedThrough = *p.Boundary + 1
		return nil
	case p.Base != nil && p.Base.Thread == p.Fork:
		// History is referenced instead of copied into this file.
		return nil
	}
	c.Parent = Hash(p.Fork)
	if sr.parentTurns == nil {
		return &DeferredFork{Session: c.Session, Parent: c.Parent}
	}
	sr.parent = sr.parentTurns(c.Parent)
	if len(sr.parent) == 0 {
		return ErrParent
	}
	return nil
}

func (sr *streamReader) applyTurnContext(rec *record) {
	c := sr.c
	p := rec.Payload
	if p.Cwd != "" {
		c.Project = Hash(filepath.Clean(p.Cwd))
	}
	c.Turn = Hash(p.Turn)
	c.Model = ""
	c.ModelTurn = ""
	if modelID.MatchString(p.Model) {
		c.Model = p.Model
		if p.Turn != "" {
			c.ModelTurn = c.Turn
		}
	}
}

func (sr *streamReader) inInheritedPrefix() (skip bool, err error) {
	if sr.c.Parent == "" || sr.c.FirstLocalTurn != 0 {
		return false, nil
	}
	if !sr.c.Mirrored {
		return true, ErrParent
	}
	return true, nil
}

func (sr *streamReader) applyUsageRecord(rec *record) (*Event, error) {
	if skip, err := sr.inInheritedPrefix(); skip {
		return nil, err
	}
	c := sr.c
	p := rec.Payload
	if p.Thread != "" && Hash(p.Thread) != c.Session {
		c.gap("other_thread")
		return nil, nil
	}
	if c.Session == "" || p.Response == "" || rec.At.IsZero() || p.Usage == nil || !p.Usage.valid() {
		c.gap("invalid_request")
		return nil, nil
	}
	// The request and the later counter often carry the same usage,
	// even when the two cumulative series track different scopes.
	c.Direct = true
	if c.AwaitingSnapshot {
		c.Unpaired++
	}
	c.AwaitingSnapshot = true
	model, turn := resolveRequestModel(c.Model, p.Model, p.Turn)
	return &Event{
		Project: c.Project, NoCache: !p.Usage.cacheKnown, Line: c.Line, At: rec.At.UTC(),
		Identity: "r:" + Hash(p.Response), Turn: turn, Model: model, Tokens: p.Usage.Tokens,
		BillingAccount: string(p.BillingAccount), OutputMS: c.Reply.close(),
	}, nil
}

func resolveRequestModel(fallback, rawModel, rawTurn string) (model, turn string) {
	if !modelID.MatchString(rawModel) {
		return fallback, ""
	}
	if rawTurn != "" {
		turn = Hash(rawTurn)
	}
	return rawModel, turn
}

func (sr *streamReader) applyEventMsg(rec *record, line []byte) (*Event, error) {
	switch rec.Payload.Type {
	case "item_completed":
		sr.c.readMessageTiming(line)
		return nil, nil
	case "task_started":
		return nil, sr.applyTaskStarted(rec)
	case "token_count":
		return sr.applyTokenCount(rec)
	}
	return nil, nil
}

func (sr *streamReader) applyTaskStarted(rec *record) error {
	c := sr.c
	p := rec.Payload
	if p.Turn == "" {
		return nil
	}
	if rec.At.After(c.LastActivity) {
		c.LastActivity = rec.At.UTC()
	}
	c.Turn = Hash(p.Turn)
	c.Started = append(c.Started, c.Turn)
	if c.Parent == "" || c.FirstLocalTurn != 0 {
		return nil
	}
	if sr.parent == nil {
		sr.parent = sr.parentTurns(c.Parent)
	}
	switch {
	case sr.parent[c.Turn]:
		c.Mirrored = true
	case c.Mirrored || len(sr.parent) > 0:
		c.FirstLocalTurn = len(c.Started)
		c.Mirrored = false
	default:
		return ErrParent
	}
	return nil
}

func (sr *streamReader) applyTokenCount(rec *record) (*Event, error) {
	c := sr.c
	p := rec.Payload
	if skip, err := sr.inInheritedPrefix(); skip {
		if err == nil && p.Info != nil && p.Info.Total != nil && p.Info.Total.valid() {
			// Replayed turns can advance the child's cumulative baseline, but
			// neither their charges nor their limit snapshots belong to it.
			c.InheritedCounter = true
			c.Previous = p.Info.Total.value()
			c.High = c.Previous.Total
		}
		return nil, err
	}
	if c.Session == "" {
		return nil, errors.New("missing_session_header")
	}
	if rec.At.IsZero() {
		c.gap("missing_time")
		return nil, nil
	}
	recordLimits(c, rec)
	if p.Info == nil {
		return nil, nil
	}
	recordContext(c, rec)
	if c.Direct {
		advanceDirectSnapshot(c, p.Info.Total)
		return nil, nil
	}
	if d, ok := c.delta(p.Info.Total.value(), p.Info.Last.value()); ok {
		// A split session can occupy several files. Its mirrored records
		// share a turn, source timestamp, and the same cumulative counters.
		key, _ := json.Marshal([]any{c.Session, c.Turn, rec.At.UTC(), p.Info.Total})
		return &Event{
			Project: c.Project, NoCache: !p.Info.Total.cacheKnown || !p.Info.Last.cacheKnown,
			Line: c.Line, At: rec.At.UTC(), Identity: "c:" + Hash(string(key)), Model: c.Model, Tokens: d,
		}, nil
	}
	return nil, nil
}

func recordLimits(c *Cursor, rec *record) {
	lim := rec.Payload.Limits
	if lim == nil || lim.ID != "codex" || (lim.Primary == nil && lim.Secondary == nil) {
		return
	}
	if c.Limits != nil && rec.At.Before(c.Limits.AsOf) {
		return
	}
	lim.AsOf = rec.At.UTC()
	if !modelID.MatchString(lim.Plan) {
		lim.Plan = ""
	}
	c.Limits = &lim.Limits
	c.Samples = append(c.Samples, lim.Limits)
}

func recordContext(c *Cursor, rec *record) {
	info := rec.Payload.Info
	if info.Window <= 0 || info.Last == nil || !info.Last.valid() {
		return
	}
	if c.Context == nil || rec.At.After(c.Context.At) {
		c.Context = &ContextSample{At: rec.At.UTC(), Capacity: info.Window, LastInput: info.Last.Input}
	}
}

func advanceDirectSnapshot(c *Cursor, total *usageFields) {
	if total == nil {
		return
	}
	if !c.AwaitingSnapshot && (c.Previous == nil || total.Tokens != *c.Previous) {
		c.gap("missing_request")
	}
	c.AwaitingSnapshot = false
	c.Previous = total.value()
}
