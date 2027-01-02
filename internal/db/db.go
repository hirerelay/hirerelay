// SPDX-License-Identifier: AGPL-3.0-only

// Package db opens the SQLite database of hirerelay and keeps its schema current. Only this package configures the
// SQLite driver and opens transactions: every read goes through Read and every write through Write.
package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"time"

	"github.com/cenkalti/backoff/v7"
	"modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"
)

// ErrSchemaTooNew tells that a newer hirerelay migrated the database.
var ErrSchemaTooNew = errors.New("database schema is newer than this hirerelay")

// ErrNestedTransaction tells that a Read or a Write started inside a different Read or Write. Use the tx of the open
// transaction.
var ErrNestedTransaction = errors.New("a transaction is already open in this call chain; use its tx")

const (
	writeOptions = "?_pragma=busy_timeout(30000)&_pragma=journal_mode(wal)&_pragma=synchronous(full)" +
		"&_pragma=foreign_keys(1)&_txlock=immediate"
	readOptions = "?_pragma=busy_timeout(30000)&_pragma=query_only(1)"
)

const (
	openRetryTimeout = 10 * time.Second
	connectionWait   = 30 * time.Second
	readConnections  = 4
)

// TxFunc does the work of one transaction through tx. If TxFunc returns an error or panics, the transaction rolls
// back.
type TxFunc func(ctx context.Context, tx *sql.Tx) error

type transactionKey struct{}

// Database is an open hirerelay database with the latest schema. It writes through one connection, so the writers of
// one process wait in a queue and never get SQLITE_BUSY from each other. It reads through several connections that
// cannot write. A writer of a different process waits for the write lock up to the SQLite busy timeout.
type Database struct {
	writePool      *sql.DB
	readPool       *sql.DB
	path           string
	connectionWait time.Duration
}

// Open opens the database at path. If the file or its folder does not exist, Open creates it. Then Open migrates the
// database to LatestSchemaVersion.
func Open(ctx context.Context, logger *slog.Logger, path string) (*Database, error) {
	if migrationsErr != nil {
		return nil, migrationsErr
	}

	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, fmt.Errorf("create data folder: %w", err)
	}

	if err := createPrivateFile(path); err != nil {
		return nil, err
	}

	writePool, err := sql.Open("sqlite", path+writeOptions)
	if err != nil {
		return nil, fmt.Errorf("open database: %w", err)
	}

	writePool.SetMaxOpenConns(1)

	if err := pingWithRetry(ctx, logger, writePool); err != nil {
		_ = writePool.Close()
		return nil, fmt.Errorf("open database %s: %w", path, err)
	}

	readPool, err := sql.Open("sqlite", path+readOptions)
	if err != nil {
		_ = writePool.Close()
		return nil, fmt.Errorf("open database: %w", err)
	}

	readPool.SetMaxOpenConns(readConnections)

	database := &Database{writePool: writePool, readPool: readPool, path: path, connectionWait: connectionWait}

	if err := database.migrate(ctx, logger); err != nil {
		_ = database.Close()
		return nil, err
	}

	return database, nil
}

// Read runs read in one transaction on a connection that cannot write. The transaction sees one snapshot of the
// database and does not wait for writers.
func (d *Database) Read(ctx context.Context, read TxFunc) error {
	return d.runInTransaction(ctx, d.readPool, read)
}

// Write runs write in one BEGIN IMMEDIATE transaction on the write connection and commits it if write returns nil.
func (d *Database) Write(ctx context.Context, write TxFunc) error {
	return d.runInTransaction(ctx, d.writePool, write)
}

// ValueTxFunc does the work of one transaction as TxFunc does and gives a value.
type ValueTxFunc[T any] func(ctx context.Context, tx *sql.Tx) (T, error)

// ReadValue runs read as Database.Read does and gives the value of read. If the transaction fails, ReadValue gives the
// zero value and the error.
func ReadValue[T any](ctx context.Context, database *Database, read ValueTxFunc[T]) (T, error) {
	return runForValue(ctx, database.Read, read)
}

// WriteValue runs write as Database.Write does and gives the value of write after the commit. If the transaction fails,
// WriteValue gives the zero value and the error.
func WriteValue[T any](ctx context.Context, database *Database, write ValueTxFunc[T]) (T, error) {
	return runForValue(ctx, database.Write, write)
}

func runForValue[T any](
	ctx context.Context, runInTransaction func(context.Context, TxFunc) error, work ValueTxFunc[T],
) (T, error) {
	var value T

	keepValue := func(ctx context.Context, tx *sql.Tx) error {
		var err error
		value, err = work(ctx, tx)

		return err
	}

	if err := runInTransaction(ctx, keepValue); err != nil {
		var zero T
		return zero, err
	}

	return value, nil
}

// runInTransaction waits for a connection no longer than connectionWait, so that a goroutine that waits for a
// connection that it holds itself gets an error and does not hang. The rollback in defer also runs on a panic and does
// nothing after a commit.
func (d *Database) runInTransaction(ctx context.Context, pool *sql.DB, work TxFunc) error {
	if ctx.Value(transactionKey{}) != nil {
		return ErrNestedTransaction
	}

	waitCtx, cancel := context.WithTimeout(ctx, d.connectionWait)
	defer cancel()

	conn, err := pool.Conn(waitCtx)
	if err != nil {
		return fmt.Errorf("wait for a database connection: %w", err)
	}
	defer func() { _ = conn.Close() }()

	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin transaction: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	if err := work(context.WithValue(ctx, transactionKey{}, struct{}{}), tx); err != nil {
		return err
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit transaction: %w", err)
	}

	return nil
}

