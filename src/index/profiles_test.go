package index

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/jinhuang712/tokenbit/src/meter"
)

func profileConfig(t *testing.T, dir, client, path, name string) {
	t.Helper()
	data, err := json.Marshal([]map[string]string{{"client": client, "path": path, "name": name}})
	if err != nil {
		t.Fatal(err)
	}
	writeProfileFixture(t, filepath.Join(dir, ProfilesFile), string(data))
}

func writeProfileFixture(t *testing.T, path, data string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
}

func TestProfileConfigValidation(t *testing.T) {
	base, config := t.TempDir(), t.TempDir()
	primary := filepath.Join(base, "default-projects")
	work := filepath.Join(base, "extra-projects")
	roots := []Root{{"claude", primary}}
	entry := func(client, path, name string) string {
		data, err := json.Marshal(map[string]string{"client": client, "path": path, "name": name})
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	valid := entry("claude", work, "work")
	configPath := filepath.Join(config, ProfilesFile)
	writeProfileFixture(t, configPath, "["+valid+"]")
	first, err := loadProfiles(config, roots)
	if err != nil || len(first) != 2 || first[0].name != "default" || first[1].name != "work" || first[0].id == first[1].id {
		t.Fatalf("profiles: %+v (%v)", first, err)
	}
	profileConfig(t, config, "claude", work, "renamed")
	next, err := loadProfiles(config, roots)
	if err != nil || len(next) != 2 || first[1].id != next[1].id || next[1].name != "renamed" {
		t.Fatalf("renamed profiles: %+v (%v)", next, err)
	}

	for _, tc := range []struct{ name, data string }{
		{"null", `null`},
		{"trailing", "[" + valid + "] []"},
		{"unknown", `[{"client":"claude","other":true}]`},
		{"unsupported-client", "[" + entry("unknown", work, "work") + "]"},
		{"relative-path", "[" + entry("claude", "relative", "work") + "]"},
		{"path-alias", "[" + entry("claude", work, "work/private") + "]"},
		{"default-overlap", "[" + entry("claude", filepath.Join(primary, "nested"), "work") + "]"},
		{"duplicate", "[" + valid + "," + entry("claude", work, "duplicate") + "]"},
		{"cross-client-overlap", "[" + valid + "," + entry("gemini", filepath.Join(work, "nested"), "duplicates") + "]"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			writeProfileFixture(t, configPath, tc.data)
			loaded, err := loadProfiles(config, roots)
			if err != errProfiles || len(loaded) != 1 || loaded[0].id != first[0].id {
				t.Fatalf("invalid configuration: %+v (%v)", loaded, err)
			}
		})
	}
	t.Run("symlink-overlap", func(t *testing.T) {
		if err := os.MkdirAll(primary, 0700); err != nil {
			t.Fatal(err)
		}
		alias := filepath.Join(base, "alias")
		if err := os.Symlink(primary, alias); err != nil {
			t.Skipf("symlink unavailable: %v", err)
		}
		profileConfig(t, config, "claude", filepath.Join(alias, "nested"), "work")
		if loaded, err := loadProfiles(config, roots); err != errProfiles || len(loaded) != 1 {
			t.Fatalf("overlapping symlink: %+v (%v)", loaded, err)
		}
	})
}

