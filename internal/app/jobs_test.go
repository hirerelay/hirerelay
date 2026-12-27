// SPDX-License-Identifier: AGPL-3.0-only

package app_test

import (
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"testing"

	"github.com/hirerelay/hirerelay/internal/db"
	"github.com/hirerelay/hirerelay/internal/domain"
	"github.com/hirerelay/hirerelay/internal/repositories"
)

func addJob(t *testing.T, path, title string) int64 {
	t.Helper()

	database, err := db.Open(t.Context(), slog.New(slog.DiscardHandler), path)
	if err != nil {
		t.Fatalf("open database: %v", err)
	}

	defer func() {
		if err := database.Close(); err != nil {
			t.Errorf("close database: %v", err)
		}
	}()

	id, err := repositories.NewJobRepository(database).Upsert(t.Context(), domain.Job{
		Source:      "greenhouse",
		ExternalID:  title,
		URL:         "https://careers.example.com/acme/jobs/1",
		Title:       title,
		Company:     "Acme",
		Location:    "Limassol, Cyprus",
		Workplace:   domain.WorkplaceHybrid,
		Description: "We build tools for shipping companies.\nGo and PostgreSQL.",
	}, "{}")
	if err != nil {
		t.Fatalf("upsert: %v", err)
	}

	return id
}

func TestJobsCommand(t *testing.T) {
	t.Parallel()

	t.Run("lists the saved jobs with their sources", func(t *testing.T) {
		t.Parallel()

		path := dbPath(t)
		addJob(t, path, "Go Developer")

		out, err := run(t, "--db", path, "jobs")
		if err != nil {
			t.Fatalf("jobs: %v", err)
		}

		for _, want := range []string{"Go Developer", "Acme", "greenhouse", "new", "Limassol"} {
			if !strings.Contains(out, want) {
				t.Errorf("output lacks %q:\n%s", want, out)
			}
		}
	})

	t.Run("says when no job matches", func(t *testing.T) {
		t.Parallel()

		out, err := run(t, "--db", dbPath(t), "jobs")
		if err != nil {
			t.Fatalf("jobs: %v", err)
		}

		if !strings.Contains(out, "No jobs") {
			t.Fatalf("output = %q, want it to say there are no jobs", out)
		}
	})

	t.Run("filters by statuses separated with commas", func(t *testing.T) {
		t.Parallel()

		path := dbPath(t)
		addJob(t, path, "Go Developer")
		id := addJob(t, path, "Data Engineer")

		if _, err := run(t, "--db", path, "job", fmt.Sprint(id), "--status", "applied"); err != nil {
			t.Fatalf("job --status: %v", err)
		}

		out, err := run(t, "--db", path, "jobs", "--status", "applied,offer")
		if err != nil {
			t.Fatalf("jobs: %v", err)
		}

		if !strings.Contains(out, "Data Engineer") || strings.Contains(out, "Go Developer") {
			t.Fatalf("output has the wrong jobs:\n%s", out)
		}
	})

	t.Run("finds jobs by words", func(t *testing.T) {
		t.Parallel()

		path := dbPath(t)
		addJob(t, path, "Go Developer")
		addJob(t, path, "Data Engineer")

		out, err := run(t, "--db", path, "jobs", "--query", "engineer")
		if err != nil {
			t.Fatalf("jobs: %v", err)
		}

		if !strings.Contains(out, "Data Engineer") || strings.Contains(out, "Go Developer") {
			t.Fatalf("output has the wrong jobs:\n%s", out)
		}
	})
}

func TestJobCommand(t *testing.T) {
	t.Parallel()

	t.Run("shows the job with its description", func(t *testing.T) {
		t.Parallel()

		path := dbPath(t)
		id := addJob(t, path, "Go Developer")

		out, err := run(t, "--db", path, "job", fmt.Sprint(id))
		if err != nil {
			t.Fatalf("job: %v", err)
		}

		wants := []string{"Go Developer", "Acme", "hybrid", "https://careers.example.com", "Go and PostgreSQL."}
		for _, want := range wants {
			if !strings.Contains(out, want) {
				t.Errorf("output lacks %q:\n%s", want, out)
			}
		}
	})

	t.Run("changes the status, adds a note and shows both", func(t *testing.T) {
		t.Parallel()

		path := dbPath(t)
		id := addJob(t, path, "Go Developer")

		out, err := run(t, "--db", path, "job", fmt.Sprint(id), "--status", "applied", "--note", "Sent CV")
		if err != nil {
			t.Fatalf("job: %v", err)
		}

		for _, want := range []string{"applied", "new → applied", "Sent CV"} {
			if !strings.Contains(out, want) {
				t.Errorf("output lacks %q:\n%s", want, out)
			}
		}
	})

	t.Run("reports a missing job", func(t *testing.T) {
		t.Parallel()

		_, err := run(t, "--db", dbPath(t), "job", "42")
		if !errors.Is(err, repositories.ErrNotFound) {
			t.Fatalf("err = %v, want ErrNotFound", err)
		}
	})

	t.Run("asks for the job ID", func(t *testing.T) {
		t.Parallel()

		_, err := run(t, "--db", dbPath(t), "job")
		if err == nil || !strings.Contains(err.Error(), "job ID") {
			t.Fatalf("err = %v, want it to ask for the job ID", err)
		}
	})

	t.Run("removes terminal control characters from posting text", func(t *testing.T) {
		t.Parallel()

		path := dbPath(t)
		id := addJob(t, path, "Go Developer\x1b]0;owned\x07\x1b[2J")

		for _, args := range [][]string{{"jobs"}, {"job", fmt.Sprint(id)}} {
			out, err := run(t, append([]string{"--db", path}, args...)...)
			if err != nil {
				t.Fatalf("%v: %v", args, err)
			}

			if strings.ContainsAny(out, "\x1b\x07") {
				t.Errorf("%v: output has control characters: %q", args, out)
			}
		}
	})
}
