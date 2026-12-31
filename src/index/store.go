package index

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"sync"
	"time"

	"github.com/gofrs/flock"
	_ "modernc.org/sqlite"

	"github.com/jinhuang712/tokenbit/src/adapter"
	"github.com/jinhuang712/tokenbit/src/codex"
	"github.com/jinhuang712/tokenbit/src/meter"
)

var ErrNotIndexed = errors.New("not_indexed")

type Store struct {
	db   *sql.DB
	lock *flock.Flock
	dir  string

	adapterNews chan struct{} // something happened to an adapter, see tellQuotas
	presses     quotaPresses  // on the switches of the quotas, see SwitchQuota

	closeOnce sync.Once
	closeErr  error
}

func (s *Store) Close() error {
	if s == nil {
		return nil
	}
	s.closeOnce.Do(func() {
		var err error
		if s.db != nil {
			err = s.db.Close()
		}
		if s.lock != nil {
			err = errors.Join(err, s.lock.Close())
		}
		s.closeErr = err
	})
	return s.closeErr
}

// Folder is where the index and the settings are.
func Folder() (string, error) {
	if v := os.Getenv("TOKENBIT_DATA_DIR"); v != "" {
		return filepath.Abs(v)
	}
	base, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(base, "Tokenbit"), nil
}

func Open(dir string, writable bool) (*Store, error) {
	path, err := filepath.Abs(filepath.Join(dir, "usage-v3.db"))
	if err != nil {
		return nil, err
	}
	mode := "ro"
	if writable {
		mode = "rwc"
		err = os.MkdirAll(dir, 0700)
	} else {
		err = verifyReadableStore(path)
	}
	if err != nil {
		return nil, err
	}
	db, err := openSQLiteStore(path, mode)
	if err != nil {
		return nil, err
	}
	s := &Store{db: db, dir: dir, adapterNews: make(chan struct{}, 1), presses: quotaPresses{news: make(chan struct{}, 1)}}
	if !writable {
		return s, nil
	}
	if err := s.initWriter(dir); err != nil {
		_ = s.Close()
		return nil, err
	}
	return s, nil
}

func verifyReadableStore(path string) error {
	info, err := os.Stat(path)
	if errors.Is(err, os.ErrNotExist) {
		return ErrNotIndexed
	}
	if err != nil || info.IsDir() {
		return errors.New("index_unavailable")
	}
	return nil
}

const (
	sqliteReadMaxConns  = 4
	sqliteReadIdleConns = 2

	// What a connection keeps of the index in memory, in KiB.
	sqliteReadCache  = 16 << 10
	sqliteWriteCache = 32 << 10 // with less, the first reading is slower
	sqliteRestCache  = 4 << 10
)

func openSQLiteStore(path, mode string) (*sql.DB, error) {
	path = filepath.ToSlash(path)
	if runtime.GOOS == "windows" {
		path = "/" + path
	}
	rawQuery := fmt.Sprintf("mode=ro&_pragma=busy_timeout(5000)&_pragma=query_only(ON)&_pragma=cache_size(-%d)&_pragma=temp_store(MEMORY)", sqliteReadCache)
	if mode == "rwc" {
		// In memory too, since SQLite otherwise keeps what a statement could
		// undo in a file, and writes to it for almost every request.
		rawQuery = fmt.Sprintf("mode=rwc&_txlock=immediate&_pragma=busy_timeout(5000)&_pragma=cache_size(-%d)&_pragma=temp_store(MEMORY)", sqliteWriteCache)
	}
	uri := url.URL{Scheme: "file", Path: path, RawQuery: rawQuery}
	db, err := sql.Open("sqlite", uri.String())
	if err != nil {
		return nil, err
	}
	if mode == "ro" {
		db.SetMaxOpenConns(sqliteReadMaxConns)
		db.SetMaxIdleConns(sqliteReadIdleConns)
	} else {
		db.SetMaxOpenConns(1)
	}
	return db, nil
}

// Rest has the store keep little of the index in memory while nobody looks at
// the figures, until Wake. A writer waits for what it is writing.
func (s *Store) Rest(ctx context.Context) error { return s.keep(ctx, 0, sqliteRestCache) }

// Wake gives the store back what Rest took from it.
func (s *Store) Wake(ctx context.Context) error {
	return s.keep(ctx, sqliteReadIdleConns, sqliteWriteCache)
}

