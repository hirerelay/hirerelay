// SPDX-License-Identifier: AGPL-3.0-only

package db_test

import (
	"database/sql"
	"testing"
)

func TestBoardsSchema(t *testing.T) {
	t.Parallel()

	insertBoard := func(t *testing.T, pool *sql.DB, slug string) (int64, error) {
		t.Helper()

		var id int64
		err := pool.QueryRowContext(t.Context(),
			`INSERT INTO boards (source, slug, company) VALUES ('greenhouse', ?, 'Acme') RETURNING id`, slug).Scan(&id)

		return id, err
	}

	t.Run("a board is unique within its source", func(t *testing.T) {
		t.Parallel()

		pool := open(t, dbPath(t)).Pool()
		if _, err := insertBoard(t, pool, "acme"); err != nil {
			t.Fatalf("first insert: %v", err)
		}

		if _, err := insertBoard(t, pool, "acme"); err == nil {
			t.Fatal("the same board was stored twice")
		}
	})

	t.Run("removing a board keeps its jobs and unlinks them", func(t *testing.T) {
		t.Parallel()

		database := open(t, dbPath(t))
		pool := database.Pool()

		boardID, err := insertBoard(t, pool, "acme")
		if err != nil {
			t.Fatalf("insert board: %v", err)
		}

		jobID := insertJob(t, database, "1", "Go developer", "")
		_, err = pool.ExecContext(t.Context(), `UPDATE jobs SET board_id = ? WHERE id = ?`, boardID, jobID)
		if err != nil {
			t.Fatalf("link job: %v", err)
		}

		if _, err := pool.ExecContext(t.Context(), `DELETE FROM boards WHERE id = ?`, boardID); err != nil {
			t.Fatalf("delete board: %v", err)
		}

		var linked sql.NullInt64
		row := pool.QueryRowContext(t.Context(), `SELECT board_id FROM jobs WHERE id = ?`, jobID)
		if err := row.Scan(&linked); err != nil {
			t.Fatalf("job after the board was removed: %v", err)
		}

		if linked.Valid {
			t.Fatalf("board_id = %d, want NULL", linked.Int64)
		}
	})
}
