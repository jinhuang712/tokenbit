package index

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"
)

const (
	sqlitePrimaryCodeMask = 0xff
	sqliteErrorCode       = 1
	sqliteBusyCode        = 5
	sqliteLockedCode      = 6
	maxBusyRetries        = 4
	baseBusyBackoff       = 15 * time.Millisecond
)

type sqliteCodedError interface {
	error
	Code() int
}

func isSQLiteBusy(err error) bool {
	coded, ok := errors.AsType[sqliteCodedError](err)
	if !ok {
		return false
	}
	primary := coded.Code() & sqlitePrimaryCodeMask
	return primary == sqliteBusyCode || primary == sqliteLockedCode
}

func isMissingTableError(err error, table string) bool {
	if err == nil {
		return false
	}
	coded, ok := errors.AsType[sqliteCodedError](err)
	if !ok || coded.Code()&sqlitePrimaryCodeMask != sqliteErrorCode {
		return false
	}
	return strings.Contains(err.Error(), "no such table: "+table)
}

func retryBusy(ctx context.Context, fn func() error) error {
	delay := baseBusyBackoff
	var err error
	for attempt := range maxBusyRetries {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return ctxErr
		}
		err = fn()
		if err == nil || !isSQLiteBusy(err) || attempt == maxBusyRetries-1 {
			return err
		}
		if waitErr := waitRetryDelay(ctx, delay); waitErr != nil {
			return waitErr
		}
		delay *= 2
	}
	return err
}

func waitRetryDelay(ctx context.Context, delay time.Duration) error {
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

func (s *Store) withReadTx(ctx context.Context, fn func(*sql.Tx) error) error {
	if s == nil || s.db == nil {
		return sql.ErrConnDone
	}
	return retryBusy(ctx, func() error {
		return runTx(ctx, s.db, &sql.TxOptions{ReadOnly: true}, fn)
	})
}

func (s *Store) withWriteTx(ctx context.Context, fn func(*sql.Tx) error) error {
	if s == nil || s.lock == nil || s.db == nil {
		return sql.ErrTxDone
	}
	return retryBusy(ctx, func() error {
		return runTx(ctx, s.db, nil, fn)
	})
}

func runTx(ctx context.Context, db *sql.DB, opts *sql.TxOptions, fn func(*sql.Tx) error) error {
	tx, err := db.BeginTx(ctx, opts)
	if err != nil {
		return normalizeTxErr(ctx, err)
	}
	defer func() { _ = tx.Rollback() }()
	if err = fn(tx); err != nil {
		return normalizeTxErr(ctx, err)
	}
	return normalizeTxErr(ctx, tx.Commit())
}

func normalizeTxErr(ctx context.Context, err error) error {
	if err == nil {
		return nil
	}
	if ctxErr := ctx.Err(); ctxErr != nil && errors.Is(err, sql.ErrTxDone) {
		return ctxErr
	}
	return err
}
