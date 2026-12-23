package adapter

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"slices"

	"github.com/jinhuang712/tokenbit/internal/meter"
)

type openCodeLink struct {
	index          int
	session, entry string
}

func applyInlineOpenCodeMirrors(event *meter.Event, native []struct{ Session, Message string }) bool {
	for _, link := range native {
		if !addOpenCodeMirror(event, link.Session, link.Message) {
			event.MirrorSession, event.MirrorIDs = "", nil
			return false
		}
	}
	return true
}

func attachOpenCodeMirrors(ctx context.Context, db *sql.DB, batch *meter.Batch, links []openCodeLink) error {
	if len(links) == 0 {
		return nil
	}
	parts, err := dbColumns(ctx, db, "session_part")
	if err != nil {
		return err
	}
	if dbHasCols(parts, "message_id", "session_id", "data") {
		if err := readOpenCodeMirrorSessions(ctx, db, batch, links); err != nil {
			return err
		}
	}
	for _, link := range links {
		event := batch.Events[link.index]
		if event.MirrorSession == "" || len(event.MirrorIDs) == 0 {
			batch.Gap("opencode_claude_link_unknown")
		} else {
			// One native UUID proves overlap, not that all underlying calls are present.
			batch.Gap("opencode_claude_aggregate_coverage_unknown")
		}
	}
	return nil
}

func readOpenCodeMirrorSessions(ctx context.Context, db *sql.DB, batch *meter.Batch, links []openCodeLink) error {
	var sessions []string
	bySession := make(map[string]map[string]int)
	for _, link := range links {
		entries := bySession[link.session]
		if entries == nil {
			entries = make(map[string]int)
			bySession[link.session] = entries
			sessions = append(sessions, link.session)
		}
		entries[link.entry] = link.index
	}
	for _, session := range sessions {
		if err := readOpenCodeSessionParts(ctx, db, batch, session, bySession[session]); err != nil {
			return err
		}
	}
	return nil
}

func readOpenCodeSessionParts(ctx context.Context, db *sql.DB, batch *meter.Batch, session string, entries map[string]int) error {
	rows, err := db.QueryContext(ctx, `WITH parts AS (
		SELECT message_id, CASE WHEN json_valid(data) THEN data ELSE '{}' END AS payload
		FROM session_part WHERE session_id=?
	)
	SELECT message_id, json_extract(payload,'$.native.sessionID'), json_extract(payload,'$.native.messageID')
	FROM parts WHERE message_id IS NOT NULL AND json_type(payload,'$.native.sessionID')='text'`, session)
	if err != nil {
		return err
	}
	defer func() { _ = rows.Close() }()
	conflicted := make(map[int]bool)
	for rows.Next() {
		var messageID, nativeSession, nativeMessage sql.NullString
		if err := rows.Scan(&messageID, &nativeSession, &nativeMessage); err != nil {
			return err
		}
		if !messageID.Valid {
			continue
		}
		idx, ok := entries[messageID.String]
		if !ok || conflicted[idx] {
			continue
		}
		event := &batch.Events[idx]
		if !addOpenCodeMirror(event, nativeSession.String, nativeMessage.String) {
			event.MirrorSession, event.MirrorIDs = "", nil
			conflicted[idx] = true
			batch.Gap("opencode_claude_link_conflict")
		}
	}
	return rows.Err()
}

func addOpenCodeMirror(event *meter.Event, session, id string) bool {
	if session == "" {
		return true
	}
	hashedSession := meter.Hash(session)
	if event.MirrorSession != "" && event.MirrorSession != hashedSession {
		return false
	}
	event.MirrorSession = hashedSession
	if hashedID := meter.Hash(id); hashedID != "" && !slices.Contains(event.MirrorIDs, hashedID) {
		event.MirrorIDs = append(event.MirrorIDs, hashedID)
	}
	return true
}

// ActiveGoKey is only called by the opted-in OpenCode 2 quota reader.
// Older imports and inactive connections are never alternatives.
func ActiveGoKey(ctx context.Context, profilePath string) (string, error) {
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	if !filepath.IsAbs(profilePath) {
		return "", errDBSchema
	}
	var key string
	err := withSnapshot(ctx, filepath.Join(profilePath, "opencode.db"), func(db *sql.DB) error {
		return db.QueryRowContext(ctx, `WITH selected AS (
			SELECT value FROM credential WHERE integration_id COLLATE BINARY='opencode-go' AND active=1
		)
		SELECT json_extract(value,'$.key') FROM selected
		WHERE (SELECT count(*) FROM selected)=1 AND length(value)<=65536 AND json_valid(value)
		AND json_extract(value,'$.type')='key' AND json_type(value,'$.key')='text'`).Scan(&key)
	})
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		return "", errors.New("read OpenCode connection snapshot")
	}
	return key, nil
}
