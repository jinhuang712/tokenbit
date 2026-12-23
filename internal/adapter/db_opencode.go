package adapter

import (
	"context"
	"database/sql"
	"encoding/json"
	"math"
	"path/filepath"
	"strings"
	"time"

	"github.com/jinhuang712/tokenbit/internal/codex"
	"github.com/jinhuang712/tokenbit/internal/meter"
)

type openCodeUsage struct {
	Model, Connection, Response string
	Clock                       [3]json.RawMessage
	Input, Output, Reasoning    *int64
	Cached, Written             *int64
	Cost                        *float64
	Native                      []struct{ Session, Message string }
}

type openCodeSchema struct {
	name, sessions, where, model, connection, native string
	cols                                             map[string]bool
	cutoffs                                          map[string]sql.NullInt64
}

type openCodeRow struct {
	id, session, project string
	created, updated     sql.NullInt64
	seq                  sql.NullInt64
	usage                openCodeUsage
}

const maxOpenCodeTimestamp = 253402300799999

// Multi-path extraction preserves the original JSON types, including
// booleans. A bad clock must not invalidate otherwise measured tokens.
func openCodeMillis(raw json.RawMessage) int64 {
	var ms int64
	if json.Unmarshal(raw, &ms) != nil || ms < 1 || ms > maxOpenCodeTimestamp {
		return 0
	}
	return ms
}

func openCodeDatabase(ctx context.Context, db *sql.DB) (meter.Batch, error) {
	var batch meter.Batch
	schemas, err := inspectOpenCodeSchemas(ctx, db, &batch)
	if err != nil {
		return batch, err
	}
	cutoffs, err := loadOpenCodeForkCutoffs(ctx, db, &batch, schemas)
	if err != nil {
		return batch, err
	}
	for _, s := range schemas {
		s.cutoffs = cutoffs
		if err := readOpenCodeTable(ctx, db, &batch, s); err != nil {
			return batch, err
		}
	}
	return batch, nil
}

func loadOpenCodeForkCutoffs(ctx context.Context, db *sql.DB, batch *meter.Batch, schemas []openCodeSchema) (map[string]sql.NullInt64, error) {
	for _, s := range schemas {
		if s.name != "session_message" {
			continue
		}
		sessionCols, err := dbColumns(ctx, db, s.sessions)
		if err != nil {
			return nil, err
		}
		return openCodeForkCutoffs(ctx, db, batch, sessionCols, s.cols["seq"])
	}
	return nil, nil
}

func inspectOpenCodeSchemas(ctx context.Context, db *sql.DB, batch *meter.Batch) ([]openCodeSchema, error) {
	v2, err := dbColumns(ctx, db, "session_message")
	if err != nil {
		return nil, err
	}
	v1, err := dbColumns(ctx, db, "message")
	if err != nil {
		return nil, err
	}
	hasV2 := dbHasCols(v2, "id", "session_id", "type", "data")
	hasV1 := dbHasCols(v1, "id", "session_id", "data")
	// An unrecognized newer table may contain requests already in the old
	// table. Reject that snapshot instead of guessing which records to count.
	if (!hasV2 && !hasV1) || (len(v2) != 0 && !hasV2) || (len(v1) != 0 && !hasV1) {
		return nil, errDBSchema
	}
	batch.OpenCodeLoginStore = detectOpenCodeLoginStore(ctx, db)
	var schemas []openCodeSchema
	if hasV2 {
		schemas = append(schemas, openCodeV2Schema(v2))
	}
	if hasV1 {
		schemas = append(schemas, openCodeV1Schema(v1, hasV2))
	}
	return schemas, nil
}

// Only inspect the schema during local discovery. An explicit grant is
// required to read the selected connection.
func detectOpenCodeLoginStore(ctx context.Context, db *sql.DB) string {
	if cols, err := dbColumns(ctx, db, "credential"); err == nil && dbHasCols(cols, "integration_id", "active", "value") {
		return "database"
	}
	return "file"
}