// keep sets how many connections a reader keeps, each with its cache, or how
// large the cache of a writer is, in KiB.
func (s *Store) keep(ctx context.Context, readers, cache int) error {
	if s.lock == nil {
		s.db.SetMaxIdleConns(readers)
		return nil
	}
	_, err := s.db.ExecContext(ctx, fmt.Sprintf("PRAGMA cache_size=-%d", cache))
	return err
}

func (s *Store) initWriter(dir string) error {
	// MyGo can run without its application lock. Guard the specific
	// index before loading any in-memory cursors.
	s.lock = flock.New(filepath.Join(dir, "writer.lock"))
	locked, err := s.lock.TryLock()
	if err != nil || !locked {
		return errors.New("index_locked")
	}
	if _, err = s.db.ExecContext(context.Background(), schema+extSchema+localQuotaSchema); err != nil {
		return err
	}
	if err = s.fillTrend(); err != nil {
		return err
	}
	if err = s.importV2(); err != nil {
		return err
	}
	return s.startSmall()
}

// fillTrend fills the trend of each client once, in an index made before that
// table. Asked first and not as a condition of the statement, which would read
// the whole ledger at every start.
func (s *Store) fillTrend() error {
	ctx := context.Background()
	var filled bool
	if err := s.db.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM client_trend) OR NOT EXISTS(SELECT 1 FROM ledger)").Scan(&filled); err != nil || filled {
		return err
	}
	_, err := s.db.ExecContext(ctx, fillClientTrend)
	return err
}

type streamDiagnostics struct {
	codex.Cursor
	Rejections []meter.LimitRejection `json:"quota_rejections,omitempty"`
}

type stream struct {
	OpenCodeLoginStore            string                 `json:",omitempty"`
	TimingRead                    bool                   `json:",omitempty"`
	OutputRead                    bool                   `json:",omitempty"`
	CodexReplayChecked            bool                   `json:",omitempty"`
	CodexZeroResetChecked         bool                   `json:",omitempty"`
	ClaudeLimitsRead              bool                   `json:",omitempty"`
	Rejections                    []meter.LimitRejection `json:",omitempty"`
	ExtraProfile                  bool
	Profile                       string
	Client                        string
	Cursor                        codex.Cursor
	Size, Modified                int64
	Tail, Head, Signature, FileID string
	Compressed                    bool

	ClaudeRouteRead    bool                       `json:",omitempty"`
	ClaudeRoute        adapter.ClaudeRoute        `json:",omitzero"` // in force where the cursor stands
	ClaudeRouteSummary adapter.ClaudeRouteSummary `json:",omitzero"` // of the whole file
	ClaudeInherited    adapter.ClaudeRoute        `json:",omitzero"` // what a subagent was read with

	// Of a source of an adapter: the last snapshot, and what was handed over.
	Snapshot   string   `json:",omitempty"`
	HandedOver []string `json:",omitempty"`
}

func (s *Store) load(ctx context.Context) (map[string]stream, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT file,state FROM streams")
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	found := make(map[string]stream)
	for rows.Next() {
		var key string
		var data []byte
		var st stream
		if err = rows.Scan(&key, &data); err != nil {
			return nil, err
		}
		if err = json.Unmarshal(data, &st); err != nil {
			return nil, err
		}
		found[key] = st
	}
	return found, rows.Err()
}

type change struct {
	messages []codex.MessageTiming
	key      string
	state    stream
	replace  bool
	events   []meter.Event
	windows  []meter.Sample
}

// ledgerPart is a range of the changed requests, by ID.
type ledgerPart struct{ after, until string }

// ledgerPartSize bounds what one statement writes. SQLite keeps in memory what
// it could undo of it, which was 190 MB for a whole ledger.
const ledgerPartSize = 1000

var projectPartSQL = [...]string{
	"DELETE FROM ledger WHERE id IN (SELECT id FROM changed WHERE id>? AND id<=?)",
	`INSERT INTO ledger SELECT file,id,session,stamp,client,provider,connection,account,project,model,version,
 input,cached,written,output,reasoning,total,comparable,measured,subscription,kind,binding,nano,price,profile,creator,request_account,account_basis
 FROM winners f WHERE f.id IN (SELECT id FROM changed WHERE id>? AND id<=?) AND (f.mirror='' OR NOT EXISTS(
 SELECT 1 FROM links x JOIN links y ON x.uuid=y.uuid JOIN facts c ON c.file=y.file AND c.id=y.id
 WHERE x.file=f.file AND x.id=f.id AND c.client='claude' AND c.session=f.mirror AND c.measured))`,
}

