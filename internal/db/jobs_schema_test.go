// SPDX-License-Identifier: AGPL-3.0-only

package db_test

import (
	"slices"
	"testing"

	"github.com/hirerelay/hirerelay/internal/db"
	"github.com/hirerelay/hirerelay/internal/domain"
)

func insertJob(t *testing.T, database *db.Database, externalID, title, description string) int64 {
	t.Helper()

	var id int64

	err := database.Pool().QueryRowContext(t.Context(), `
		INSERT INTO jobs (source, external_id, url, title, company, description)
		VALUES ('test', ?, 'https://example.com/job', ?, 'Acme', ?)
		RETURNING id`,
		externalID, title, description).Scan(&id)
	if err != nil {
		t.Fatalf("insert job %s: %v", externalID, err)
	}

	return id
}

func searchJobs(t *testing.T, database *db.Database, query string) []int64 {
	t.Helper()

	rows, err := database.Pool().QueryContext(t.Context(),
		`SELECT rowid FROM jobs_fts WHERE jobs_fts MATCH ? ORDER BY rank`, query)
	if err != nil {
		t.Fatalf("search %q: %v", query, err)
	}
	defer func() {
		if err := rows.Close(); err != nil {
			t.Errorf("close rows: %v", err)
		}
	}()

	var ids []int64

	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			t.Fatalf("scan: %v", err)
		}

		ids = append(ids, id)
	}

	if err := rows.Err(); err != nil {
		t.Fatalf("rows: %v", err)
	}

	return ids
}

func TestJobsSchema(t *testing.T) {
	t.Parallel()

	t.Run("full-text search finds a word in the description with or without accents", func(t *testing.T) {
		t.Parallel()

		database := open(t, dbPath(t))
		id := insertJob(t, database, "1", "Backend engineer", "Développeur Go à Limassol")
		insertJob(t, database, "2", "Designer", "Figma")

		for _, query := range []string{"developpeur", "Développeur", "limassol"} {
			if got := searchJobs(t, database, query); !slices.Equal(got, []int64{id}) {
				t.Errorf("search %q = %v, want [%d]", query, got, id)
			}
		}
	})

	t.Run("the search index follows changes to a job and its deletion", func(t *testing.T) {
		t.Parallel()

		database := open(t, dbPath(t))
		id := insertJob(t, database, "1", "Golang developer", "")

		_, err := database.Pool().ExecContext(t.Context(), `UPDATE jobs SET title = 'Rust developer' WHERE id = ?`, id)
		if err != nil {
			t.Fatalf("update: %v", err)
		}

		if got := searchJobs(t, database, "golang"); len(got) != 0 {
			t.Errorf("search golang after the update = %v, want nothing", got)
		}

		if got := searchJobs(t, database, "rust"); !slices.Equal(got, []int64{id}) {
			t.Errorf("search rust after the update = %v, want [%d]", got, id)
		}

		if _, err := database.Pool().ExecContext(t.Context(), `DELETE FROM jobs WHERE id = ?`, id); err != nil {
			t.Fatalf("delete: %v", err)
		}

		if got := searchJobs(t, database, "rust"); len(got) != 0 {
			t.Errorf("search rust after the delete = %v, want nothing", got)
		}
	})

	t.Run("a job is stored once per source and external ID", func(t *testing.T) {
		t.Parallel()

		database := open(t, dbPath(t))
		insertJob(t, database, "42", "First", "")

		_, err := database.Pool().ExecContext(t.Context(), `
			INSERT INTO jobs (source, external_id, url, title, company)
			VALUES ('test', '42', 'https://example.com/job', 'Again', 'Acme')`)
		if err == nil {
			t.Fatal("a second job with the same source and external ID was stored")
		}
	})

	t.Run("the database refuses a status outside the pipeline", func(t *testing.T) {
		t.Parallel()

		database := open(t, dbPath(t))
		id := insertJob(t, database, "1", "Engineer", "")

		_, err := database.Pool().ExecContext(t.Context(), `UPDATE jobs SET status = 'closed' WHERE id = ?`, id)
		if err == nil {
			t.Fatal("status closed was stored")
		}
	})

	t.Run("the database accepts every status and workplace of the domain", func(t *testing.T) {
		t.Parallel()

		database := open(t, dbPath(t))
		id := insertJob(t, database, "1", "Engineer", "")

		for _, status := range domain.JobStatuses() {
			_, err := database.Pool().ExecContext(t.Context(), `UPDATE jobs SET status = ? WHERE id = ?`, status, id)
			if err != nil {
				t.Errorf("status %s: %v", status, err)
			}
		}

		for _, workplace := range domain.Workplaces() {
			_, err := database.Pool().ExecContext(t.Context(),
				`UPDATE jobs SET workplace = ? WHERE id = ?`, workplace, id)
			if err != nil {
				t.Errorf("workplace %s: %v", workplace, err)
			}
		}
	})

	t.Run("deleting a job deletes its notes and status history", func(t *testing.T) {
		t.Parallel()

		database := open(t, dbPath(t))
		id := insertJob(t, database, "1", "Engineer", "")

		_, err := database.Pool().ExecContext(t.Context(), `
			INSERT INTO job_notes (job_id, body) VALUES (?, 'call on Monday');
			INSERT INTO job_status_changes (job_id, from_status, to_status) VALUES (?, 'new', 'shortlisted');
			DELETE FROM jobs WHERE id = ?;`,
			id, id, id)
		if err != nil {
			t.Fatalf("insert and delete: %v", err)
		}

		var left int
		row := database.Pool().QueryRowContext(t.Context(),
			`SELECT (SELECT count(*) FROM job_notes) + (SELECT count(*) FROM job_status_changes)`)
		if err := row.Scan(&left); err != nil {
			t.Fatalf("count: %v", err)
		}

		if left != 0 {
			t.Fatalf("%d notes and status changes are left after the delete", left)
		}
	})
}
