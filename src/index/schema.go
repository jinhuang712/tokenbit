package index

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
DROP INDEX IF EXISTS by_stamp; -- of older versions, as those below; no query uses them
CREATE TABLE IF NOT EXISTS links(file TEXT,id TEXT,uuid TEXT,PRIMARY KEY(file,id,uuid)) WITHOUT ROWID;
CREATE INDEX IF NOT EXISTS by_link ON links(uuid,id);
DROP INDEX IF EXISTS by_link_id;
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
-- Not where raw alone changes, as in Compact: every request would be reckoned again.
DROP TRIGGER IF EXISTS changed_update;
CREATE TRIGGER IF NOT EXISTS changed_fact AFTER UPDATE OF session,stamp,revised,client,provider,connection,account,project,model,version,
 input,cached,written,output,reasoning,total,comparable,measured,subscription,kind,binding,nano,price,mirror,profile,creator,request_account,account_basis
 ON facts BEGIN INSERT INTO changed VALUES(new.id) ON CONFLICT(id) DO NOTHING; END;
CREATE TABLE IF NOT EXISTS ledger AS SELECT file,id,session,stamp,client,provider,connection,account,project,model,version,
 input,cached,written,output,reasoning,total,comparable,measured,subscription,kind,binding,nano,price,profile,creator,request_account,account_basis FROM facts LIMIT 0;
CREATE INDEX IF NOT EXISTS ledger_account ON ledger(account,stamp);
CREATE INDEX IF NOT EXISTS ledger_profile ON ledger(profile,stamp);
CREATE UNIQUE INDEX IF NOT EXISTS ledger_key ON ledger(id);
CREATE INDEX IF NOT EXISTS ledger_time ON ledger(stamp);
CREATE INDEX IF NOT EXISTS ledger_session ON ledger(session,stamp);
-- Over an expression, so that no query by client takes it for its own.
CREATE INDEX IF NOT EXISTS ledger_use ON ledger(client||'|'||connection,stamp DESC);
-- Few requests name who pays. A query has to repeat the condition to use it.
CREATE INDEX IF NOT EXISTS ledger_paid_by ON ledger(subscription,stamp DESC) WHERE subscription NOT IN ('','unknown');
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
