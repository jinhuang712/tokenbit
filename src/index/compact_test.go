package index

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/jinhuang712/tokenbit/src/meter"
)

// olderIndex is one as version 0.1.6 left it, with more requests than one step
// packs. One of them has a field that nobody knows any more.
func olderIndex(t *testing.T) (*Store, map[string]meter.Event) {
	t.Helper()
	db := database(t)
	var events []meter.Event
	for name, e := range awkwardEvents() {
		e.ID = name
		events = append(events, e)
	}
	for i := range 2 * packBatch {
		events = append(events, event(fmt.Sprint("e", i), int64(i+1), 0))
	}
	save(t, db, change{key: "a", events: events})
	for _, e := range events {
		_, whole := throughJSON(t, e)
		if e.ID == "e7" {
			whole = []byte(strings.Replace(string(whole), "{", `{"forgotten":1,`, 1))
		}
		execute(t, db, "UPDATE facts SET raw=? WHERE id=?", whole, e.ID)
	}
	execute(t, db, "DELETE FROM metadata WHERE key=?", packedKey)
	execute(t, db, "CREATE INDEX by_stamp ON facts(stamp)")
	execute(t, db, "CREATE INDEX by_link_id ON links(id,uuid)")
	return db, storedEvents(t, db)
}

func execute(t *testing.T, db *Store, query string, args ...any) {
	t.Helper()
	if _, err := db.db.ExecContext(t.Context(), query, args...); err != nil {
		t.Fatal(err)
	}
}

func packedState(t *testing.T, db *Store) string {
	t.Helper()
	return strings.Join(texts(t, db, "SELECT value FROM metadata WHERE key=?", packedKey), " ")
}

func TestAnOlderIndexGetsSmaller(t *testing.T) {
	db, before := olderIndex(t)
	totals := read(t, db, Filter{}).Totals
	size := texts(t, db, "SELECT page_count FROM pragma_page_count")
	if err := db.Compact(t.Context()); err != nil {
		t.Fatal(err)
	}
	if got := storedEvents(t, db); !reflect.DeepEqual(got, before) {
		t.Error("some requests are not the same any more")
	}
	if left := texts(t, db, "SELECT id FROM facts WHERE json_extract(CAST(raw AS TEXT),'$.id') IS NOT NULL"); len(left) != 1 || left[0] != "e7" {
		t.Errorf("%q were left whole", left)
	}
	if after := texts(t, db, "SELECT page_count FROM pragma_page_count"); len(after[0]) > len(size[0]) || len(after[0]) == len(size[0]) && after[0] >= size[0] {
		t.Errorf("%s pages are %s now", size, after)
	}
	if again := read(t, db, Filter{}).Totals; !reflect.DeepEqual(again, totals) {
		t.Errorf("%+v is %+v now", totals, again)
	}
	if waiting := texts(t, db, "SELECT id FROM changed"); len(waiting) != 0 {
		t.Errorf("%d requests are reckoned again", len(waiting))
	}
	if state := packedState(t, db); state != packedAll {
		t.Error("it stands at", state)
	}
	if memory := texts(t, db, "SELECT temp_store FROM pragma_temp_store"); memory[0] != "2" {
		t.Error("a writer keeps its notes on disk from now on", memory)
	}
	if err := db.Compact(t.Context()); err != nil {
		t.Error(err)
	}
}

func TestCompactGoesOnWhereItStopped(t *testing.T) {
	db, before := olderIndex(t)
	tx, err := db.db.BeginTx(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := packSome(t.Context(), tx); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	if state := packedState(t, db); state != fmt.Sprint(packBatch) {
		t.Fatal("the first step stands at", state)
	}
	stopped, stop := context.WithCancel(t.Context())
	stop()
	if err := db.Compact(stopped); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	// What comes in the meantime is small already.
	save(t, db, change{key: "b", events: []meter.Event{event("late", 5, 0)}})
	before["late"] = storedEvents(t, db)["late"]
	if err := db.Compact(t.Context()); err != nil {
		t.Fatal(err)
	}
	if got := storedEvents(t, db); !reflect.DeepEqual(got, before) || packedState(t, db) != packedAll {
		t.Error("it did not come to its end", packedState(t, db))
	}
}

func TestAFullDiskKeepsTheIndexAsItIs(t *testing.T) {
	db, before := olderIndex(t)
	execute(t, db, "INSERT OR REPLACE INTO metadata VALUES(?,?)", packedKey, packedSpare)
	if err := db.giveBack(t.Context(), func(string) (uint64, error) { return 4096, nil }); err != nil {
		t.Fatal(err)
	}
	if state := packedState(t, db); state != packedSpare {
		t.Error("a later start would not try again", state)
	}
	broken := errors.New("unknown")
	if err := db.giveBack(t.Context(), func(string) (uint64, error) { return 0, broken }); !errors.Is(err, broken) {
		t.Error(err)
	}
	if !reflect.DeepEqual(storedEvents(t, db), before) {
		t.Error("the requests changed")
	}
}

// The app starts Compact after it has read the logs for the first time.
func TestANewIndexIsSmallFromTheStart(t *testing.T) {
	dir := t.TempDir()
	db, err := Open(dir, true)
	if err != nil {
		t.Fatal(err)
	}
	if state := packedState(t, db); state != packedAll {
		t.Error("a new index stands at", state)
	}
	save(t, db, change{key: "a", events: []meter.Event{event("x", 1, 0)}})
	execute(t, db, "DELETE FROM metadata WHERE key=?", packedKey)
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	// One of an older version has requests at its first start.
	if db, err = Open(dir, true); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	if state := packedState(t, db); state != "" {
		t.Error("an older index stands at", state)
	}
}

func TestFreeSpace(t *testing.T) {
	if free, err := freeSpace(t.TempDir()); err != nil || free == 0 {
		t.Error(free, err)
	}
	if _, err := freeSpace(filepath.Join(t.TempDir(), "nothing")); !errors.Is(err, os.ErrNotExist) {
		t.Error(err)
	}
}

// The ledger follows every column of a request, and not raw alone.
func TestTheLedgerFollowsTheColumns(t *testing.T) {
	db := database(t)
	save(t, db, change{key: "a", events: []meter.Event{event("x", 1, 0)}})
	for _, column := range texts(t, db, "SELECT name FROM pragma_table_info('facts') WHERE name NOT IN ('file','id')") {
		execute(t, db, "UPDATE facts SET "+column+"="+column)
		if noticed := len(texts(t, db, "SELECT id FROM changed")) == 1; noticed == (column == "raw") {
			t.Errorf("a change of %s is noticed: %v", column, noticed)
		}
		execute(t, db, "DELETE FROM changed")
	}
}
