// SPDX-License-Identifier: AGPL-3.0-only

package db_test

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/hirerelay/hirerelay/internal/db"
)

func dbPath(t *testing.T) string {
	t.Helper()

	return filepath.Join(t.TempDir(), "Application Support", "hirerelay.db")
}

func open(t *testing.T, path string) *db.Database {
	t.Helper()

	database, err := db.Open(context.Background(), slog.New(slog.DiscardHandler), path)
	if err != nil {
		t.Fatalf("open %s: %v", path, err)
	}

	t.Cleanup(func() {
		if err := database.Close(); err != nil {
			t.Errorf("close: %v", err)
		}
	})

	return database
}

func TestOpen(t *testing.T) {
	t.Parallel()

	ctx := context.Background()

	t.Run("creates the file, its folder and the latest schema", func(t *testing.T) {
		t.Parallel()

		path := dbPath(t)
		database := open(t, path)

		if _, err := os.Stat(path); err != nil {
			t.Fatalf("database file: %v", err)
		}

		version, err := database.SchemaVersion(ctx)
		if err != nil {
			t.Fatalf("schema version: %v", err)
		}

		if version != db.LatestSchemaVersion() {
			t.Fatalf("schema version = %d, want %d", version, db.LatestSchemaVersion())
		}
	})

	t.Run("uses WAL and enforces foreign keys", func(t *testing.T) {
		t.Parallel()

		database := open(t, dbPath(t))

		mode, err := database.JournalMode(ctx)
		if err != nil {
			t.Fatalf("journal mode: %v", err)
		}

		if mode != "wal" {
			t.Fatalf("journal mode = %q, want wal", mode)
		}

		var foreignKeys int
		if err := database.SQL().QueryRowContext(ctx, "PRAGMA foreign_keys").Scan(&foreignKeys); err != nil {
			t.Fatalf("foreign_keys: %v", err)
		}

		if foreignKeys != 1 {
			t.Fatalf("foreign_keys = %d, want 1", foreignKeys)
		}
	})

	t.Run("files are readable by the owner only", func(t *testing.T) {
		t.Parallel()

		if runtime.GOOS == "windows" {
			t.Skip("Unix permission bits don't apply on Windows")
		}

		path := dbPath(t)
		database := open(t, path)

		if err := database.CheckWritable(ctx); err != nil {
			t.Fatalf("write to create the WAL: %v", err)
		}

		for _, name := range []string{path, path + "-wal"} {
			info, err := os.Stat(name)
			if err != nil {
				t.Fatalf("stat %s: %v", name, err)
			}

			if perm := info.Mode().Perm(); perm != 0o600 {
				t.Errorf("%s permissions = %o, want 600", filepath.Base(name), perm)
			}
		}

		info, err := os.Stat(filepath.Dir(path))
		if err != nil {
			t.Fatalf("stat folder: %v", err)
		}

		if perm := info.Mode().Perm(); perm != 0o700 {
			t.Errorf("folder permissions = %o, want 700", perm)
		}
	})

	t.Run("reopening keeps the data", func(t *testing.T) {
		t.Parallel()

		path := dbPath(t)
		first, err := db.Open(ctx, slog.New(slog.DiscardHandler), path)
		if err != nil {
			t.Fatalf("first open: %v", err)
		}

		if _, err := first.SQL().ExecContext(ctx, `INSERT INTO app_meta (key, value) VALUES ('probe', 'kept')`); err != nil {
			t.Fatalf("insert: %v", err)
		}

		if err := first.Close(); err != nil {
			t.Fatalf("close: %v", err)
		}

		var value string
		if err := open(t, path).SQL().QueryRowContext(ctx, `SELECT value FROM app_meta WHERE key = 'probe'`).Scan(&value); err != nil {
			t.Fatalf("select after reopen: %v", err)
		}

		if value != "kept" {
			t.Fatalf("value = %q, want kept", value)
		}
	})

	t.Run("refuses a schema newer than the binary", func(t *testing.T) {
		t.Parallel()

		path := dbPath(t)
		newer := db.LatestSchemaVersion() + 1

		first, err := db.Open(ctx, slog.New(slog.DiscardHandler), path)
		if err != nil {
			t.Fatalf("first open: %v", err)
		}

		if _, err := first.SQL().ExecContext(ctx, fmt.Sprintf("PRAGMA user_version = %d", newer)); err != nil {
			t.Fatalf("bump user_version: %v", err)
		}

		if err := first.Close(); err != nil {
			t.Fatalf("close: %v", err)
		}

		_, err = db.Open(ctx, slog.New(slog.DiscardHandler), path)
		if !errors.Is(err, db.ErrSchemaTooNew) {
			t.Fatalf("err = %v, want ErrSchemaTooNew", err)
		}
	})

	t.Run("fails at once with the SQLite error when the database is not busy", func(t *testing.T) {
		t.Parallel()

		path := dbPath(t)
		if err := os.MkdirAll(path, 0o700); err != nil {
			t.Fatalf("make a folder in place of the file: %v", err)
		}

		started := time.Now()

		_, err := db.Open(ctx, slog.New(slog.DiscardHandler), path)
		if err == nil {
			t.Fatal("Open succeeded on a folder")
		}

		if elapsed := time.Since(started); elapsed > time.Second {
			t.Errorf("Open took %s, want no retries", elapsed)
		}

		if strings.Contains(err.Error(), "backoff") {
			t.Errorf("err = %q, want the SQLite error without retry details", err)
		}
	})
}

