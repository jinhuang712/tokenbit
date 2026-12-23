package adapter

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/jinhuang712/tokenbit/internal/codex"
	"github.com/jinhuang712/tokenbit/internal/meter"
)

func testDatabase(t *testing.T) (string, *sql.DB) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "usage #1.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { db.Close() })
	return path, db
}

func execDB(t *testing.T, db *sql.DB, query string, args ...any) {
	t.Helper()
	if _, err := db.Exec(query, args...); err != nil {
		t.Fatal(err)
	}
}

func TestOpenCodeDatabaseSnapshot(t *testing.T) {
	livePath, db := testDatabase(t)
	project := t.TempDir()
	execDB(t, db, `
		PRAGMA journal_mode=WAL;
		PRAGMA wal_autocheckpoint=0;
		CREATE TABLE session_v2 (id TEXT PRIMARY KEY, directory TEXT, fork_session_id TEXT, fork_boundary TEXT);
		CREATE TABLE credential (integration_id TEXT, active INT, value TEXT);
		CREATE TABLE session_message (id TEXT PRIMARY KEY, session_id TEXT, type TEXT, seq INT, time_created INT, time_updated INT, data TEXT);
		CREATE TABLE message (id TEXT PRIMARY KEY, session_id TEXT, time_created INT, data TEXT);
		CREATE TABLE session_part (message_id TEXT, session_id TEXT, data TEXT);
	`)
	execDB(t, db, "INSERT INTO session_v2 VALUES ('base', ?, NULL, NULL), ('fork', ?, 'base', ?)",
		project, project, `{"type":"before","messageID":"linked"}`)
	const reported = `{"model":{"providerID":"opencode-go","id":"test-model"},"cost":0.041,"tokens":{"input":10,"output":5,"reasoning":2,"cache":{"read":20,"write":3}}}`
	insert := func(id, session string, seq int, data string) {
		execDB(t, db, "INSERT INTO session_message VALUES (?,?,'assistant',?,1700000000000,1700000000001,?)", id, session, seq, data)
	}
	insert("kept", "base", 1, reported)
	insert("copied", "fork", 1, reported)
	insert("fork-local", "fork", 3, reported)
	insert("linked", "base", 9, `{"model":{"providerID":"claude-agent","id":"test-model"},"content":[{"native":{"sessionID":"claude-session","messageID":"inline-transcript-line"}}]}`)
	execDB(t, db, "INSERT INTO session_part VALUES ('linked','base',?)", `{"native":{"sessionID":"claude-session","messageID":"part-transcript-line"}}`)
	execDB(t, db, "INSERT INTO message VALUES ('kept','base',1700000000000,?),('legacy-only','base',1700000000000,?)",
		`{"role":"assistant","tokens":{"input":900,"output":0}}`, `{"role":"assistant","tokens":{"input":4,"output":2}}`)

	// The committed data is still in the WAL. Supply a fixture without SHM
	// and verify that observing it creates no external auxiliary files.
	path := filepath.Join(t.TempDir(), "wal fixture #1.db")
	source := make(map[string][]byte)
	for _, suffix := range []string{"", "-wal"} {
		data, err := os.ReadFile(livePath + suffix)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path+suffix, data, 0600); err != nil {
			t.Fatal(err)
		}
		source[suffix] = data
	}

	read := func() meter.Batch {
		batch, err := Database(context.Background(), "opencode", path)
		if err != nil {
			t.Fatal(err)
		}
		return batch
	}
	batch := read()
	if batch.OpenCodeLoginStore != "database" {
		t.Fatal("OpenCode login schema not detected in the WAL snapshot")
	}
	if len(batch.Events) != 4 || batch.Gaps["opencode_missing_usage"] != 1 || batch.Gaps["opencode_cache_unknown"] != 1 {
		t.Fatalf("unexpected database coverage %+v", batch)
	}
	events := make(map[string]meter.Event)
	for _, event := range batch.Events {
		events[event.ID] = event
	}
	kept := events["opencode:"+meter.Hash("kept")]
	want := codex.Tokens{Input: 33, Cached: 20, Written: 3, Output: 7, Reasoning: 2, Total: 40}
	if kept.Connection != "opencode-go" || kept.Model != "test-model" || kept.Project != meter.Hash(filepath.Clean(project)) ||
		kept.Revised.UnixMilli() != 1700000000001 || kept.Tokens != want || kept.NoUsage ||
		kept.ReportedUSD == nil || *kept.ReportedUSD != 0.041 {
		t.Fatalf("unexpected OpenCode facts %+v", kept)
	}
	if legacy := events["opencode:"+meter.Hash("legacy-only")]; legacy.Total != 6 || !legacy.NoCache {
		t.Fatalf("unexpected legacy facts %+v", legacy)
	}
	linked := events["opencode:"+meter.Hash("linked")]
	if !linked.NoUsage || linked.MirrorSession != meter.Hash("claude-session") ||
		len(linked.MirrorIDs) != 2 || linked.MirrorIDs[0] != meter.Hash("inline-transcript-line") ||
		linked.MirrorIDs[1] != meter.Hash("part-transcript-line") {
		t.Fatalf("unexpected Claude link %+v", linked)
	}
	for _, event := range read().Events {
		if _, ok := events[event.ID]; !ok {
			t.Fatalf("unstable event ID %s", event.ID)
		}
	}
	for suffix, want := range source {
		current, err := os.ReadFile(path + suffix)
		if err != nil || !bytes.Equal(current, want) {
			t.Fatalf("database fixture changed %s: %v", suffix, err)
		}
	}
	if _, err := os.Stat(path + "-shm"); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("created external SHM: %v", err)
	}
	if err := os.WriteFile(path+"-journal", nil, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := Database(context.Background(), "opencode", path); !errors.Is(err, errUnstableDB) {
		t.Fatalf("expected rollback snapshot to be rejected: %v", err)
	}
}

