package adapter

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	_ "modernc.org/sqlite"

	"github.com/jinhuang712/tokenbit/internal/meter"
)

var (
	errUnstableDB = errors.New("database snapshot changed")
	errDBSchema   = errors.New("unsupported database schema")
)

// Database reads a snapshot of one external database and its WAL. SQLite only
// sees the private files, so even WAL recovery cannot create a source sidecar.
func Database(ctx context.Context, client, path string) (meter.Batch, error) {
	if client != "opencode" && client != "antigravity" && client != "antigravity-cli" {
		return meter.Batch{}, errDBSchema
	}
	var batch meter.Batch
	err := withSnapshot(ctx, path, func(db *sql.DB) error {
		var err error
		if client == "opencode" {
			batch, err = openCodeDatabase(ctx, db)
		} else {
			batch, err = antigravityDatabase(ctx, db, client, path)
		}
		if err != nil && !errors.Is(err, errDBSchema) {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return errors.New("query database snapshot")
		}
		return err
	})
	if err != nil && !errors.Is(err, errDBSchema) {
		return meter.Batch{}, err
	}
	return batch, err
}

func withSnapshot(ctx context.Context, path string, read func(*sql.DB) error) error {
	dir, err := os.MkdirTemp("", "tokenbit-db-")
	if err != nil {
		return errors.New("create database snapshot directory")
	}
	defer os.RemoveAll(dir)
	snapshot := filepath.Join(dir, "snapshot.db")
	if err := snapshotDB(ctx, path, snapshot); err != nil {
		return err
	}
	uri := &url.URL{Scheme: "file", Path: filepath.ToSlash(snapshot)}
	if !strings.HasPrefix(uri.Path, "/") {
		uri.Path = "/" + uri.Path
	}
	uri.RawQuery = "mode=ro&_pragma=trusted_schema(0)"
	db, err := sql.Open("sqlite", uri.String())
	if err != nil {
		return errors.New("open database snapshot")
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	return read(db)
}

type dbFile struct {
	file    *os.File
	info    os.FileInfo
	changed int64
	samples []byte
}

func sampleDBFile(file *os.File, size int64) ([]byte, error) {
	const sampleSize = 512
	const sampleCount = 9
	if size <= sampleSize*sampleCount {
		buf := make([]byte, size)
		_, err := file.ReadAt(buf, 0)
		return buf, err
	}
	// Include the file header and interior ranges. WAL reuse can change
	// frames while leaving the physical tail and file size unchanged.
	buf := make([]byte, sampleSize*sampleCount)
	last := size - sampleSize
	for i := range int64(sampleCount) {
		offset := last/(sampleCount-1)*i + last%(sampleCount-1)*i/(sampleCount-1)
		if _, err := file.ReadAt(buf[i*sampleSize:(i+1)*sampleSize], offset); err != nil {
			return nil, err
		}
	}
	return buf, nil
}

func sameDBFile(a, b os.FileInfo) bool {
	return os.SameFile(a, b) && a.Size() == b.Size() && a.ModTime().Equal(b.ModTime())
}

func openDBFile(path string) (dbFile, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return dbFile{}, err
	}
	if !info.Mode().IsRegular() {
		return dbFile{}, errUnstableDB
	}
	f, err := openDBSource(path)
	if err != nil {
		return dbFile{}, err
	}
	opened, err := f.Stat()
	if err != nil || !opened.Mode().IsRegular() || !sameDBFile(info, opened) {
		f.Close()
		return dbFile{}, errUnstableDB
	}
	changed, err := dbChangeTime(f)
	if err != nil {
		f.Close()
		return dbFile{}, errUnstableDB
	}
	samples, err := sampleDBFile(f, opened.Size())
	if err != nil {
		f.Close()
		return dbFile{}, errUnstableDB
	}
	return dbFile{file: f, info: opened, changed: changed, samples: samples}, nil
}

