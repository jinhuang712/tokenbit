package index

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"os"
	"reflect"
	"strconv"
	"time"

	"github.com/jinhuang712/tokenbit/src/meter"
)

const (
	// packedKey tells how far Compact has come: the last request that it packed,
	// or one of the other two.
	packedKey   = "facts_packed"
	packedSpare = "spare" // all are packed, and the index has space to give back
	packedAll   = "all"

	packBatch = 500
	// The index is written twice to give its space back: beside itself, and into
	// the write-ahead log.
	vacuumCopies = 2
)

// Compact makes the index of an older version smaller. It takes out of each
// request what the columns say too, and gives the space back. It works in small
// steps beside the rest, and goes on at the next start where it was stopped.
func (s *Store) Compact(ctx context.Context) error {
	for {
		began := time.Now()
		var state string
		err := s.withWriteTx(ctx, func(tx *sql.Tx) (err error) {
			state, err = packSome(ctx, tx)
			return err
		})
		switch {
		case err != nil || state == packedAll:
			return err
		case state == packedSpare:
			return s.giveBack(ctx, freeSpace)
		}
		// The others get as much time as this took.
		if err := waitRetryDelay(ctx, time.Since(began)); err != nil {
			return err
		}
	}
}

// startSmall notes for an index without requests that Compact has nothing to do:
// all that comes is small already.
func (s *Store) startSmall() error {
	_, err := s.db.ExecContext(context.Background(), "INSERT OR IGNORE INTO metadata SELECT ?,? WHERE NOT EXISTS(SELECT 1 FROM facts)", packedKey, packedAll)
	return err
}

// packSome packs the next requests and answers how far it has come.
func packSome(ctx context.Context, tx *sql.Tx) (string, error) {
	var state string
	err := tx.QueryRowContext(ctx, "SELECT coalesce((SELECT value FROM metadata WHERE key=?),'0')", packedKey).Scan(&state)
	if err != nil || state == packedSpare || state == packedAll {
		return state, err
	}
	after, err := strconv.ParseInt(state, 10, 64)
	if err != nil {
		return "", err
	}
	last, err := packAfter(ctx, tx, after)
	if err != nil {
		return "", err
	}
	state = packedSpare
	if last > after {
		state = strconv.FormatInt(last, 10)
	}
	return state, notePacked(ctx, tx, state)
}

type execer interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

func notePacked(ctx context.Context, db execer, state string) error {
	_, err := db.ExecContext(ctx, "INSERT OR REPLACE INTO metadata VALUES(?,?)", packedKey, state)
	return err
}

// packAfter answers with the last request that it has looked at.
func packAfter(ctx context.Context, tx *sql.Tx, after int64) (int64, error) {
	packed := map[int64][]byte{}
	rows, err := tx.QueryContext(ctx, "SELECT rowid,"+storedColumns+" FROM facts WHERE rowid>? ORDER BY rowid LIMIT ?", after, packBatch)
	if err != nil {
		return after, err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var stored storedEvent
		if err := rows.Scan(append([]any{&after}, stored.places()...)...); err != nil {
			return after, err
		}
		if raw, ok := repack(stored); ok {
			packed[after] = raw
		}
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return after, err
	}
	for rowid, raw := range packed {
		if _, err := tx.ExecContext(ctx, "UPDATE facts SET raw=? WHERE rowid=?", raw, rowid); err != nil {
			return after, err
		}
	}
	return after, nil
}

// repack makes the raw of a request smaller, and only where the same request
// comes out of it again. The log that it was read from may be long gone.
func repack(stored storedEvent) ([]byte, bool) {
	whole, err := stored.event()
	if err != nil || !knownFields(stored.raw) {
		return nil, false
	}
	raw, err := packEvent(whole)
	if err != nil || len(raw) >= len(stored.raw) {
		return nil, false
	}
	stored.raw = raw
	again, err := stored.event()
	return raw, err == nil && reflect.DeepEqual(whole, again)
}

// knownFields reports that raw has nothing which this version would drop.
func knownFields(raw []byte) bool {
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	return d.Decode(&meter.Event{}) == nil
}

// giveBack writes the index anew without its gaps. Where the disk has no room
// for that, a later start tries again.
func (s *Store) giveBack(ctx context.Context, room func(dir string) (uint64, error)) error {
	conn, err := s.db.Conn(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = conn.Close() }()
	var size uint64
	if err := conn.QueryRowContext(ctx, "SELECT page_count*page_size FROM pragma_page_count,pragma_page_size").Scan(&size); err != nil {
		return err
	}
	for _, dir := range []string{s.dir, os.TempDir()} {
		if free, err := room(dir); err != nil || free < vacuumCopies*size {
			return err
		}
	}
	// A writer keeps what it needs for a while in memory. Here that is all there is.
	if _, err := conn.ExecContext(ctx, "PRAGMA temp_store=FILE"); err != nil {
		return err
	}
	defer func() { _, _ = conn.ExecContext(context.WithoutCancel(ctx), "PRAGMA temp_store=MEMORY") }()
	if _, err := conn.ExecContext(ctx, "VACUUM"); err != nil {
		return err
	}
	if err := notePacked(ctx, conn, packedAll); err != nil {
		return err
	}
	_, err = conn.ExecContext(ctx, "PRAGMA wal_checkpoint(TRUNCATE)")
	return err
}
