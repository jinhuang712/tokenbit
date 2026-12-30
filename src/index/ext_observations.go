package index

import (
	"context"
	"database/sql"
	"encoding/json"
	"time"

	"github.com/jinhuang712/tokenbit/src/meter"
)

const (
	maxExtObservations = 5000 // of one adapter

	// maxExtAhead is how far ahead of the clock a reading may be, as in the
	// sanitizer. One further ahead is from when the clock was wrong.
	maxExtAhead = 10 * time.Minute
)

// saveObservations keeps the latest reading up to each reset. The windows go to
// the readings that every forecast rests on, too.
func (w *writer) saveObservations(file string, list []meter.Observation) error {
	for _, o := range list {
		if sample, ok := o.ToSample(); ok {
			if err := w.sample(file, sample); err != nil {
				return err
			}
		}
		if err := w.saveObservation(o); err != nil {
			return err
		}
	}
	if len(list) == 0 {
		return nil
	}
	_, err := w.tx.ExecContext(w.ctx, `DELETE FROM ext_observations WHERE key IN (
 SELECT key FROM ext_observations WHERE adapter=? ORDER BY as_of DESC,key LIMIT -1 OFFSET ?)`, list[0].Adapter, maxExtObservations)
	return err
}

// saveObservation takes a reading in the place of an older one. One of a time
// that has yet to come gives way to any other: no later one could replace it
// otherwise.
func (w *writer) saveObservation(o meter.Observation) error {
	data, err := json.Marshal(o)
	if err != nil {
		return err
	}
	var reset int64
	if !o.Reset.IsZero() {
		reset = o.Reset.UnixMilli()
	}
	_, err = w.tx.ExecContext(w.ctx, `INSERT INTO ext_observations VALUES(?,?,?,?,?,?,?,?,?,?,?,?)
 ON CONFLICT(key) DO UPDATE SET client=excluded.client,profile=excluded.profile,as_of=excluded.as_of,data=excluded.data WHERE excluded.as_of>=ext_observations.as_of OR ext_observations.as_of>?`,
		o.Key(), o.Group(), o.Adapter, o.Client, o.Profile, o.Account, o.Subscription, string(o.Kind), o.Pool, o.AsOf.UnixMilli(), reset, string(data),
		time.Now().Add(maxExtAhead).UnixMilli())
	return err
}

// ExtObservations lists the latest readings of quotas that adapters gave, the
// newest first.
func (s *Store) ExtObservations(ctx context.Context) ([]meter.Observation, error) {
	return readTx(ctx, s, func(tx *sql.Tx) ([]meter.Observation, error) {
		return readObservations(ctx, tx, "SELECT data,as_of FROM ext_observations ORDER BY as_of DESC,key")
	})
}

// readObservations takes the readings from a query for them and their times. An
// index that an older version wrote has none.
func readObservations(ctx context.Context, tx *sql.Tx, query string, args ...any) ([]meter.Observation, error) {
	rows, err := tx.QueryContext(ctx, query, args...)
	if isMissingTableError(err, "ext_observations") {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []meter.Observation
	for rows.Next() {
		var data string
		var at int64
		if err := rows.Scan(&data, &at); err != nil {
			return nil, err
		}
		out = appendDecoded(out, data)
	}
	return out, rows.Err()
}
