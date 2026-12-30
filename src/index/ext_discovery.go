package index

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"time"

	"github.com/jinhuang712/tokenbit/src/adapter"
)

// What an adapter found last. Only its next look changes that, and only the end
// of the adapter takes it away.

type extDiscoveryRow struct {
	adapter string
	grant   string
	install string
	found   adapter.DiscoveryResult
	scanned time.Time
	code    string
}

type storedDiscovery struct {
	adapter.DiscoveryResult
	Grant   string `json:"grant,omitempty"`
	Install string `json:"install,omitempty"`
}

func extDiscoveries(ctx context.Context, tx *sql.Tx) ([]extDiscoveryRow, error) {
	rows, err := tx.QueryContext(ctx, "SELECT adapter,data,scanned_at,last_error FROM ext_discovery ORDER BY adapter")
	if isMissingTableError(err, "ext_discovery") {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []extDiscoveryRow
	for rows.Next() {
		var row extDiscoveryRow
		var scanned int64
		var data string
		if err := rows.Scan(&row.adapter, &data, &scanned, &row.code); err != nil {
			return nil, err
		}
		var stored storedDiscovery
		if json.Unmarshal([]byte(data), &stored) == nil {
			row.found, row.grant, row.install = stored.DiscoveryResult, stored.Grant, stored.Install
		}
		row.scanned = stampOf(scanned)
		out = append(out, row)
	}
	return out, rows.Err()
}

// saveDiscovery keeps what an adapter found, and marks the sources that it no
// longer finds. What was read from them stays, but not why that failed.
func (s *Store) saveDiscovery(ctx context.Context, reg adapter.RegisteredAdapter, found adapter.DiscoveryResult) error {
	data, err := json.Marshal(storedDiscovery{DiscoveryResult: found, Grant: grantOf(reg), Install: installOf(reg)})
	if err != nil {
		return err
	}
	id := reg.ID
	return s.withWriteTx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `INSERT INTO ext_discovery VALUES(?,?,?,'')
 ON CONFLICT(adapter) DO UPDATE SET data=excluded.data,scanned_at=excluded.scanned_at,last_error=''`, id, string(data), time.Now().UnixMilli()); err != nil {
			return err
		}
		_, err := markSources(ctx, tx, func(row extSourceRow) string {
			if row.adapter != id || row.diagnostics.Handed || row.foundIn(found) {
				return row.status
			}
			return extNotFound
		})
		if err != nil {
			return err
		}
		return bumpRevision(ctx, tx)
	})
}

func (row extSourceRow) foundIn(found adapter.DiscoveryResult) bool {
	return slices.ContainsFunc(found.Profiles, func(p adapter.ProfileDiscovery) bool { return p.Client == row.client && p.Profile == row.profile })
}

// forgetDiscovery is for an adapter that never looks. An earlier version of it
// may have, and nobody would ever correct what that one left.
func (s *Store) forgetDiscovery(ctx context.Context, id string) error {
	return s.withWriteTx(ctx, func(tx *sql.Tx) error {
		looks, err := tx.ExecContext(ctx, "DELETE FROM ext_discovery WHERE adapter=?", id)
		if err != nil {
			return err
		}
		sources, err := tx.ExecContext(ctx, "UPDATE ext_sources SET status=?,last_error='' WHERE adapter=? AND status IN (?,?,?)",
			extReady, id, extIndexing, extNotFound, extRestricted)
		if err != nil {
			return err
		}
		a, errA := looks.RowsAffected()
		b, errB := sources.RowsAffected()
		if errors.Join(errA, errB) != nil || a+b > 0 {
			return errors.Join(errA, errB, bumpRevision(ctx, tx))
		}
		return nil
	})
}

// saveDiscoveryError keeps why an adapter could not look, and what it found
// before.
func (s *Store) saveDiscoveryError(ctx context.Context, id, code string) error {
	return s.withWriteTx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `INSERT INTO ext_discovery VALUES(?,'{}',0,?)
 ON CONFLICT(adapter) DO UPDATE SET last_error=excluded.last_error`, id, code); err != nil {
			return err
		}
		return bumpRevision(ctx, tx)
	})
}

// dropSigns forgets what adapters found that are no longer registered.
func dropSigns(ctx context.Context, tx *sql.Tx, state map[string]string) (bool, error) {
	list, err := extDiscoveries(ctx, tx)
	if err != nil {
		return false, err
	}
	dropped := false
	for _, d := range list {
		if state[d.adapter] != "" {
			continue
		}
		dropped = true
		for _, forget := range []string{"DELETE FROM ext_discovery WHERE adapter=?", "DELETE FROM ext_local_quota WHERE adapter=?"} {
			if _, err := tx.ExecContext(ctx, forget, d.adapter); err != nil {
				return false, err
			}
		}
	}
	return dropped, nil
}
