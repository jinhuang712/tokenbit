package index

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"github.com/jinhuang712/tokenbit/src/meter"
)

// The catalog names the clients and subscriptions of every adapter that was
// ever here. The built-in part is code; the index keeps the rest.

// ErrCatalog reports a description that no adapter can have.
var ErrCatalog = errors.New("invalid_catalog")

const (
	catalogClient       = "client"
	catalogProvider     = "provider"
	catalogSubscription = "subscription"
	catalogCandidate    = "candidate"

	maxCatalogRows = 256 // of one adapter, those of its earlier versions included
)

// builtinCatalog answers where no index was asked.
var builtinCatalog = meter.BuiltinCatalog()

// catalogRow is one entry of the catalog. The names of a client and of a
// subscription can be the same, so the ID of a row holds the kind as well.
type catalogRow struct {
	id, kind string
	data     []byte
}

// SaveCatalog keeps what an adapter says about itself, as far as it may say it.
// An entry that the adapter no longer names stays, for the requests that are on
// record, until newer ones need its place. Its rules for candidates are those of
// now.
func (s *Store) SaveCatalog(ctx context.Context, adapter string, c meter.Catalog) error {
	if !meter.ValidExtSegment(adapter) {
		return ErrCatalog
	}
	rows, err := catalogRows(c.Extension(adapter))
	if err != nil {
		return err
	}
	return s.withWriteTx(ctx, func(tx *sql.Tx) error {
		return saveCatalogTx(ctx, tx, adapter, rows)
	})
}

func saveCatalogTx(ctx context.Context, tx *sql.Tx, adapter string, rows []catalogRow) error {
	if _, err := tx.ExecContext(ctx, "DELETE FROM ext_catalog WHERE adapter=? AND kind=?", adapter, catalogCandidate); err != nil {
		return err
	}
	// Later than everything before it, whatever the clock says.
	now := time.Now().UnixMilli()
	if err := tx.QueryRowContext(ctx, "SELECT max(?,coalesce(max(updated_at)+1,0)) FROM ext_catalog WHERE adapter=?", now, adapter).Scan(&now); err != nil {
		return err
	}
	if err := upsertCatalogRows(ctx, tx, adapter, rows, now); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM ext_catalog WHERE id IN (
 SELECT id FROM ext_catalog WHERE adapter=? ORDER BY updated_at DESC,rowid DESC LIMIT -1 OFFSET ?)`, adapter, maxCatalogRows); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, "UPDATE observation SET revision=revision+1 WHERE id=1")
	return err
}

func upsertCatalogRows(ctx context.Context, tx *sql.Tx, adapter string, rows []catalogRow, now int64) error {
	for _, row := range rows {
		if _, err := tx.ExecContext(ctx, `INSERT INTO ext_catalog VALUES(?,?,?,?,?)
 ON CONFLICT(id) DO UPDATE SET data=excluded.data,updated_at=excluded.updated_at`, row.id, row.kind, adapter, string(row.data), now); err != nil {
			return err
		}
	}
	return nil
}

func catalogRows(c meter.Catalog) ([]catalogRow, error) {
	var rows []catalogRow
	var failed error
	add := func(kind, id string, entry any) {
		data, err := json.Marshal(entry)
		failed = errors.Join(failed, err)
		rows = append(rows, catalogRow{id: kind + ":" + id, kind: kind, data: data})
	}
	for _, d := range c.Clients {
		add(catalogClient, d.ID, d)
	}
	for _, d := range c.Providers {
		add(catalogProvider, d.ID, d)
	}
	for _, d := range c.Subscriptions {
		add(catalogSubscription, d.ID, d)
	}
	for _, rule := range c.Candidates {
		add(catalogCandidate, rule.Adapter+"|"+rule.Client+"|"+rule.Connection, rule)
	}
	if len(rows) > maxCatalogRows {
		return nil, ErrCatalog
	}
	return rows, failed
}

// Catalog is the built-in catalog with what the adapters said.
func (s *Store) Catalog(ctx context.Context) (meter.Catalog, error) {
	var c meter.Catalog
	err := s.withReadTx(ctx, func(tx *sql.Tx) error {
		var err error
		c, err = loadCatalog(ctx, tx)
		return err
	})
	return c, err
}

// loadCatalog reads it for a query. An index that an older version wrote has no
// such table yet, and a broken row only costs a name.
func loadCatalog(ctx context.Context, tx *sql.Tx) (meter.Catalog, error) {
	var saved meter.Catalog
	rows, err := tx.QueryContext(ctx, "SELECT kind,data FROM ext_catalog ORDER BY adapter,rowid")
	if isMissingTableError(err, "ext_catalog") {
		return meter.BuiltinCatalog(), nil
	}
	if err != nil {
		return saved, err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var kind, data string
		if err := rows.Scan(&kind, &data); err != nil {
			return saved, err
		}
		switch kind {
		case catalogClient:
			saved.Clients = appendDecoded(saved.Clients, data)
		case catalogProvider:
			saved.Providers = appendDecoded(saved.Providers, data)
		case catalogSubscription:
			saved.Subscriptions = appendDecoded(saved.Subscriptions, data)
		case catalogCandidate:
			saved.Candidates = appendDecoded(saved.Candidates, data)
		}
	}
	return meter.BuiltinCatalog().Merge(saved), rows.Err()
}

func appendDecoded[T any](list []T, data string) []T {
	var one T
	if json.Unmarshal([]byte(data), &one) != nil {
		return list
	}
	return append(list, one)
}
