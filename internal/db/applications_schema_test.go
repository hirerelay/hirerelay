// SPDX-License-Identifier: AGPL-3.0-only

package db_test

import (
	"testing"

	"github.com/hirerelay/hirerelay/internal/domain"
)

func TestApplicationsSchema(t *testing.T) {
	t.Parallel()

	const insertQuery = `INSERT INTO applications (job_id, channel) VALUES (?, ?)`

	t.Run("the database accepts every channel of the domain and refuses others", func(t *testing.T) {
		t.Parallel()

		database := open(t, dbPath(t))
		jobID := insertJob(t, database, "1", "Engineer", "")

		for _, channel := range domain.ApplicationChannels() {
			if err := exec(t, database.Write, insertQuery, jobID, channel); err != nil {
				t.Errorf("channel %s: %v", channel, err)
			}
		}

		if err := exec(t, database.Write, insertQuery, jobID, "telegram"); err == nil {
			t.Fatal("channel telegram was stored")
		}
	})

	t.Run("an application needs a job that exists", func(t *testing.T) {
		t.Parallel()

		database := open(t, dbPath(t))

		if err := exec(t, database.Write, insertQuery, 99, domain.ChannelEmail); err == nil {
			t.Fatal("an application for a missing job was stored")
		}
	})

	t.Run("deleting a job deletes its applications, deleting a profile version keeps them", func(t *testing.T) {
		t.Parallel()

		database := open(t, dbPath(t))
		kept := insertJob(t, database, "1", "Engineer", "")
		deleted := insertJob(t, database, "2", "Designer", "")

		steps := []struct {
			query     string
			arguments []any
		}{
			{`INSERT INTO profile_versions (id, document) VALUES (1, '{"name":"Maria"}')`, nil},
			{`INSERT INTO applications (job_id, profile_version_id, channel) VALUES (?, 1, 'email')`, []any{kept}},
			{`INSERT INTO applications (job_id, profile_version_id, channel) VALUES (?, 1, 'email')`, []any{deleted}},
			{`DELETE FROM jobs WHERE id = ?`, []any{deleted}},
			{`DELETE FROM profile_versions WHERE id = 1`, nil},
		}

		for _, step := range steps {
			if err := exec(t, database.Write, step.query, step.arguments...); err != nil {
				t.Fatalf("%s: %v", step.query, err)
			}
		}

		var (
			jobID          int64
			profileVersion any
		)

		const query = `SELECT job_id, profile_version_id FROM applications`
		if err := scanRow(t, database.Read, []any{&jobID, &profileVersion}, query); err != nil {
			t.Fatalf("read the application that stays: %v", err)
		}

		if jobID != kept || profileVersion != nil {
			t.Fatalf("application that stays: job %d, version %v; want job %d, no version", jobID, profileVersion, kept)
		}
	})
}
