package adapter

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"

	"github.com/jinhuang712/tokenbit/internal/meter"
)

func TestOpenCodeBatchedMirrorsAndMalformedActiveKey(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "opencode.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })
	execDB(t, db, `
		CREATE TABLE credential (integration_id TEXT, active INT, value TEXT);
		CREATE TABLE session_message (id TEXT PRIMARY KEY, session_id TEXT, type TEXT, time_created INT, data TEXT);
		CREATE TABLE session_part (message_id TEXT, session_id TEXT, data TEXT);
		INSERT INTO credential VALUES ('opencode-go', 1, '{not json');
		INSERT INTO session_message VALUES
			('m1','s1','assistant',1700000000000,'{"model":{"providerID":"claude-agent","id":"claude-opus-5"},"tokens":{"input":1,"output":1}}'),
			('m2','s1','assistant',1700000000001,'{"model":{"providerID":"claude-agent","id":"claude-opus-5"},"tokens":{"input":1,"output":1}}');
		INSERT INTO session_part VALUES
			('m1','s1','{"native":{"sessionID":"cs1","messageID":"u1"}}'),
			('m1','s1','{"native":{"sessionID":"cs1","messageID":"u2"}}'),
			('m2','s1','{"native":{"sessionID":"cs1","messageID":"u3"}}'),
			('m2','s1','{"native":{"sessionID":"cs2","messageID":"u4"}}');
	`)
	key, err := ActiveGoKey(context.Background(), dir)
	if err != nil || key != "" {
		t.Fatalf("malformed credential returned key=%q err=%v", key, err)
	}
	batch, err := Database(context.Background(), "opencode", path)
	if err != nil {
		t.Fatal(err)
	}
	if batch.Gaps["opencode_claude_link_conflict"] != 1 || batch.Gaps["opencode_claude_link_unknown"] != 1 || batch.Gaps["opencode_claude_aggregate_coverage_unknown"] != 1 {
		t.Fatalf("unexpected mirror gaps: %+v", batch.Gaps)
	}
	byID := map[string]meter.Event{}
	for _, ev := range batch.Events {
		byID[ev.ID] = ev
	}
	if m1 := byID["opencode:"+meter.Hash("m1")]; m1.MirrorSession != meter.Hash("cs1") || len(m1.MirrorIDs) != 2 {
		t.Fatalf("unexpected m1 links: %+v", m1)
	}
	if m2 := byID["opencode:"+meter.Hash("m2")]; m2.MirrorSession != "" || len(m2.MirrorIDs) != 0 {
		t.Fatalf("conflicting m2 kept links: %+v", m2)
	}
}

func TestOpenCodeMixedSchemaForkCutoffAndNullPartMessageID(t *testing.T) {
	path := filepath.Join(t.TempDir(), "opencode.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })
	execDB(t, db, `
		CREATE TABLE session_v2 (id TEXT PRIMARY KEY, fork_session_id TEXT, fork_boundary TEXT, directory TEXT);
		CREATE TABLE session_message (id TEXT PRIMARY KEY, session_id TEXT, type TEXT, seq INT, time_created INT, data TEXT);
		CREATE TABLE session_part (message_id TEXT, session_id TEXT, data TEXT);
		CREATE TABLE message (id TEXT PRIMARY KEY, session_id TEXT, time_created INT, data TEXT);
		INSERT INTO session_v2 VALUES ('parent', NULL, NULL, '/proj'), ('fork1', 'parent', '{"type":"through","messageID":"p1"}', '/proj');
		INSERT INTO session_message VALUES
			('p1','parent','assistant',2,1700000000000,'{"model":{"providerID":"claude-agent","id":"claude-opus-5"},"tokens":{"input":10,"output":5}}'),
			('f2','fork1','assistant',2,1700000000001,'{"model":{"providerID":"openai","id":"gpt-5"},"tokens":{"input":10,"output":5}}'),
			('f3','fork1','assistant',3,1700000000002,'{"model":{"providerID":"openai","id":"gpt-5"},"tokens":{"input":20,"output":10}}');
		INSERT INTO session_part VALUES
			(NULL,'parent','{"native":{"sessionID":"cs-orphan","messageID":"u0"}}'),
			('p1','parent','{"native":{"sessionID":"cs1","messageID":"u1"}}');
		INSERT INTO message VALUES
			('legacy-copy','fork1',1700000000001,'{"role":"assistant","providerID":"openai","modelID":"gpt-5","tokens":{"input":10,"output":5}}');
	`)
	batch, err := Database(context.Background(), "opencode", path)
	if err != nil {
		t.Fatal(err)
	}
	// Must include parent p1 and fork1 post-cutoff f3, skip copied f2 AND legacy-copy without seq.
	if len(batch.Events) != 2 {
		t.Fatalf("expected 2 independent events (p1 and f3), got %d: %+v", len(batch.Events), batch.Events)
	}
	if batch.Gaps["opencode_fork_sequence_unknown"] != 1 {
		t.Fatalf("expected legacy fork row to record opencode_fork_sequence_unknown, got %+v", batch.Gaps)
	}
}
