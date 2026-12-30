package index

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"time"

	"github.com/jinhuang712/tokenbit/src/adapter"
	"github.com/jinhuang712/tokenbit/src/meter"
)

// What the index keeps of the adapters outside of Tokenbit, beside the requests
// that they counted: what each found last, how each of its sources is doing,
// where to go on in it, and the readings of quotas. No row holds a text of an
// adapter that the sanitizer has not passed.

const extSchema = `
CREATE TABLE IF NOT EXISTS ext_discovery(adapter TEXT PRIMARY KEY,data TEXT NOT NULL,scanned_at INTEGER NOT NULL,last_error TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS ext_sources(adapter TEXT NOT NULL,client TEXT NOT NULL,profile TEXT NOT NULL,status TEXT NOT NULL,
 last_sync INTEGER NOT NULL,last_error TEXT NOT NULL,diagnostics TEXT NOT NULL,PRIMARY KEY(adapter,client,profile));
CREATE TABLE IF NOT EXISTS ext_cursors(adapter TEXT NOT NULL,client TEXT NOT NULL,profile TEXT NOT NULL,mode TEXT NOT NULL,
 snapshot_id TEXT NOT NULL,cursor TEXT NOT NULL,updated_at INTEGER NOT NULL,PRIMARY KEY(adapter,client,profile));
CREATE TABLE IF NOT EXISTS ext_observations(key TEXT PRIMARY KEY,group_key TEXT NOT NULL,adapter TEXT NOT NULL,client TEXT NOT NULL,
 profile TEXT NOT NULL,account TEXT NOT NULL,subscription TEXT NOT NULL,kind TEXT NOT NULL,pool TEXT NOT NULL,as_of INTEGER NOT NULL,
 reset_at INTEGER NOT NULL,data TEXT NOT NULL);
CREATE INDEX IF NOT EXISTS ext_observed ON ext_observations(adapter,as_of);
`

// How a source of an adapter is doing. The words are those of other sources,
// but for one whose adapter is gone.
const (
	extReady      = "ready"
	extRestricted = "restricted"
	extIndexing   = "indexing"
	extDisabled   = "disabled"
	extNotFound   = "not_found"
	extRemoved    = "removed"
)

// extSource names one source: a profile of a client of an adapter.
type extSource struct{ adapter, client, profile string }

// file is the name under which the requests of a source are kept.
func (s extSource) file() string { return "ext:" + s.adapter + ":" + s.client + ":" + s.profile }

// inbox is the name for those that were handed over, so that a snapshot of the
// same source does not take their place.
func (s extSource) inbox() string { return s.file() + "#ingest" }

// windows is the name for the readings of its quotas. Nothing that takes the
// place of its requests ever touches them.
func (s extSource) windows() string {
	return "extwin:" + s.adapter + ":" + s.client + ":" + s.profile
}

func readTx[T any](ctx context.Context, s *Store, read func(*sql.Tx) (T, error)) (T, error) {
	var out T
	err := s.withReadTx(ctx, func(tx *sql.Tx) error {
		var err error
		out, err = read(tx)
		return err
	})
	return out, err
}

func bumpRevision(ctx context.Context, tx *sql.Tx) error {
	_, err := tx.ExecContext(ctx, "UPDATE observation SET revision=revision+1 WHERE id=1")
	return err
}

type extSourceRow struct {
	extSource
	status, code string
	last         time.Time
	diagnostics  extDiagnostics
}