func TestOpenCodeAssistantTiming(t *testing.T) {
	_, db := testDatabase(t)
	const created = 1700000000000
	const updated = created + 2000
	execDB(t, db, `
		CREATE TABLE session_message (id TEXT PRIMARY KEY, session_id TEXT, type TEXT, time_created INTEGER, time_updated INTEGER, data TEXT);
		CREATE TABLE message (id TEXT PRIMARY KEY, session_id TEXT, time_created INTEGER, time_updated INTEGER, data TEXT);
	`)
	const usage = `"cost":0.04,"tokens":{"input":10,"output":5}`
	const reasoning = `"cost":0.04,"tokens":{"input":10,"output":0,"reasoning":5}`
	const noOutput = `"cost":0.04,"tokens":{"input":10,"output":0}`
	cases := []struct {
		name, provider, usage, timestamps string
		elapsed, first, output            int64
	}{
		{"complete", "opencode-go", usage, `{"created":1700000000000,"firstToken":1700000000100,"completed":1700000000500}`, 500, 100, 5},
		{"immediate", "opencode-go", reasoning, `{"created":1700000000000,"firstToken":1700000000000,"completed":1700000000500}`, 500, 0, 5},
		{"missing first token", "opencode-go", usage, `{"created":1700000000000,"streamed":1700000000100,"completed":1700000000500}`, 500, -1, 5},
		{"invalid first token", "opencode-go", usage, `{"created":1700000000000,"firstToken":"1700000000000","completed":1700000000500}`, 500, -1, 5},
		{"first before created", "opencode-go", usage, `{"created":1700000000000,"firstToken":1699999999999,"completed":1700000000500}`, 500, -1, 5},
		{"first at completion", "opencode-go", usage, `{"created":1700000000000,"firstToken":1700000000500,"completed":1700000000500}`, 500, -1, 5},
		{"missing created", "opencode-go", usage, `{"firstToken":1700000000100,"completed":1700000000500}`, 0, -1, 5},
		{"boolean created", "opencode-go", usage, `{"created":true,"completed":1700000000500}`, 0, -1, 5},
		{"missing completed", "opencode-go", usage, `{"created":1700000000000,"firstToken":1700000000100}`, 0, -1, 5},
		{"oversized completed", "opencode-go", usage, `{"created":1700000000000,"completed":9223372036854775808}`, 0, -1, 5},
		{"reverse timestamps", "opencode-go", usage, `{"created":1700000000000,"completed":1699999999999}`, 0, -1, 5},
		{"zero elapsed", "opencode-go", usage, `{"created":1700000000000,"completed":1700000000000}`, 0, -1, 5},
		{"no output", "opencode-go", noOutput, `{"created":1700000000000,"firstToken":1700000000100,"completed":1700000000500}`, 0, -1, 0},
		{"claude-agent", "claude-agent", usage, `{"created":1700000000000,"firstToken":1700000000100,"completed":1700000000500}`, 0, -1, 5},
	}
	for _, tc := range cases {
		payload := tc.usage + `,"time":` + tc.timestamps
		modern := `{"model":{"providerID":"` + tc.provider + `","id":"test-model"},` + payload + `}`
		legacy := `{"role":"assistant","providerID":"` + tc.provider + `","modelID":"test-model",` + payload + `}`
		execDB(t, db, "INSERT INTO session_message VALUES (?, 's', 'assistant', ?, ?, ?)", "modern/"+tc.name, created, updated, modern)
		execDB(t, db, "INSERT INTO message VALUES (?, 's', ?, ?, ?)", "legacy/"+tc.name, created, updated, legacy)
	}
	batch, err := openCodeDatabase(context.Background(), db)
	if err != nil {
		t.Fatal(err)
	}
	events := make(map[string]meter.Event)
	for _, event := range batch.Events {
		events[event.ID] = event
	}
	for _, tc := range cases {
		for _, schema := range []string{"modern", "legacy"} {
			name := schema + "/" + tc.name
			t.Run(name, func(t *testing.T) {
				event := events["opencode:"+meter.Hash(name)]
				if event.At.UnixMilli() != created || event.Revised.UnixMilli() != updated || event.NoUsage ||
					event.Output != tc.output || event.ReportedUSD == nil || *event.ReportedUSD != 0.04 {
					t.Fatalf("unexpected usage %+v", event)
				}
				if event.ElapsedMS != tc.elapsed || (event.ToFirstMS != nil) != (tc.first >= 0) ||
					event.ToFirstMS != nil && *event.ToFirstMS != tc.first {
					t.Fatalf("unexpected timing %+v", event)
				}
				if want := tc.elapsed - tc.first; tc.first >= 0 && event.OutputMS != want || tc.first < 0 && event.OutputMS != 0 {
					t.Fatalf("output took %d ms, elapsed %d, first %d", event.OutputMS, tc.elapsed, tc.first)
				}
			})
		}
	}
}

