// SPDX-License-Identifier: AGPL-3.0-only

package db_test

import (
	"context"
	"database/sql"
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

	database, err := db.Open(t.Context(), slog.New(slog.DiscardHandler), path)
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

type transactionFunc func(ctx context.Context, work db.TxFunc) error

func exec(t *testing.T, transaction transactionFunc, query string, args ...any) error {
	t.Helper()

	run := func(ctx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, query, args...)
		return err
	}

	return transaction(t.Context(), run)
}

func scanRow(t *testing.T, transaction transactionFunc, dest []any, query string, args ...any) error {
	t.Helper()

	scan := func(ctx context.Context, tx *sql.Tx) error {
		return tx.QueryRowContext(ctx, query, args...).Scan(dest...)
	}

	return transaction(t.Context(), scan)
}

func countRows(t *testing.T, database *db.Database, keyPattern string) int {
	t.Helper()

	var count int

	err := scanRow(t, database.Read, []any{&count}, `SELECT count(*) FROM app_meta WHERE key LIKE ?`, keyPattern)
	if err != nil {
		t.Fatalf("count %s: %v", keyPattern, err)
	}

	return count
}

func TestOpen(t *testing.T) {
	t.Parallel()

	ctx := t.Context()

	t.Run("creates the file, its folder and the latest schema", func(t *testing.T) {
		t.Parallel()

		path := dbPath(t)
		database := open(t, path)

		if _, err := os.Stat(path); err != nil {
			t.Fatalf("database file: %v", err)
		}

		schema, err := database.SchemaVersion(ctx)
		if err != nil {
			t.Fatalf("schema version: %v", err)
		}

		if schema != db.LatestSchemaVersion() {
			t.Fatalf("schema version = %d, want %d", schema, db.LatestSchemaVersion())
		}
	})

	t.Run("uses WAL, full synchronous commits and foreign keys", func(t *testing.T) {
		t.Parallel()

		database := open(t, dbPath(t))

		mode, err := database.JournalMode(ctx)
		if err != nil {
			t.Fatalf("journal mode: %v", err)
		}

		if mode != "wal" {
			t.Fatalf("journal mode = %q, want wal", mode)
		}

		const full = 2

		wants := map[string]int{"synchronous": full, "foreign_keys": 1, "busy_timeout": 30000}
		for pragma, want := range wants {
			var got int
			if err := scanRow(t, database.Write, []any{&got}, "PRAGMA "+pragma); err != nil {
				t.Fatalf("%s: %v", pragma, err)
			}

			if got != want {
				t.Errorf("%s = %d, want %d", pragma, got, want)
			}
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

		if err := exec(t, first.Write, `INSERT INTO app_meta (key, value) VALUES ('probe', 'kept')`); err != nil {
			t.Fatalf("insert: %v", err)
		}

		if err := first.Close(); err != nil {
			t.Fatalf("close: %v", err)
		}

		var value string

		err = scanRow(t, open(t, path).Read, []any{&value}, `SELECT value FROM app_meta WHERE key = 'probe'`)
		if err != nil {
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

		if err := exec(t, first.Write, fmt.Sprintf("PRAGMA user_version = %d", newer)); err != nil {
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
			database, err := db.Open(t.Context(), slog.New(slog.DiscardHandler), path)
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

func TestDatabase_Write(t *testing.T) {
	t.Parallel()

	insert := func(key string) db.TxFunc {
		return func(ctx context.Context, tx *sql.Tx) error {
			_, err := tx.ExecContext(ctx, `INSERT INTO app_meta (key, value) VALUES (?, 'x')`, key)
			return err
		}
	}

	t.Run("commits when the work returns no error", func(t *testing.T) {
		t.Parallel()

		database := open(t, dbPath(t))
		if err := database.Write(t.Context(), insert("kept")); err != nil {
			t.Fatalf("write: %v", err)
		}

		if count := countRows(t, database, "kept"); count != 1 {
			t.Fatalf("rows = %d, want 1", count)
		}
	})

	t.Run("rolls back and returns the error of the work", func(t *testing.T) {
		t.Parallel()

		database := open(t, dbPath(t))
		errWork := errors.New("work failed")

		failAfterInsert := func(ctx context.Context, tx *sql.Tx) error {
			if err := insert("lost")(ctx, tx); err != nil {
				return err
			}

			return errWork
		}

		if err := database.Write(t.Context(), failAfterInsert); !errors.Is(err, errWork) {
			t.Fatalf("err = %v, want the error of the work", err)
		}

		if count := countRows(t, database, "lost"); count != 0 {
			t.Fatalf("rows = %d, want 0", count)
		}
	})

	t.Run("rolls back on a panic and gives the connection back", func(t *testing.T) {
		t.Parallel()

		database := open(t, dbPath(t))

		panicAfterInsert := func(ctx context.Context, tx *sql.Tx) error {
			if err := insert("lost")(ctx, tx); err != nil {
				return err
			}

			panic("work panicked")
		}

		writeAndRecover := func() (recovered any) {
			defer func() { recovered = recover() }()

			_ = database.Write(t.Context(), panicAfterInsert)

			return nil
		}

		if recovered := writeAndRecover(); recovered != "work panicked" {
			t.Fatalf("recovered %v, want the panic of the work to reach the caller", recovered)
		}

		if err := database.Write(t.Context(), insert("kept")); err != nil {
			t.Fatalf("write after the panic: %v", err)
		}

		if lost, kept := countRows(t, database, "lost"), countRows(t, database, "kept"); lost != 0 || kept != 1 {
			t.Fatalf("lost rows = %d, kept rows = %d, want 0 and 1", lost, kept)
		}
	})

	t.Run("a transaction inside a transaction fails at once", func(t *testing.T) {
		t.Parallel()

		database := open(t, dbPath(t))

		tests := []struct {
			name         string
			outer, inner transactionFunc
		}{
			{"write in write", database.Write, database.Write},
			{"read in write", database.Write, database.Read},
			{"write in read", database.Read, database.Write},
			{"read in read", database.Read, database.Read},
		}

		for _, tt := range tests {
			var innerErr error

			nest := func(ctx context.Context, _ *sql.Tx) error {
				innerErr = tt.inner(ctx, insert(tt.name))
				return nil
			}

			if err := tt.outer(t.Context(), nest); err != nil {
				t.Fatalf("%s: outer transaction: %v", tt.name, err)
			}

			if !errors.Is(innerErr, db.ErrNestedTransaction) {
				t.Errorf("%s: inner err = %v, want ErrNestedTransaction", tt.name, innerErr)
			}
		}
	})

	t.Run("waits for the write connection no longer than the limit", func(t *testing.T) {
		t.Parallel()

		database := open(t, dbPath(t))
		db.SetConnectionWait(database, 50*time.Millisecond)

		held, release := make(chan struct{}), make(chan struct{})

		holdConnection := func(context.Context, *sql.Tx) error {
			close(held)
			<-release

			return nil
		}

		var wg sync.WaitGroup
		wg.Go(func() { _ = database.Write(t.Context(), holdConnection) })

		<-held

		err := database.Write(t.Context(), insert("late"))

		close(release)
		wg.Wait()

		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("err = %v, want a deadline error", err)
		}
	})

	t.Run("writers of one process wait in a queue and all write", func(t *testing.T) {
		t.Parallel()

		const (
			writers = 4
			rows    = 50
		)

		database := open(t, dbPath(t))

		var wg sync.WaitGroup
		errs := make([]error, writers)

		for w := range writers {
			wg.Go(func() {
				for i := range rows {
					if err := database.Write(t.Context(), insert(fmt.Sprintf("writer-%d-%d", w, i))); err != nil {
						errs[w] = err
						return
					}
				}
			})
		}

		wg.Wait()

		if err := errors.Join(errs...); err != nil {
			t.Fatalf("write: %v", err)
		}

		if count := countRows(t, database, "writer-%"); count != writers*rows {
			t.Fatalf("rows = %d, want %d", count, writers*rows)
		}
	})

	t.Run("a writer of a different process waits for the open transaction and then writes", func(t *testing.T) {
		t.Parallel()

		path := dbPath(t)
		first, second := open(t, path), open(t, path)
		held, release := make(chan struct{}), make(chan struct{})

		holdWriteLock := func(ctx context.Context, tx *sql.Tx) error {
			if err := insert("first")(ctx, tx); err != nil {
				return err
			}

			close(held)
			<-release

			return nil
		}

		var wg sync.WaitGroup

		var firstErr error
		wg.Go(func() { firstErr = first.Write(t.Context(), holdWriteLock) })

		<-held

		secondDone := make(chan error, 1)
		go func() { secondDone <- second.Write(t.Context(), insert("second")) }()

		select {
		case err := <-secondDone:
			t.Fatalf("the second writer did not wait for the open transaction: %v", err)
		case <-time.After(200 * time.Millisecond):
		}

		close(release)
		wg.Wait()

		if err := errors.Join(firstErr, <-secondDone); err != nil {
			t.Fatalf("write: %v", err)
		}

		if first, second := countRows(t, first, "first"), countRows(t, first, "second"); first != 1 || second != 1 {
			t.Fatalf("rows of the first writer = %d, of the second = %d, want 1 and 1", first, second)
		}
	})
}

func TestReadValue_WriteValue(t *testing.T) {
	t.Parallel()

	countKeys := func(ctx context.Context, tx *sql.Tx) (int, error) {
		var count int
		err := tx.QueryRowContext(ctx, `SELECT count(*) FROM app_meta WHERE key LIKE 'value%'`).Scan(&count)

		return count, err
	}

	insertKey := func(key string) db.ValueTxFunc[int64] {
		return func(ctx context.Context, tx *sql.Tx) (int64, error) {
			var id int64
			query := `INSERT INTO app_meta (key, value) VALUES (?, 'x') RETURNING rowid`
			err := tx.QueryRowContext(ctx, query, key).Scan(&id)

			return id, err
		}
	}

	t.Run("WriteValue gives the value of the work after the commit and ReadValue sees it", func(t *testing.T) {
		t.Parallel()

		database := open(t, dbPath(t))

		id, err := db.WriteValue(t.Context(), database, insertKey("value-1"))
		if err != nil || id == 0 {
			t.Fatalf("WriteValue = %d, %v; want the rowid of the new row", id, err)
		}

		count, err := db.ReadValue(t.Context(), database, countKeys)
		if err != nil || count != 1 {
			t.Fatalf("ReadValue = %d, %v; want 1", count, err)
		}
	})

	t.Run("a failed write gives the zero value and rolls back", func(t *testing.T) {
		t.Parallel()

		database := open(t, dbPath(t))
		errWork := errors.New("work failed")

		failAfterInsert := func(ctx context.Context, tx *sql.Tx) (int64, error) {
			id, err := insertKey("value-lost")(ctx, tx)
			if err != nil {
				return 0, err
			}

			return id, errWork
		}

		id, err := db.WriteValue(t.Context(), database, failAfterInsert)
		if !errors.Is(err, errWork) || id != 0 {
			t.Fatalf("WriteValue = %d, %v; want 0 and the error of the work", id, err)
		}

		if count := countRows(t, database, "value-lost"); count != 0 {
			t.Fatalf("rows = %d, want 0", count)
		}
	})

	t.Run("ReadValue cannot write", func(t *testing.T) {
		t.Parallel()

		database := open(t, dbPath(t))

		if _, err := db.ReadValue(t.Context(), database, insertKey("value-read")); err == nil {
			t.Fatal("ReadValue wrote a row")
		}
	})
}

func TestDatabase_Read(t *testing.T) {
	t.Parallel()

	t.Run("cannot write", func(t *testing.T) {
		t.Parallel()

		database := open(t, dbPath(t))

		if err := exec(t, database.Read, `INSERT INTO app_meta (key, value) VALUES ('read', 'x')`); err == nil {
			t.Fatal("a read transaction wrote a row")
		}

		if count := countRows(t, database, "read"); count != 0 {
			t.Fatalf("rows = %d, want 0", count)
		}
	})

	t.Run("does not wait for an open write transaction and does not see it", func(t *testing.T) {
		t.Parallel()

		database := open(t, dbPath(t))
		held, release := make(chan struct{}), make(chan struct{})

		holdWrite := func(ctx context.Context, tx *sql.Tx) error {
			if _, err := tx.ExecContext(ctx, `INSERT INTO app_meta (key, value) VALUES ('open', 'x')`); err != nil {
				return err
			}

			close(held)
			<-release

			return nil
		}

		var wg sync.WaitGroup

		var writeErr error
		wg.Go(func() { writeErr = database.Write(t.Context(), holdWrite) })

		<-held

		started := time.Now()
		count := countRows(t, database, "open")
		elapsed := time.Since(started)

		close(release)
		wg.Wait()

		if writeErr != nil {
			t.Fatalf("write: %v", writeErr)
		}

		if count != 0 || elapsed > time.Second {
			t.Fatalf("read saw %d uncommitted rows after %v, want 0 rows at once", count, elapsed)
		}

		if count := countRows(t, database, "open"); count != 1 {
			t.Fatalf("rows after the commit = %d, want 1", count)
		}
	})
}