func openCodeV2Schema(cols map[string]bool) openCodeSchema {
	return openCodeSchema{
		name:       "session_message",
		sessions:   "session_v2",
		where:      " WHERE m.type = 'assistant'",
		model:      "'$.model.id'",
		connection: "'$.model.providerID'",
		native: `CASE WHEN json_extract(payload,'$.model.providerID') = 'claude-agent' THEN
			(SELECT json_group_array(json_object('Session', json_extract(value,'$.native.sessionID'),
				'Message', json_extract(value,'$.native.messageID')))
			 FROM json_each(payload,'$.content') WHERE type='object' AND json_type(value,'$.native.sessionID')='text')
			ELSE '[]' END`,
		cols: cols,
	}
}

func openCodeV1Schema(cols map[string]bool, deduplicateV2 bool) openCodeSchema {
	expr := "CASE WHEN json_valid(m.data) THEN m.data ELSE '{}' END"
	where := " WHERE json_extract(" + expr + ", '$.role') = 'assistant'"
	if deduplicateV2 {
		where += " AND NOT EXISTS (SELECT 1 FROM session_message n WHERE n.id=m.id)"
	}
	return openCodeSchema{
		name:       "message",
		sessions:   "session",
		where:      where,
		model:      "'$.modelID'",
		connection: "'$.providerID'",
		native:     "'[]'",
		cols:       cols,
	}
}

func readOpenCodeTable(ctx context.Context, db *sql.DB, batch *meter.Batch, s openCodeSchema) error {
	sessionCols, err := dbColumns(ctx, db, s.sessions)
	if err != nil {
		return err
	}
	query := buildOpenCodeQuery(s, sessionCols)
	return readOpenCodeRows(ctx, db, batch, query, s)
}

func buildOpenCodeQuery(s openCodeSchema, sessionCols map[string]bool) string {
	projects, join := "''", ""
	if dbHasCols(sessionCols, "directory", "id") {
		projects = "COALESCE(s.directory, '')"
		join = " LEFT JOIN " + s.sessions + " s ON s.id=m.session_id"
	}
	column := func(name string) string {
		if s.cols[name] {
			return "m." + name
		}
		return "NULL"
	}
	seq := "NULL"
	if s.name == "session_message" && s.cols["seq"] {
		seq = "CASE WHEN typeof(m.seq)='integer' AND m.seq>=0 THEN m.seq END"
	}
	expr := "CASE WHEN json_valid(m.data) THEN m.data ELSE '{}' END"
	return `WITH assistant AS (SELECT m.id, m.session_id, ` + column("time_created") + " AS created, " +
		column("time_updated") + " AS updated, " + seq + " AS seq, " +
		projects + " AS project, " + expr + " AS payload FROM " + s.name + " m" + join + s.where + `)
		SELECT id, session_id, created, updated, seq, project, json_object(
			'Model', json_extract(payload,` + s.model + `), 'Connection', json_extract(payload,` + s.connection + `),
			'Response', json_extract(payload,'$.providerState.responseId'),
			'Clock', json_extract(payload,'$.time.created','$.time.firstToken','$.time.completed'),
			'Input', json_extract(payload,'$.tokens.input'), 'Output', json_extract(payload,'$.tokens.output'),
			'Reasoning', json_extract(payload,'$.tokens.reasoning'), 'Cached', json_extract(payload,'$.tokens.cache.read'),
			'Written', json_extract(payload,'$.tokens.cache.write'), 'Cost', json_extract(payload,'$.cost'),
			'Native', json(` + s.native + `)) FROM assistant`
}

func openCodeForkCutoffs(ctx context.Context, db *sql.DB, batch *meter.Batch, cols map[string]bool, hasSeq bool) (map[string]sql.NullInt64, error) {
	if !cols["id"] || (!cols["fork_session_id"] && !cols["fork_boundary"]) {
		return nil, nil
	}
	rows, err := db.QueryContext(ctx, buildOpenCodeForkQuery(cols, hasSeq))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	cutoffs := make(map[string]sql.NullInt64)
	for rows.Next() {
		var session string
		var cutoff sql.NullInt64
		if err := rows.Scan(&session, &cutoff); err != nil {
			return nil, err
		}
		cutoffs[session] = cutoff
		if !cutoff.Valid {
			batch.Gap("opencode_fork_boundary_unknown")
		}
	}
	return cutoffs, rows.Err()
}