// projectLedger de-duplicates charges before resolving conflicting evidence.
// Measurement selection and account choice are deliberately independent. Each
// request stands by itself, so the ledger can be reckoned in parts. It reports
// whether copies of some request name different routes.
func projectLedger(ctx context.Context, tx *sql.Tx, prefs *meter.Preferences) (rerouted bool, err error) {
	_, err = tx.ExecContext(ctx, "INSERT OR IGNORE INTO changed SELECT id FROM facts WHERE client='opencode' AND mirror!=''")
	if err != nil {
		return false, err
	}
	var part ledgerPart
	for {
		err = tx.QueryRowContext(ctx, "SELECT coalesce(max(id),'') FROM (SELECT id FROM changed WHERE id>? ORDER BY id LIMIT ?)", part.after, ledgerPartSize).Scan(&part.until)
		if err != nil {
			return false, err
		}
		if part.until == "" {
			_, err = tx.ExecContext(ctx, "DELETE FROM changed")
			return rerouted, err
		}
		conflict, err := projectPart(ctx, tx, prefs, part)
		if err != nil {
			return false, err
		}
		rerouted = rerouted || conflict
		part.after = part.until
	}
}

func projectPart(ctx context.Context, tx *sql.Tx, prefs *meter.Preferences, part ledgerPart) (rerouted bool, err error) {
	for _, statement := range projectPartSQL {
		if _, err := tx.ExecContext(ctx, statement, part.after, part.until); err != nil {
			return false, err
		}
	}
	return resolveCopies(ctx, tx, prefs, part)
}

type commitParams struct {
	batch  []change
	state  Status
	prefs  meter.Preferences
	reload bool
}

func (s *Store) commit(ctx context.Context, batch []change, state Status, p meter.Preferences, reload bool) error {
	_, err := s.commitScan(ctx, commitParams{batch: batch, state: state, prefs: p, reload: reload})
	return err
}

// commitScan answers with the use of the connections as it was written.
func (s *Store) commitScan(ctx context.Context, req commitParams) ([]Use, error) {
	var used []Use
	err := s.withWriteTx(ctx, func(tx *sql.Tx) (err error) {
		used, err = executeCommitTx(ctx, tx, req)
		return err
	})
	return used, err
}

func executeCommitTx(ctx context.Context, tx *sql.Tx, req commitParams) ([]Use, error) {
	w, err := newWriter(ctx, tx, req.prefs)
	if err != nil {
		return nil, err
	}
	defer w.close()
	reloaded, err := w.sync(req)
	if err != nil {
		return nil, err
	}
	if err = w.applyAll(req.batch); err != nil {
		return nil, err
	}
	rerouted := false
	if len(req.batch) > 0 || reloaded {
		// Replace the affected projection in the same transaction as the cursor.
		// Keep alternative source rows to allow recovery when a file is rewritten.
		if rerouted, err = projectLedger(ctx, tx, &req.prefs); err != nil {
			return nil, err
		}
	}
	if reloaded || rerouted || w.rerouted || req.dropsUse() {
		used, err := connectionUses(ctx, tx)
		if err != nil {
			return nil, err
		}
		req.state.Used = used.list()
	}
	return req.state.Used, writeObservation(ctx, tx, req.state, req.prefs)
}

// dropsUse reports a commit after which a connection can be out of use, which
// the notes of the scanner do not notice.
func (req commitParams) dropsUse() bool {
	return slices.ContainsFunc(req.batch, func(ch change) bool { return ch.replace }) || hasUnnamedUse(req.state.Used)
}

func writeObservation(ctx context.Context, tx *sql.Tx, state Status, p meter.Preferences) error {
	b, err := json.Marshal(state)
	if err != nil {
		return err
	}
	config, err := json.Marshal(p)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, "UPDATE observation SET revision=revision+1,checked=?,status=?,settings=? WHERE id=1", time.Now().UnixMilli(), b, config)
	return err
}