func TestProfileReplayAndForkIsolation(t *testing.T) {
	db := database(t)
	base := t.TempDir()
	primary, work := filepath.Join(base, "default-home"), filepath.Join(base, "work-home")
	roots := []Root{{"codex", primary}}
	profileConfig(t, db.dir, "codex", work, "work")
	parent := `{"type":"session_meta","payload":{"id":"parent","creator_account_id":"private-creator","account_scoped":true}}` + "\n" +
		`{"type":"event_msg","timestamp":"2026-01-02T12:00:00Z","payload":{"type":"task_started","turn_id":"parent-turn"}}` + "\n" +
		`{"type":"token_usage_record","timestamp":"2026-01-02T12:01:00Z","payload":{"response_id":"request","billing_account_id":"private-billing","usage":{"input_tokens":4,"output_tokens":1,"total_tokens":5}}}` + "\n"
	primaryPath := filepath.Join(primary, "sessions", "parent.jsonl")
	writeProfileFixture(t, primaryPath, parent)
	fork := `{"type":"session_meta","payload":{"id":"child","forked_from_id":"parent","creator_account_id":"private-child"}}` + "\n" +
		`{"type":"event_msg","timestamp":"2026-01-02T12:02:00Z","payload":{"type":"task_started","turn_id":"child-turn"}}` + "\n"
	writeProfileFixture(t, filepath.Join(work, "sessions", "child.jsonl"), fork)

	key := meter.Hash("codex|" + filepath.ToSlash(primaryPath))
	info, err := os.Lstat(primaryPath)
	if err != nil {
		t.Fatal(err)
	}
	legacy := stream{Client: "codex", FileID: fileID(info), Size: info.Size(), Modified: info.ModTime().UnixNano()}
	a := scanner{store: db, states: map[string]stream{key: legacy}, notify: func() {}}
	update := func() {
		t.Helper()
		if err := a.update(t.Context(), a.scan(roots), true); err != nil {
			t.Fatal(err)
		}
	}
	update()
	defaultStatus, workStatus := a.status.Sources[0], a.status.Sources[1]
	if a.states[key].Profile != defaultStatus.Profile || defaultStatus.LastSuccess.IsZero() || defaultStatus.Failed != 0 || workStatus.Errors["unresolved_fork"] != 1 || !workStatus.LastSuccess.IsZero() {
		t.Fatalf("first scan: %+v", a.status)
	}
	if r := read(t, db, Filter{}); r.Totals.Total != 5 {
		t.Fatalf("legacy replay total: %d", r.Totals.Total)
	}

	// Copying a parent into the same profile allows the fork retry to resolve.
	writeProfileFixture(t, filepath.Join(work, "sessions", "parent.jsonl"), parent)
	update()
	if status := a.status.Sources[1]; status.Failed != 0 || status.LastSuccess.IsZero() {
		t.Fatalf("fork retry: %+v", status)
	}
	if r := read(t, db, Filter{}); r.Totals.Total != 5 {
		t.Fatalf("duplicate total: %d", r.Totals.Total)
	}
	rows, err := db.db.QueryContext(t.Context(), "SELECT "+storedColumns+" FROM facts")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var metered, activity int
	for rows.Next() {
		var stored storedEvent
		if err := rows.Scan(stored.places()...); err != nil {
			t.Fatal(err)
		}
		event, err := stored.event()
		if err != nil {
			t.Fatal(err)
		}
		raw, err := json.Marshal(event)
		if err != nil {
			t.Fatal(err)
		}
		if event.Profile != defaultStatus.Profile && event.Profile != workStatus.Profile || event.ExtraProfile != (event.Profile == workStatus.Profile) || strings.Contains(string(raw), "private-") {
			t.Fatalf("profile evidence: %s", raw)
		}
		if event.NoUsage {
			activity++
			if event.Account != "" || event.Creator == "" {
				t.Fatalf("activity account: %s", raw)
			}
		} else {
			metered++
			if event.Account != meter.Hash("private-billing") || event.Creator != meter.Hash("private-creator") {
				t.Fatalf("request account: %s", raw)
			}
		}
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	if metered != 2 || activity != 3 {
		t.Fatalf("raw facts: %d metered, %d activity", metered, activity)
	}
}

func TestAddProfilePreservesConfiguration(t *testing.T) {
	base := t.TempDir()
	config := filepath.Join(base, "config")
	primary := filepath.Join(base, "default")
	work := filepath.Join(base, "work")
	other := filepath.Join(base, "other")
	roots := []Root{{"codex", primary}}
	for _, dir := range []string{primary, work, other} {
		if err := os.Mkdir(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	if err := AddProfile(config, roots, "claude", "work", work); err != nil {
		t.Fatal(err)
	}
	if err := AddProfile(config, roots, "antigravity", "other", other); err != nil {
		t.Fatal(err)
	}
	profiles, err := loadProfiles(config, roots)
	if err != nil || len(profiles) != 3 || profiles[1].name != "work" || profiles[2].name != "other" {
		t.Fatalf("added profiles: %+v (%v)", profiles, err)
	}
	path := filepath.Join(config, ProfilesFile)
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0600 {
		t.Fatalf("configuration permissions: %o", info.Mode().Perm())
	}
	_, before, err := readProfileEntries(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, invalid := range []string{config, primary, base, work, filepath.Join(base, "missing")} {
		err := AddProfile(config, roots, "codex", "invalid", invalid)
		if err == nil || strings.Contains(err.Error(), invalid) {
			t.Fatalf("expected sanitized validation error: %v", err)
		}
	}
	if err := writeProfileEntries(path, []byte("[]\n"), []byte("[ ]\n")); err != errProfileConflict {
		t.Fatalf("stale replacement: %v", err)
	}
	_, after, err := readProfileEntries(path)
	if err != nil || string(before) != string(after) {
		t.Fatalf("failed adds changed the configuration: %s (%v)", after, err)
	}
}