func TestOpen_concurrentCreation(t *testing.T) {
	t.Parallel()

	const openers = 8

	path := dbPath(t)

	var wg sync.WaitGroup
	errs := make([]error, openers)

	for i := range openers {
		wg.Go(func() {
			database, err := db.Open(context.Background(), slog.New(slog.DiscardHandler), path)
			if err != nil {
				errs[i] = err
				return
			}

			errs[i] = database.Close()
		})
	}

	wg.Wait()

	for i, err := range errs {
		if err != nil {
			t.Errorf("opener %d: %v", i, err)
		}
	}
}

func TestDatabase_concurrentWriters(t *testing.T) {
	t.Parallel()

	const (
		writers = 4
		rows    = 50
	)

	ctx := context.Background()
	path := dbPath(t)
	open(t, path)

	var wg sync.WaitGroup
	errs := make([]error, writers)

	for w := range writers {
		wg.Go(func() {
			errs[w] = writeRows(ctx, path, w, rows)
		})
	}

	wg.Wait()

	for w, err := range errs {
		if err != nil {
			t.Fatalf("writer %d: %v", w, err)
		}
	}

	var count int
	if err := open(t, path).SQL().QueryRowContext(ctx, `SELECT count(*) FROM app_meta WHERE key LIKE 'writer-%'`).Scan(&count); err != nil {
		t.Fatalf("count: %v", err)
	}

	if count != writers*rows {
		t.Fatalf("rows = %d, want %d", count, writers*rows)
	}
}

func writeRows(ctx context.Context, path string, writer, rows int) (err error) {
	database, err := db.Open(ctx, slog.New(slog.DiscardHandler), path)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, database.Close()) }()

	for i := range rows {
		tx, err := database.SQL().BeginTx(ctx, nil)
		if err != nil {
			return fmt.Errorf("begin: %w", err)
		}

		key := fmt.Sprintf("writer-%d-%d", writer, i)
		if _, err := tx.ExecContext(ctx, `INSERT INTO app_meta (key, value) VALUES (?, 'x')`, key); err != nil {
			_ = tx.Rollback()
			return fmt.Errorf("insert %s: %w", key, err)
		}

		if err := tx.Commit(); err != nil {
			return fmt.Errorf("commit %s: %w", key, err)
		}
	}

	return nil
}
