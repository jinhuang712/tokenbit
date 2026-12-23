package index

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/jinhuang712/tokenbit/internal/meter"
)

func clientTotals(t *testing.T, db *Store, f Filter) map[string]int64 {
	t.Helper()
	tx, err := db.db.BeginTx(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback() }()
	groups, err := trend(t.Context(), tx, f)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]int64{}
	for _, g := range groups {
		out[g.Client] += g.Total
	}
	return out
}

func twoClientEvents(at time.Time) []change {
	event := func(id, client string, total int64) meter.Event {
		return meter.Event{ID: id, Client: client, Session: id, At: at, Input: total, Total: total}
	}
	return []change{
		{key: "a", replace: true, events: []meter.Event{event("a1", "claude", 100), event("a2", "claude", 40)}},
		{key: "b", replace: true, events: []meter.Event{event("b1", "codex", 7)}},
	}
}

func TestTrendSplitsClients(t *testing.T) {
	db := database(t)
	at := instant.Truncate(time.Hour)
	if err := db.commit(t.Context(), twoClientEvents(at), Status{}, meter.Preferences{}, false); err != nil {
		t.Fatal(err)
	}
	from, until := at, at.Add(time.Hour)
	aligned := Filter{From: &from, Until: &until}
	got := clientTotals(t, db, aligned)
	if len(got) != 2 || got["claude"] != 140 || got["codex"] != 7 {
		t.Fatalf("projection by client %v", got)
	}
	late := at.Add(59 * time.Minute)
	if got = clientTotals(t, db, Filter{From: &from, Until: &late}); got["claude"] != 140 || got["codex"] != 7 {
		t.Fatalf("ledger by client %v", got)
	}
	// Replacing a source takes its share off its own client only.
	if err := db.commit(t.Context(), []change{{key: "a", replace: true}}, Status{}, meter.Preferences{}, false); err != nil {
		t.Fatal(err)
	}
	if got = clientTotals(t, db, aligned); len(got) != 1 || got["codex"] != 7 {
		t.Fatalf("after removal %v", got)
	}
}

func TestOlderIndexGainsClientTrendOnce(t *testing.T) {
	dir := t.TempDir()
	at := instant.Truncate(time.Hour)
	open := func() *Store {
		t.Helper()
		db, err := Open(dir, true)
		if err != nil {
			t.Fatal(filepath.Base(dir), err)
		}
		return db
	}
	db := open()
	if err := db.commit(t.Context(), twoClientEvents(at), Status{}, meter.Preferences{}, false); err != nil {
		t.Fatal(err)
	}
	if _, err := db.db.ExecContext(t.Context(), "DROP TRIGGER client_trend_add; DROP TRIGGER client_trend_remove; DROP TABLE client_trend"); err != nil {
		t.Fatal(err)
	}
	from, until := at, at.Add(time.Hour)
	for range 2 {
		if err := db.Close(); err != nil {
			t.Fatal(err)
		}
		db = open()
		if got := clientTotals(t, db, Filter{From: &from, Until: &until}); got["claude"] != 140 || got["codex"] != 7 {
			t.Fatalf("filled %v", got)
		}
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
}