// createPrivateFile creates an empty database file with mode 0600. SQLite gives this mode to the -wal and -shm files.
func createPrivateFile(path string) error {
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE|os.O_EXCL, 0o600)
	if errors.Is(err, fs.ErrExist) {
		return nil
	}

	if err != nil {
		return fmt.Errorf("create database file: %w", err)
	}

	return f.Close()
}

// pingWithRetry opens the first connection. If two processes create the database at the same time, the change to WAL
// mode can fail with SQLITE_BUSY. busy_timeout does not apply to this change.
func pingWithRetry(ctx context.Context, logger *slog.Logger, pool *sql.DB) error {
	ping := func() (struct{}, error) {
		err := pool.PingContext(ctx)
		if err != nil && !isBusy(err) {
			return struct{}{}, backoff.Permanent(err)
		}

		return struct{}{}, err
	}

	delays := backoff.NewExponentialBackOff()
	delays.InitialInterval = 10 * time.Millisecond
	delays.MaxInterval = 250 * time.Millisecond

	logRetry := func(_ error, next time.Duration) {
		logger.InfoContext(ctx, "database busy while opening, retrying", "delay_ms", next.Milliseconds())
	}

	_, err := backoff.Retry(ctx, ping,
		backoff.WithBackOff(delays),
		backoff.WithMaxElapsedTime(openRetryTimeout),
		backoff.WithNotify(logRetry),
	)
	if errors.Is(err, backoff.ErrPermanent) {
		return backoff.AsRetryError(err).LastErr
	}

	return err
}

func isBusy(err error) bool {
	sqliteErr, ok := errors.AsType[*sqlite.Error](err)
	if !ok {
		return false
	}

	primaryCode := sqliteErr.Code() & 0xff

	return primaryCode == sqlite3.SQLITE_BUSY
}

// migrate applies the missing migrations in one write transaction. It reads the version again under the write lock,
// because a different process can migrate the database first.
func (d *Database) migrate(ctx context.Context, logger *slog.Logger) error {
	current, err := d.SchemaVersion(ctx)
	if err != nil {
		return err
	}

	latest := LatestSchemaVersion()
	if current == latest {
		return nil
	}

	if current > latest {
		return schemaTooNewError(current, latest)
	}

	apply := func(ctx context.Context, tx *sql.Tx) error {
		if err := tx.QueryRowContext(ctx, "PRAGMA user_version").Scan(&current); err != nil {
			return fmt.Errorf("read schema version: %w", err)
		}

		if current > latest {
			return schemaTooNewError(current, latest)
		}

		for _, m := range migrations[current:] {
			if _, err := tx.ExecContext(ctx, m.script); err != nil {
				return fmt.Errorf("apply migration %04d_%s: %w", m.version, m.name, err)
			}

			logger.InfoContext(ctx, "applied migration", "version", m.version, "name", m.name)
		}

		if _, err := tx.ExecContext(ctx, fmt.Sprintf("PRAGMA user_version = %d", latest)); err != nil {
			return fmt.Errorf("record schema version: %w", err)
		}

		return nil
	}

	if err := d.Write(ctx, apply); err != nil {
		return fmt.Errorf("migrate database: %w", err)
	}

	return nil
}

func schemaTooNewError(current, latest int) error {
	return fmt.Errorf("%w: the database is at version %d, this binary supports up to %d; upgrade hirerelay",
		ErrSchemaTooNew, current, latest)
}

func (d *Database) Path() string {
	return d.path
}

// SchemaVersion returns the number of migrations that the database has.
func (d *Database) SchemaVersion(ctx context.Context) (int, error) {
	readVersion := func(ctx context.Context, tx *sql.Tx) (int, error) {
		var version int
		err := tx.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version)

		return version, err
	}

	version, err := ReadValue(ctx, d, readVersion)
	if err != nil {
		return 0, fmt.Errorf("read schema version: %w", err)
	}

	return version, nil
}

func (d *Database) JournalMode(ctx context.Context) (string, error) {
	readMode := func(ctx context.Context, tx *sql.Tx) (string, error) {
		var mode string
		err := tx.QueryRowContext(ctx, "PRAGMA journal_mode").Scan(&mode)

		return mode, err
	}

	mode, err := ReadValue(ctx, d, readMode)
	if err != nil {
		return "", fmt.Errorf("read journal mode: %w", err)
	}

	return mode, nil
}

// CheckWritable makes a write that changes no data.
func (d *Database) CheckWritable(ctx context.Context) error {
	testWrite := func(ctx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `UPDATE app_meta SET value = value WHERE key = 'created_at'`)
		return err
	}

	if err := d.Write(ctx, testWrite); err != nil {
		return fmt.Errorf("test write: %w", err)
	}

	return nil
}

func (d *Database) Close() error {
	return errors.Join(d.readPool.Close(), d.writePool.Close())
}