func buildOpenCodeForkQuery(cols map[string]bool, hasSeq bool) string {
	parent, boundary := "NULL", "NULL"
	if cols["fork_session_id"] {
		parent = "NULLIF(fork_session_id,'')"
	}
	if cols["fork_boundary"] {
		boundary = "NULLIF(fork_boundary,'')"
	}
	if !hasSeq || !cols["fork_session_id"] || !cols["fork_boundary"] {
		return `SELECT id, NULL FROM session_v2 WHERE ` + parent + ` IS NOT NULL OR ` + boundary + ` IS NOT NULL`
	}
	return `WITH forks AS (
		SELECT id, fork_session_id AS parent, CASE WHEN json_valid(fork_boundary) THEN fork_boundary END AS boundary
		FROM session_v2 WHERE ` + parent + ` IS NOT NULL OR ` + boundary + ` IS NOT NULL
	)
	SELECT f.id, CASE json_extract(f.boundary,'$.type')
		WHEN 'through' THEN p.seq
		WHEN 'before' THEN CASE WHEN p.seq IS NOT NULL AND NOT EXISTS (
			SELECT 1 FROM session_message WHERE session_id=f.parent AND (typeof(seq)!='integer' OR seq<0)
		) THEN COALESCE((SELECT max(seq) FROM session_message WHERE session_id=f.parent AND seq<p.seq), -1) END
	END
	FROM forks f LEFT JOIN session_message p ON p.session_id=f.parent AND p.id=json_extract(f.boundary,'$.messageID')
		AND typeof(p.seq)='integer' AND p.seq>=0`
}

