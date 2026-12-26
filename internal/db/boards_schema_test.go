// SPDX-License-Identifier: AGPL-3.0-only

package db_test

import (
	"database/sql"
	"testing"

	"github.com/hirerelay/hirerelay/internal/db"
)

func TestBoardsSchema(t *testing.T) {
	t.Parallel()

	insertBoard := func(t *testing.T, database *db.Database, slug string) (int64, error) {
		t.Helper()

		const query = `INSERT INTO boards (source, slug, company) VALUES ('greenhouse', ?, 'Acme') RETURNING id`

		var id int64
		err := scanRow(t, database.Write, []any{&id}, query, slug)

		return id, err
	}

	t.Run("a board is unique within its source", func(t *testing.T) {
		t.Parallel()

		database := open(t, dbPath(t))
		if _, err := insertBoard(t, database, "acme"); err != nil {
			t.Fatalf("first insert: %v", err)
		}

		if _, err := insertBoard(t, database, "acme"); err == nil {
			t.Fatal("the same board was stored twice")
		}
	})

	t.Run("removing a board keeps its jobs and unlinks them", func(t *testing.T) {
		t.Parallel()

		database := open(t, dbPath(t))

		boardID, err := insertBoard(t, database, "acme")
		if err != nil {
			t.Fatalf("insert board: %v", err)
		}

		jobID := insertJob(t, database, "1", "Go developer", "")
		if err := exec(t, database.Write, `UPDATE jobs SET board_id = ? WHERE id = ?`, boardID, jobID); err != nil {
			t.Fatalf("link job: %v", err)
		}

		if err := exec(t, database.Write, `DELETE FROM boards WHERE id = ?`, boardID); err != nil {
			t.Fatalf("delete board: %v", err)
		}

		const query = `SELECT board_id FROM jobs WHERE id = ?`

		var linked sql.NullInt64
		if err := scanRow(t, database.Read, []any{&linked}, query, jobID); err != nil {
			t.Fatalf("job after the board was removed: %v", err)
		}

		if linked.Valid {
			t.Fatalf("board_id = %d, want NULL", linked.Int64)
		}
	})
}
