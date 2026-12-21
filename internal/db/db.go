// SPDX-License-Identifier: AGPL-3.0-only

// Package db opens the SQLite database of hirerelay and keeps its schema
// current. Only this package configures the SQLite driver.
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

const pragmas = "?_pragma=busy_timeout(5000)&_pragma=journal_mode(wal)&_pragma=foreign_keys(1)&_txlock=immediate"

const openRetryTimeout = 10 * time.Second

// Database is an open hirerelay database with the latest schema.
type Database struct {
	sql  *sql.DB
	path string
}

// Open opens the database at path. If the file or its folder does not exist,
// Open creates it. Then Open migrates the database to LatestSchemaVersion.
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

	sqlDB, err := sql.Open("sqlite", path+pragmas)
	if err != nil {
		return nil, fmt.Errorf("open database: %w", err)
	}

	database := &Database{sql: sqlDB, path: path}

	if err := pingWithRetry(ctx, logger, sqlDB); err != nil {
		_ = sqlDB.Close()
		return nil, fmt.Errorf("open database %s: %w", path, err)
	}

	if err := database.migrate(ctx, logger); err != nil {
		_ = sqlDB.Close()
		return nil, err
	}

	return database, nil
}

// createPrivateFile creates an empty database file with mode 0600. SQLite gives the
// same mode to the -wal and -shm files.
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

// pingWithRetry opens the first connection. If two processes create the
// database at the same time, the change to WAL mode can fail with SQLITE_BUSY.
// busy_timeout does not apply to this change.
func pingWithRetry(ctx context.Context, logger *slog.Logger, sqlDB *sql.DB) error {
	ping := func() (struct{}, error) {
		err := sqlDB.PingContext(ctx)
		if err != nil && !isBusy(err) {
			return struct{}{}, backoff.Permanent(err)
		}

		return struct{}{}, err
	}

	delays := backoff.NewExponentialBackOff()
	delays.InitialInterval = 10 * time.Millisecond
	delays.MaxInterval = 250 * time.Millisecond

	logRetry := func(_ error, next time.Duration) {
		logger.DebugContext(ctx, "database busy while opening, retrying", "delay", next)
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

// migrate applies the missing migrations in one BEGIN IMMEDIATE transaction. It
// reads the version again under the lock, because a different process can
// migrate the database first.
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

	tx, err := d.sql.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin migration: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	if err := tx.QueryRowContext(ctx, "PRAGMA user_version").Scan(&current); err != nil {
		return fmt.Errorf("read schema version: %w", err)
	}

	if current > latest {
		return schemaTooNewError(current, latest)
	}

	for _, m := range migrations[current:] {
		if _, err := tx.ExecContext(ctx, m.sql); err != nil {
			return fmt.Errorf("apply migration %04d_%s: %w", m.version, m.name, err)
		}

		logger.DebugContext(ctx, "applied migration", "version", m.version, "name", m.name)
	}

	if _, err := tx.ExecContext(ctx, fmt.Sprintf("PRAGMA user_version = %d", latest)); err != nil {
		return fmt.Errorf("record schema version: %w", err)
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit migration: %w", err)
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

// SQL returns the connection pool for the repositories.
func (d *Database) SQL() *sql.DB {
	return d.sql
}

// SchemaVersion returns the number of migrations that the database has.
func (d *Database) SchemaVersion(ctx context.Context) (int, error) {
	var version int
	if err := d.sql.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil {
		return 0, fmt.Errorf("read schema version: %w", err)
	}

	return version, nil
}

func (d *Database) JournalMode(ctx context.Context) (string, error) {
	var mode string
	if err := d.sql.QueryRowContext(ctx, "PRAGMA journal_mode").Scan(&mode); err != nil {
		return "", fmt.Errorf("read journal mode: %w", err)
	}

	return mode, nil
}

// CheckWritable makes a test write and then cancels it.
func (d *Database) CheckWritable(ctx context.Context) error {
	tx, err := d.sql.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin write: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.ExecContext(ctx, `UPDATE app_meta SET value = value WHERE key = 'created_at'`); err != nil {
		return fmt.Errorf("test write: %w", err)
	}

	return nil
}

func (d *Database) Close() error {
	return d.sql.Close()
}
