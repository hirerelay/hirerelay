// SPDX-License-Identifier: AGPL-3.0-only

package db_test

import (
	"database/sql"
	"testing"

	"github.com/hirerelay/hirerelay/internal/db"
)

func TestCareerPagesSchema(t *testing.T) {
	t.Parallel()

	insertCareerPage := func(t *testing.T, database *db.Database, slug string) (int64, error) {
		t.Helper()

		const query = `INSERT INTO career_pages (source, slug, company) VALUES ('greenhouse', ?, 'Acme') RETURNING id`

		var id int64
		err := scanRow(t, database.Write, []any{&id}, query, slug)

		return id, err
	}

	t.Run("a career page is unique within its source", func(t *testing.T) {
		t.Parallel()

		database := open(t, dbPath(t))
		if _, err := insertCareerPage(t, database, "acme"); err != nil {
			t.Fatalf("first insert: %v", err)
		}

		if _, err := insertCareerPage(t, database, "acme"); err == nil {
			t.Fatal("the same career page was stored twice")
		}
	})

	t.Run("removing a career page keeps its jobs and unlinks them", func(t *testing.T) {
		t.Parallel()

		database := open(t, dbPath(t))

		careerPageID, err := insertCareerPage(t, database, "acme")
		if err != nil {
			t.Fatalf("insert career page: %v", err)
		}

		jobID := insertJob(t, database, "1", "Go developer", "")
		if err := exec(
			t,
			database.Write,
			`UPDATE jobs SET career_page_id = ? WHERE id = ?`,
			careerPageID,
			jobID,
		); err != nil {
			t.Fatalf("link job: %v", err)
		}

		if err := exec(t, database.Write, `DELETE FROM career_pages WHERE id = ?`, careerPageID); err != nil {
			t.Fatalf("delete career page: %v", err)
		}

		const query = `SELECT career_page_id FROM jobs WHERE id = ?`

		var linked sql.NullInt64
		if err := scanRow(t, database.Read, []any{&linked}, query, jobID); err != nil {
			t.Fatalf("job after the career page was removed: %v", err)
		}

		if linked.Valid {
			t.Fatalf("career_page_id = %d, want NULL", linked.Int64)
		}
	})
}