// extSources lists the sources of all adapters. An index that an older version
// wrote has no such table yet.
func extSources(ctx context.Context, tx *sql.Tx) ([]extSourceRow, error) {
	rows, err := tx.QueryContext(ctx, "SELECT adapter,client,profile,status,last_sync,last_error,diagnostics FROM ext_sources ORDER BY adapter,client,profile")
	if isMissingTableError(err, "ext_sources") {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []extSourceRow
	for rows.Next() {
		var row extSourceRow
		var last int64
		var data string
		if err := rows.Scan(&row.adapter, &row.client, &row.profile, &row.status, &last, &row.code, &data); err != nil {
			return nil, err
		}
		row.last, row.diagnostics = stampOf(last), decodeDiagnostics(data)
		out = append(out, row)
	}
	return out, rows.Err()
}

// stampOf reads a time, of which zero is none.
func stampOf(ms int64) time.Time {
	if ms == 0 {
		return time.Time{}
	}
	return time.UnixMilli(ms).UTC()
}

// setExtStatus also forgets the last failure of a source that is gone, which
// would otherwise be shown until somebody reads it again.
func setExtStatus(ctx context.Context, tx *sql.Tx, src extSource, status string) error {
	_, err := tx.ExecContext(ctx, "UPDATE ext_sources SET status=?,last_error=CASE WHEN ?='"+extNotFound+"' THEN '' ELSE last_error END WHERE adapter=? AND client=? AND profile=?",
		status, status, src.adapter, src.client, src.profile)
	return err
}

// adapterStatus says for each adapter of the registry whether it is on. One with
// a damaged entry is off, and only one without an entry is gone.
func adapterStatus(all adapter.Registry) map[string]string {
	state := map[string]string{}
	for _, reg := range all.Adapters {
		state[reg.ID] = extDisabled
		if reg.Enabled {
			state[reg.ID] = extReady
		}
	}
	for _, id := range all.Broken {
		state[id] = extDisabled
	}
	return state
}

// markAdapters brings the index in line with the registry: the sources of an
// adapter that is off or gone are no longer read, and what one that is gone
// once saw is a sign of nothing.
func (s *Store) markAdapters(ctx context.Context, all adapter.Registry) error {
	defer s.tellQuotas()
	state, off := adapterStatus(all), s.clientsOff()
	return s.withWriteTx(ctx, func(tx *sql.Tx) error {
		signs, err := dropSigns(ctx, tx, state)
		if err != nil {
			return err
		}
		sources, err := markSources(ctx, tx, func(row extSourceRow) string {
			if state[row.adapter] == extReady && off(row) {
				return extDisabled
			}
			return row.statusUnder(state[row.adapter])
		})
		if err != nil || !signs && !sources {
			return err
		}
		return bumpRevision(ctx, tx)
	})
}

// clientsOff tells which clients their owner turned off. While nobody can read
// the settings, those that were off stay off.
func (s *Store) clientsOff() func(extSourceRow) bool {
	prefs, err := meter.ReadPreferences(s.dir)
	if err != nil {
		return func(row extSourceRow) bool { return row.status == extDisabled }
	}
	return func(row extSourceRow) bool { return slices.Contains(prefs.Disabled, row.client) }
}

// markSources gives each source the status that it should have, and reports
// whether one had another.
func markSources(ctx context.Context, tx *sql.Tx, want func(extSourceRow) string) (bool, error) {
	known, err := extSources(ctx, tx)
	if err != nil {
		return false, err
	}
	changed := false
	for _, row := range known {
		status := want(row)
		if status == row.status {
			continue
		}
		changed = true
		if err := setExtStatus(ctx, tx, row.extSource, status); err != nil {
			return false, err
		}
	}
	return changed, nil
}

// statusUnder is the status of a source once its adapter is on, off or gone.
func (row extSourceRow) statusUnder(state string) string {
	switch {
	case state != extReady:
		return cmp.Or(state, extRemoved)
	case row.status != extDisabled && row.status != extRemoved:
		return row.status
	case row.diagnostics.Handed:
		return extReady // there is nothing to wait for
	}
	return extIndexing // its next look comes soon
}

// extCursor is where the next reading of a source begins.
type extCursor struct {
	mode, snapshot string
	at             adapter.Cursor
}

func (s *Store) extCursor(ctx context.Context, src extSource) (extCursor, error) {
	return readTx(ctx, s, func(tx *sql.Tx) (extCursor, error) { return readExtCursor(ctx, tx, src) })
}

func readExtCursor(ctx context.Context, tx *sql.Tx, src extSource) (extCursor, error) {
	var c extCursor
	var data string
	err := tx.QueryRowContext(ctx, "SELECT mode,snapshot_id,cursor FROM ext_cursors WHERE adapter=? AND client=? AND profile=?", src.adapter, src.client, src.profile).Scan(&c.mode, &c.snapshot, &data)
	if errors.Is(err, sql.ErrNoRows) {
		return extCursor{}, nil
	}
	if err != nil {
		return c, err
	}
	at, ok := decodeCursor(data)
	if !ok {
		return extCursor{}, nil
	}
	c.at = at
	return c, nil
}

// decodeCursor reads a place that was kept. Without one that can be used, the
// reading begins again, and the same requests replace themselves.
func decodeCursor(data string) (at adapter.Cursor, ok bool) {
	ok = json.Unmarshal([]byte(data), &at) == nil && at.Validate() == nil
	return at, ok
}

func saveExtCursor(ctx context.Context, tx *sql.Tx, src extSource, c extCursor) error {
	data, err := json.Marshal(c.at)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, "INSERT OR REPLACE INTO ext_cursors VALUES(?,?,?,?,?,?,?)", src.adapter, src.client, src.profile, c.mode, c.snapshot, string(data), time.Now().UnixMilli())
	return err
}
