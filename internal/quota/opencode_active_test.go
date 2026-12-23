package quota

import (
	"context"
	"database/sql"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	_ "modernc.org/sqlite"
)

var activeGoFixture = Source{Client: "opencode", Subscription: "opencode-go", Profile: "default-profile", Account: OpenCodeActive}

const activeGoFixtureSchema = `CREATE TABLE credential (integration_id TEXT, active INTEGER, value TEXT)`

func activeGoFixtureDB(t *testing.T, root string) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", filepath.Join(root, "opencode.db"))
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { db.Close() })
	return db
}

func execActiveGoFixture(t *testing.T, db *sql.DB, query string, args ...any) {
	t.Helper()
	if _, err := db.Exec(query, args...); err != nil {
		t.Fatal(err)
	}
}

func writeLegacyGoFixture(t *testing.T, root string) {
	t.Helper()
	data := `{"opencode-go":{"type":"api","key":"legacy-fixture"}}`
	if err := os.WriteFile(filepath.Join(root, "auth.json"), []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
}

func TestOpenCodeActiveUsesSelectedCredentialInWAL(t *testing.T) {
	root := t.TempDir()
	db := activeGoFixtureDB(t, root)
	execActiveGoFixture(t, db, "PRAGMA journal_mode=WAL")
	execActiveGoFixture(t, db, "PRAGMA wal_autocheckpoint=0")
	execActiveGoFixture(t, db, activeGoFixtureSchema)
	execActiveGoFixture(t, db, "PRAGMA wal_checkpoint(TRUNCATE)")
	execActiveGoFixture(t, db, `INSERT INTO credential VALUES
		('opencode-go', 0, '{"type":"key","key":"inactive-fixture"}'),
		('opencode', 1, '{"type":"key","key":"other-fixture"}'),
		('opencode-go', 1, ?)`, `{"type":"key","key":"`+goFixtureKey+`"}`)

	if fp, code := GoKeyFingerprint(t.Context(), savedGoFixture, root); fp != "" || code != "go_login_missing" {
		t.Fatal("legacy source used the database credential")
	}
	writeLegacyGoFixture(t, root)
	if fp, code := GoKeyFingerprint(t.Context(), savedGoFixture, root); fp != goKeyFingerprint("legacy-fixture") || code != "" {
		t.Fatal("legacy source did not use its auth.json credential")
	}
	pin, code := GoKeyFingerprint(t.Context(), activeGoFixture, root)
	if pin != goKeyFingerprint(goFixtureKey) || code != "" {
		t.Fatalf("did not fingerprint the selected SQLite credential, code %q", code)
	}
	requests := 0
	transport := goFixtureTransport(func(req *http.Request) (*http.Response, error) {
		requests++
		if req.Method != http.MethodGet || req.URL.String() != goUsageURL || req.Header.Get("Authorization") != "Bearer "+goFixtureKey {
			t.Fatal("active source sent the wrong credential or request")
		}
		body := `{"usage":{"rolling":{"status":"ok","percent":33,"resetsAt":"2026-11-21T17:00:00Z"}}}`
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	read := func(pin string) Result {
		return (goClient{lookup: func(string) string {
			t.Fatal("active source consulted the environment")
			return ""
		}, transport: transport, now: func() time.Time { return goFixtureTime }}).read(t.Context(), activeGoFixture, root, pin)
	}
	if got := read(""); got.Code != "credential_changed" || requests != 0 {
		t.Fatal("active source sent a request without a pin")
	}
	if got := read(pin); got.Code != "partial_response" || got.Subject != pin || len(got.Samples) != 1 ||
		got.Samples[0].Account != OpenCodeActive || requests != 1 {
		t.Fatal("pinned active source did not return usage")
	}
	execActiveGoFixture(t, db, "UPDATE credential SET value = ? WHERE integration_id = 'opencode-go' AND active = 1",
		`{"type":"key","key":"rotated-fixture"}`)
	if got := read(pin); got.Code != "credential_changed" || got.Subject != "" || len(got.Samples) != 0 || requests != 1 {
		t.Fatal("rotated active credential reached the endpoint")
	}
}

func TestOpenCodeActiveRejectsUnusableCredentials(t *testing.T) {
	t.Setenv("TOKENBIT_GO_KEY", "env-fixture")
	for name, setup := range map[string]string{
		"legacy only":        "",
		"unsupported schema": "CREATE TABLE credential (provider TEXT, value TEXT)",
		"missing":            activeGoFixtureSchema,
		"disabled":           activeGoFixtureSchema + `; INSERT INTO credential VALUES ('opencode-go', 0, '{"type":"key","key":"inactive-fixture"}')`,
		"wrong provider":     activeGoFixtureSchema + `; INSERT INTO credential VALUES ('OpenCode-Go', 1, '{"type":"key","key":"other-fixture"}')`,
		"unsupported type":   activeGoFixtureSchema + `; INSERT INTO credential VALUES ('opencode-go', 1, '{"type":"oauth","key":"oauth-fixture"}')`,
		"malformed":          activeGoFixtureSchema + `; INSERT INTO credential VALUES ('opencode-go', 1, '{"type":"key","key":"broken-fixture"} []')`,
		"unsafe bearer":      activeGoFixtureSchema + `; INSERT INTO credential VALUES ('opencode-go', 1, '{"type":"key","key":"fixture\nkey"}')`,
		"ambiguous": activeGoFixtureSchema + `; INSERT INTO credential VALUES
			('opencode-go', 1, '{"type":"key","key":"first-fixture"}'),
			('opencode-go', 1, '{"type":"key","key":"second-fixture"}')`,
	} {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			writeLegacyGoFixture(t, root)
			if setup != "" {
				execActiveGoFixture(t, activeGoFixtureDB(t, root), setup)
			}
			fp, code := GoKeyFingerprint(t.Context(), activeGoFixture, root)
			if fp != "" || code == "" {
				t.Fatal("active source accepted an unusable credential")
			}
			lookup := func(string) string {
				t.Fatal("active source consulted the environment")
				return ""
			}
			transport := goFixtureTransport(func(*http.Request) (*http.Response, error) {
				t.Fatal("active source sent an unusable credential")
				return nil, nil
			})
			got := (goClient{lookup: lookup, transport: transport, now: time.Now}).read(t.Context(), activeGoFixture, root, goKeyFingerprint(goFixtureKey))
			if got.Code != code || got.Subject != "" || len(got.Samples) != 0 {
				t.Fatalf("unexpected error for unusable credential: %+v", got)
			}
		})
	}
}

func TestOpenCodeActiveFailureReasons(t *testing.T) {
	root := t.TempDir()
	canceled, cancel := context.WithCancel(t.Context())
	cancel()
	expired, stop := context.WithDeadline(t.Context(), time.Now().Add(-time.Minute))
	defer stop()
	for code, ctx := range map[string]context.Context{"canceled": canceled, "timeout": expired, "go_snapshot_unavailable": t.Context()} {
		if fp, got := GoKeyFingerprint(ctx, activeGoFixture, root); fp != "" || got != code {
			t.Fatalf("want %s, got %s", code, got)
		}
	}
	execActiveGoFixture(t, activeGoFixtureDB(t, root), activeGoFixtureSchema)
	if _, code := GoKeyFingerprint(t.Context(), activeGoFixture, root); code != "go_active_unavailable" {
		t.Fatal(code)
	}
}