func TestDBSnapshotRejectsChangedFiles(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "source.db")
	dst := filepath.Join(dir, "copy.db")
	content := bytes.Repeat([]byte{1}, 8704)
	if err := os.WriteFile(path, content, 0600); err != nil {
		t.Fatal(err)
	}
	src, err := openDBFile(path)
	if err != nil {
		t.Fatal(err)
	}
	defer src.file.Close()
	if err := copyDBFile(context.Background(), src, dst); err != nil {
		t.Fatal(err)
	}
	if !src.stable(path) || !src.matchesCopy(dst) {
		t.Fatal("unchanged snapshot was rejected")
	}
	content[len(content)/2] = 2
	if err := os.WriteFile(dst, content, 0600); err != nil {
		t.Fatal(err)
	}
	if src.matchesCopy(dst) {
		t.Fatal("same-size copy with an altered interior range was accepted")
	}
	if err := os.Rename(path, filepath.Join(dir, "rotated.db")); err != nil {
		t.Fatalf("read handle prevented source rotation: %v", err)
	}
	if src.stable(path) {
		t.Fatal("rotated source accepted")
	}
}

func TestOpenCodeForksWithUnknownCopyRanges(t *testing.T) {
	for _, hasSeq := range []bool{true, false} {
		name := "without sequence column"
		if hasSeq {
			name = "with invalid sequence rows"
		}
		t.Run(name, func(t *testing.T) {
			path, db := testDatabase(t)
			execDB(t, db, `CREATE TABLE session_v2 (id TEXT PRIMARY KEY, fork_session_id TEXT, fork_boundary TEXT);
				INSERT INTO session_v2 VALUES ('base',NULL,NULL),
				('unknown','base',NULL), ('missing','base','{"type":"through","messageID":"absent"}'),
				('malformed','base','{not json'),
				('known','base','{"type":"through","messageID":"original"}')`)
			seqColumn := ""
			if hasSeq {
				seqColumn = ", seq"
			}
			execDB(t, db, "CREATE TABLE session_message (id TEXT PRIMARY KEY, session_id TEXT, type TEXT, time_created INTEGER, data TEXT"+seqColumn+")")
			const usage = `{"model":{"providerID":"opencode-go","id":"model"},"tokens":{"input":10,"output":5,"cache":{"read":1,"write":0}}}`
			insert := func(id, session string, seq any) {
				if hasSeq {
					execDB(t, db, "INSERT INTO session_message VALUES (?,?,'assistant',1700000000000,?,?)", id, session, usage, seq)
				} else {
					execDB(t, db, "INSERT INTO session_message VALUES (?,?,'assistant',1700000000000,?)", id, session, usage)
				}
			}
			insert("original", "base", 1)
			insert("possible-mirror", "unknown", 1)
			insert("possible-mirror-2", "missing", 1)
			insert("possible-mirror-3", "malformed", 1)
			insert("confirmed-mirror", "known", 1)
			insert("unknown-sequence", "known", nil)
			insert("invalid-sequence", "known", "bad")
			insert("fork-local", "known", 2)
			batch, err := Database(context.Background(), "opencode", path)
			if err != nil {
				t.Fatal(err)
			}
			wantIDs := map[string]bool{"opencode:" + meter.Hash("original"): true}
			boundaryGaps, rowGaps, sequenceGaps := 4, 7, 0
			if hasSeq {
				wantIDs["opencode:"+meter.Hash("fork-local")] = true
				boundaryGaps, rowGaps, sequenceGaps = 3, 3, 2
			}
			for _, event := range batch.Events {
				if !wantIDs[event.ID] {
					t.Fatalf("uncertain request was counted %+v", event)
				}
				delete(wantIDs, event.ID)
			}
			if len(wantIDs) != 0 || batch.Gaps["opencode_fork_boundary_unknown"] != boundaryGaps ||
				batch.Gaps["opencode_fork_row_unresolved"] != rowGaps || batch.Gaps["opencode_fork_sequence_unknown"] != sequenceGaps {
				t.Fatalf("unexpected fork accounting %+v", batch)
			}
		})
	}
}
