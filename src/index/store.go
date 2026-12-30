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
	return s.importV2()
}

// The write-ahead log keeps the index whole without a flush for each commit.
// A commit that a power cut takes away is read from the logs again, since the
// place in them goes with it. The log grows to 64 MB before it is taken into
// the index, since that waits for the disk: at the usual 4 MB it was nine tenths
// of the first reading on a build machine with Windows, 70 seconds instead of 20.
const schema = `
PRAGMA journal_mode=WAL;
PRAGMA synchronous=NORMAL;
PRAGMA journal_size_limit=8388608;
PRAGMA wal_autocheckpoint=16384;
BEGIN IMMEDIATE;
CREATE TABLE IF NOT EXISTS metadata(key TEXT PRIMARY KEY,value TEXT);
CREATE TABLE IF NOT EXISTS streams(file TEXT PRIMARY KEY,client TEXT,session TEXT,state BLOB,diagnostics BLOB);
CREATE INDEX IF NOT EXISTS stream_session ON streams(session);
CREATE TABLE IF NOT EXISTS facts(
 file TEXT NOT NULL, id TEXT NOT NULL, session TEXT NOT NULL, stamp INTEGER NOT NULL, revised INTEGER NOT NULL,
 client TEXT, provider TEXT, connection TEXT, account TEXT, project TEXT, model TEXT, version TEXT,
 input INTEGER, cached INTEGER, written INTEGER, output INTEGER, reasoning INTEGER, total INTEGER,
 comparable INTEGER, measured INTEGER, subscription TEXT, kind TEXT, binding TEXT, nano INTEGER, price TEXT,
 mirror TEXT, raw BLOB NOT NULL,profile TEXT NOT NULL,creator TEXT NOT NULL,request_account TEXT NOT NULL,account_basis TEXT NOT NULL, PRIMARY KEY(file,id)
);
CREATE INDEX IF NOT EXISTS by_id ON facts(id,measured DESC,comparable DESC,revised DESC,file);
CREATE INDEX IF NOT EXISTS by_session ON facts(session,stamp);
CREATE INDEX IF NOT EXISTS by_stamp ON facts(stamp);
CREATE TABLE IF NOT EXISTS links(file TEXT,id TEXT,uuid TEXT,PRIMARY KEY(file,id,uuid)) WITHOUT ROWID;
CREATE INDEX IF NOT EXISTS by_link ON links(uuid,id);
CREATE INDEX IF NOT EXISTS by_link_id ON links(id,uuid);
CREATE TABLE IF NOT EXISTS windows(file TEXT,scope TEXT,stamp INTEGER,sample BLOB,PRIMARY KEY(file,scope,stamp)) WITHOUT ROWID;
CREATE INDEX IF NOT EXISTS recent_limits ON windows(scope,stamp DESC);
CREATE INDEX IF NOT EXISTS limits_by_time ON windows(stamp DESC);
-- Timings are evidence, never ledger entries. Keep original charge IDs so
-- deduplication, rebinding and source replacement apply on the next query.
CREATE TABLE IF NOT EXISTS request_times(
 file TEXT NOT NULL,id TEXT NOT NULL,turn TEXT NOT NULL,elapsed INTEGER,first_ms INTEGER,
 PRIMARY KEY(file,id)) WITHOUT ROWID;
CREATE INDEX IF NOT EXISTS by_turn ON request_times(turn) WHERE turn!='';
CREATE TABLE IF NOT EXISTS message_times(
 file TEXT NOT NULL,item TEXT NOT NULL,turn TEXT NOT NULL,model TEXT NOT NULL,stamp INTEGER NOT NULL,
 phase TEXT NOT NULL,tokens INTEGER NOT NULL,elapsed INTEGER NOT NULL,conflict INTEGER NOT NULL,
 PRIMARY KEY(file,item)) WITHOUT ROWID;
CREATE INDEX IF NOT EXISTS by_item ON message_times(item);
CREATE INDEX IF NOT EXISTS message_time ON message_times(stamp);
CREATE TABLE IF NOT EXISTS output_times(file TEXT NOT NULL,id TEXT NOT NULL,ms INTEGER NOT NULL,PRIMARY KEY(file,id)) WITHOUT ROWID;
CREATE TABLE IF NOT EXISTS muted(key TEXT PRIMARY KEY,reason TEXT,expires INTEGER);
-- What adapters said about their clients and subscriptions. It stays when an
-- adapter goes, since the requests that it counted stay too.
CREATE TABLE IF NOT EXISTS ext_catalog(id TEXT PRIMARY KEY,kind TEXT NOT NULL,adapter TEXT NOT NULL,data TEXT NOT NULL,updated_at INTEGER NOT NULL);
CREATE TABLE IF NOT EXISTS observation(id INTEGER PRIMARY KEY CHECK(id=1),revision INTEGER,checked INTEGER,status BLOB,settings BLOB);
INSERT OR IGNORE INTO observation VALUES(1,0,0,'{}','{}');
CREATE VIEW IF NOT EXISTS winners AS SELECT f.* FROM facts f WHERE f.rowid=(
 SELECT a.rowid FROM facts a WHERE a.id=f.id ORDER BY measured DESC,comparable DESC,revised DESC,file LIMIT 1);

CREATE INDEX IF NOT EXISTS mirror_facts ON facts(id) WHERE client='opencode' AND mirror!='';
CREATE TABLE IF NOT EXISTS changed(id TEXT PRIMARY KEY) WITHOUT ROWID;
CREATE TRIGGER IF NOT EXISTS changed_insert AFTER INSERT ON facts BEGIN INSERT INTO changed VALUES(new.id) ON CONFLICT(id) DO NOTHING; END;
CREATE TRIGGER IF NOT EXISTS changed_delete AFTER DELETE ON facts BEGIN INSERT INTO changed VALUES(old.id) ON CONFLICT(id) DO NOTHING; END;
CREATE TRIGGER IF NOT EXISTS changed_update AFTER UPDATE ON facts BEGIN INSERT INTO changed VALUES(new.id) ON CONFLICT(id) DO NOTHING; END;
CREATE TABLE IF NOT EXISTS ledger AS SELECT file,id,session,stamp,client,provider,connection,account,project,model,version,
 input,cached,written,output,reasoning,total,comparable,measured,subscription,kind,binding,nano,price,profile,creator,request_account,account_basis FROM facts LIMIT 0;
CREATE INDEX IF NOT EXISTS ledger_account ON ledger(account,stamp);
CREATE INDEX IF NOT EXISTS ledger_profile ON ledger(profile,stamp);
CREATE UNIQUE INDEX IF NOT EXISTS ledger_key ON ledger(id);
CREATE INDEX IF NOT EXISTS ledger_time ON ledger(stamp);
CREATE INDEX IF NOT EXISTS ledger_session ON ledger(session,stamp);
-- Over an expression, so that no query by client takes it for its own.
CREATE INDEX IF NOT EXISTS ledger_use ON ledger(client||'|'||connection,stamp DESC);
-- UTC quarter hours preserve half-hour and quarter-hour local time zones.
CREATE TABLE IF NOT EXISTS trend(stamp INTEGER PRIMARY KEY, total INTEGER NOT NULL);
CREATE TRIGGER IF NOT EXISTS trend_add AFTER INSERT ON ledger BEGIN
 INSERT INTO trend VALUES(new.stamp/900000*900000,new.total)
 ON CONFLICT(stamp) DO UPDATE SET total=total+excluded.total;
END;
CREATE TRIGGER IF NOT EXISTS trend_remove AFTER DELETE ON ledger BEGIN
 UPDATE trend SET total=total-old.total WHERE stamp=old.stamp/900000*900000;
END;
-- The same quarter hours for each client. trend stays for builds that read it.
CREATE TABLE IF NOT EXISTS client_trend(stamp INTEGER NOT NULL, client TEXT NOT NULL, total INTEGER NOT NULL, PRIMARY KEY(stamp,client)) WITHOUT ROWID;
CREATE TRIGGER IF NOT EXISTS client_trend_add AFTER INSERT ON ledger BEGIN
 INSERT INTO client_trend VALUES(new.stamp/900000*900000,coalesce(new.client,''),new.total)
 ON CONFLICT(stamp,client) DO UPDATE SET total=total+excluded.total;
END;
CREATE TRIGGER IF NOT EXISTS client_trend_remove AFTER DELETE ON ledger BEGIN
 UPDATE client_trend SET total=total-old.total WHERE stamp=old.stamp/900000*900000 AND client=coalesce(old.client,'');
END;
COMMIT;`

const fillClientTrend = "INSERT INTO client_trend SELECT stamp/900000*900000,coalesce(client,''),sum(total) FROM ledger GROUP BY 1,2"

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