func (f dbFile) stable(path string) bool {
	info, err := os.Lstat(path)
	if f.file == nil {
		return errors.Is(err, os.ErrNotExist)
	}
	if err != nil || !sameDBFile(info, f.info) {
		return false
	}
	current, err := f.file.Stat()
	if err != nil || !sameDBFile(current, f.info) {
		return false
	}
	samples, err := sampleDBFile(f.file, info.Size())
	changed, stampErr := dbChangeTime(f.file)
	return err == nil && stampErr == nil && changed == f.changed && bytes.Equal(f.samples, samples)
}

func (f dbFile) matchesCopy(path string) bool {
	copy, err := os.Open(path)
	if err != nil {
		return false
	}
	defer copy.Close()
	info, err := copy.Stat()
	if err != nil || info.Size() != f.info.Size() {
		return false
	}
	samples, err := sampleDBFile(copy, info.Size())
	return err == nil && bytes.Equal(samples, f.samples)
}

var dbSnapshotSuffixes = [2]string{"", "-wal"}

func hasRollbackJournal(path string) bool {
	_, err := os.Lstat(path + "-journal")
	return !errors.Is(err, os.ErrNotExist)
}

func snapshotDB(ctx context.Context, path, dest string) error {
	// A rollback journal can indicate uncommitted changes to the main file.
	// WAL databases keep those changes in their WAL instead.
	if hasRollbackJournal(path) {
		return errUnstableDB
	}
	files, err := openSnapshotPair(path)
	if err != nil {
		return err
	}
	defer closeSnapshotPair(files)
	if err := copySnapshotPair(ctx, files, dest); err != nil {
		return err
	}
	if hasRollbackJournal(path) || !verifySnapshotPair(files, path) {
		return errUnstableDB
	}
	return nil
}

func openSnapshotPair(path string) ([2]dbFile, error) {
	var files [2]dbFile
	for i, suffix := range dbSnapshotSuffixes {
		f, err := openDBFile(path + suffix)
		if err != nil {
			if i != 0 && errors.Is(err, os.ErrNotExist) {
				continue
			}
			closeSnapshotPair(files)
			return [2]dbFile{}, fmt.Errorf("read database file %d: %w", i, errUnstableDB)
		}
		files[i] = f
	}
	return files, nil
}

func closeSnapshotPair(files [2]dbFile) {
	for _, f := range files {
		if f.file != nil {
			_ = f.file.Close()
		}
	}
}

func copySnapshotPair(ctx context.Context, files [2]dbFile, dest string) error {
	for i, suffix := range dbSnapshotSuffixes {
		f := files[i]
		if f.file == nil {
			continue
		}
		if err := copyDBFile(ctx, f, dest+suffix); err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return errors.New("copy database snapshot")
		}
		if !f.matchesCopy(dest + suffix) {
			return errUnstableDB
		}
	}
	return nil
}

func verifySnapshotPair(files [2]dbFile, path string) bool {
	for i, suffix := range dbSnapshotSuffixes {
		if !files[i].stable(path + suffix) {
			return false
		}
	}
	return true
}

type dbCopyReader struct {
	ctx context.Context
	io.Reader
}

func (r dbCopyReader) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.Reader.Read(p)
}

func copyDBFile(ctx context.Context, src dbFile, dest string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if cloneDBFile(src.file, dest) {
		return os.Chmod(dest, 0600)
	}
	out, err := os.OpenFile(dest, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	_, err = io.CopyN(out, dbCopyReader{ctx, src.file}, src.info.Size())
	return errors.Join(err, out.Close())
}

func dbColumns(ctx context.Context, db *sql.DB, table string) (map[string]bool, error) {
	rows, err := db.QueryContext(ctx, "SELECT name FROM pragma_table_info(?)", table)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	cols := make(map[string]bool)
	for rows.Next() {
		var column string
		if err := rows.Scan(&column); err != nil {
			return nil, err
		}
		cols[column] = true
	}
	return cols, rows.Err()
}

func dbHasCols(cols map[string]bool, needed ...string) bool {
	for _, col := range needed {
		if !cols[col] {
			return false
		}
	}
	return true
}