func readOpenCodeRows(ctx context.Context, db *sql.DB, batch *meter.Batch, query string, s openCodeSchema) error {
	rows, err := db.QueryContext(ctx, query)
	if err != nil {
		return err
	}
	defer rows.Close()
	var links []openCodeLink
	for rows.Next() {
		link, err := scanOpenCodeRow(rows, batch, s)
		if err != nil {
			return err
		}
		if link != nil {
			links = append(links, *link)
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if err := rows.Close(); err != nil {
		return err
	}
	return attachOpenCodeMirrors(ctx, db, batch, links)
}

func parseOpenCodeUsage(raw []byte) (openCodeUsage, bool) {
	var usage openCodeUsage
	return usage, json.Unmarshal(raw, &usage) == nil
}

func scanOpenCodeRow(rows *sql.Rows, batch *meter.Batch, s openCodeSchema) (*openCodeLink, error) {
	var row openCodeRow
	var raw []byte
	if err := rows.Scan(&row.id, &row.session, &row.created, &row.updated, &row.seq, &row.project, &raw); err != nil {
		return nil, err
	}
	if skipOpenCodeFork(batch, s.cutoffs, row.session, row.seq) {
		return nil, nil
	}
	usage, ok := parseOpenCodeUsage(raw)
	if !ok || row.id == "" || row.session == "" {
		batch.Gap("opencode_invalid_message")
		return nil, nil
	}
	row.usage = usage
	event, valid := buildOpenCodeEvent(batch, row)
	if !valid {
		return nil, nil
	}
	var link *openCodeLink
	if s.name == "session_message" && event.Connection == "claude-agent" {
		if applyInlineOpenCodeMirrors(&event, row.usage.Native) {
			link = &openCodeLink{index: len(batch.Events), session: row.session, entry: row.id}
		} else {
			batch.Gap("opencode_claude_link_conflict")
		}
	}
	batch.Events = append(batch.Events, event)
	return link, nil
}

func skipOpenCodeFork(batch *meter.Batch, cutoffs map[string]sql.NullInt64, session string, seq sql.NullInt64) bool {
	cutoff, fork := cutoffs[session]
	if !fork {
		return false
	}
	// Forks can copy parent messages under new IDs. Only rows whose
	// sequence places them beyond the copied range are independent.
	switch {
	case !cutoff.Valid:
		batch.Gap("opencode_fork_row_unresolved")
		return true
	case !seq.Valid:
		batch.Gap("opencode_fork_sequence_unknown")
		return true
	default:
		return seq.Int64 <= cutoff.Int64
	}
}

func buildOpenCodeEvent(batch *meter.Batch, row openCodeRow) (meter.Event, bool) {
	clock := [3]int64{
		openCodeMillis(row.usage.Clock[0]),
		openCodeMillis(row.usage.Clock[1]),
		openCodeMillis(row.usage.Clock[2]),
	}
	at := clock[0]
	if at == 0 {
		at = row.created.Int64
	}
	if at <= 0 || at > maxOpenCodeTimestamp {
		batch.Gap("opencode_missing_timestamp")
		return meter.Event{}, false
	}
	event := meter.Event{
		ID: "opencode:" + meter.Hash(row.id), Session: meter.Hash(row.session), Client: "opencode",
		At: time.UnixMilli(at).UTC(), Basis: "opencode_message", Model: meter.Label(row.usage.Model),
		Connection: meter.Label(row.usage.Connection), Line: row.seq.Int64, Project: "unknown",
	}
	if validCost(row.usage.Cost) {
		event.ReportedUSD = row.usage.Cost
	}
	if filepath.IsAbs(row.project) {
		event.Project = meter.Hash(filepath.Clean(row.project))
	}
	if revision := max(row.updated.Int64, clock[2]); revision > 0 && revision <= maxOpenCodeTimestamp {
		event.Revised = time.UnixMilli(revision).UTC()
	}
	assignOpenCodeProvider(&event, row.usage.Response)
	populateOpenCodeTokens(batch, &event, row.usage, clock)
	return event, true
}

func assignOpenCodeProvider(event *meter.Event, responseID string) {
	switch event.Connection {
	case "anthropic", "google", "openai", "deepseek", "mistral", "xai", "amazon-bedrock", "google-vertex", "openrouter", "github-copilot":
		event.Provider = event.Connection
	case "claude-agent":
		event.Provider = "anthropic"
	}
	if event.Provider == "anthropic" && event.Connection != "claude-agent" &&
		strings.HasPrefix(responseID, "msg_") && meter.Label(responseID) != "" {
		event.ID = "claude:" + meter.Hash(responseID)
	}
}

func populateOpenCodeTokens(batch *meter.Batch, event *meter.Event, usage openCodeUsage, clock [3]int64) {
	event.NoCache = usage.Cached == nil || usage.Written == nil
	tokens, valid := dbTokens(tokenValue(usage.Input), tokenValue(usage.Cached), tokenValue(usage.Written),
		tokenValue(usage.Output), tokenValue(usage.Reasoning))
	switch {
	case usage.Input == nil || usage.Output == nil:
		event.NoUsage = true
		batch.Gap("opencode_missing_usage")
	case !valid:
		event.NoUsage = true
		batch.Gap("opencode_invalid_usage")
	default:
		event.Tokens = tokens
		applyOpenCodeTiming(event, tokens.Output, clock)
		if event.NoCache {
			batch.Gap("opencode_cache_unknown")
		}
	}
}

func applyOpenCodeTiming(event *meter.Event, output int64, clock [3]int64) {
	start, firstToken, end := clock[0], clock[1], clock[2]
	if event.Connection == "claude-agent" || output <= 0 || start <= 0 || end <= start {
		return
	}
	event.ElapsedMS = end - start
	if firstToken >= start && firstToken < end {
		first := firstToken - start
		event.ToFirstMS = &first
		event.OutputMS = max(event.ElapsedMS-first, 0)
	}
}

func tokenValue(v *int64) int64 {
	if v == nil {
		return 0
	}
	return *v
}

func dbTokens(uncached, cacheRead, cacheWrite, visible, reasoning int64) (codex.Tokens, bool) {
	var total int64
	for _, n := range []int64{uncached, cacheRead, cacheWrite, visible, reasoning} {
		if n < 0 || n > math.MaxInt64-total {
			return codex.Tokens{}, false
		}
		total += n
	}
	return codex.Tokens{
		Input: uncached + cacheRead + cacheWrite, Cached: cacheRead, Written: cacheWrite,
		Output: visible + reasoning, Reasoning: reasoning, Total: total,
	}, true
}
