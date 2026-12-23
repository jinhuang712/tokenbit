package index

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

type stubSQLiteError struct {
	code int
	msg  string
}

func (e stubSQLiteError) Error() string { return e.msg }
func (e stubSQLiteError) Code() int     { return e.code }

func TestRetryBusyRetriesTransientErrorsAndHonorsCancel(t *testing.T) {
	attempts := 0
	err := retryBusy(t.Context(), func() error {
		attempts++
		if attempts < 3 {
			return stubSQLiteError{code: 517, msg: "SQLITE_BUSY_SNAPSHOT"}
		}
		return nil
	})
	if err != nil || attempts != 3 {
		t.Fatalf("expected success on attempt 3, got attempts=%d err=%v", attempts, err)
	}
	nonBusy := errors.New("fatal")
	attempts = 0
	if err := retryBusy(t.Context(), func() error { attempts++; return nonBusy }); !errors.Is(err, nonBusy) || attempts != 1 {
		t.Fatalf("non-busy error retried: attempts=%d err=%v", attempts, err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := retryBusy(ctx, func() error { return nil }); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v", err)
	}
}

func TestStoreCloseIdempotentAndReadOnlyGuards(t *testing.T) {
	var nilStore *Store
	if err := nilStore.Close(); err != nil {
		t.Fatalf("nil Store.Close failed: %v", err)
	}
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "usage-v3.db")
	// Empty SQLite file before schema initialization must return ErrNotIndexed, not crash.
	if err := os.WriteFile(dbPath, nil, 0600); err != nil {
		t.Fatal(err)
	}
	ro, err := Open(dir, false)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ro.Query(t.Context(), Request{Command: "status"}); !errors.Is(err, ErrNotIndexed) {
		t.Fatalf("uninitialized db returned %v, want ErrNotIndexed", err)
	}
	if err := ro.Observe(t.Context(), nil, nil, nil, nil); !errors.Is(err, sql.ErrTxDone) {
		t.Fatalf("read-only Observe returned %v, want sql.ErrTxDone", err)
	}
	if err := ro.Close(); err != nil {
		t.Fatal(err)
	}
	if err := ro.Close(); err != nil {
		t.Fatalf("second Close failed: %v", err)
	}
}

func TestNormalizeTxErrMapsCanceledErrTxDone(t *testing.T) {
	if err := normalizeTxErr(t.Context(), sql.ErrTxDone); !errors.Is(err, sql.ErrTxDone) {
		t.Fatalf("active ctx: got %v, want sql.ErrTxDone", err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := normalizeTxErr(ctx, sql.ErrTxDone); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled ctx: got %v, want context.Canceled", err)
	}
}
