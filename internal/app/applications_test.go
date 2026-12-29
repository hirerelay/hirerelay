// SPDX-License-Identifier: AGPL-3.0-only

package app_test

import (
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hirerelay/hirerelay/internal/db"
	"github.com/hirerelay/hirerelay/internal/domain"
	"github.com/hirerelay/hirerelay/internal/repositories"
)

// addApplication saves an application for the job and marks it as sent if sent is true.
func addApplication(t *testing.T, path string, application domain.Application, sent bool) int64 {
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

	repository := repositories.NewApplicationRepository(database)

	added, err := repository.Add(t.Context(), application)
	if err != nil {
		t.Fatalf("add application: %v", err)
	}

	if sent {
		if _, err := repository.MarkSent(t.Context(), added.ID); err != nil {
			t.Fatalf("mark application %d as sent: %v", added.ID, err)
		}
	}

	return added.ID
}

func TestApplicationsCommand(t *testing.T) {
	t.Parallel()

	t.Run("without applications tells how to make one", func(t *testing.T) {
		t.Parallel()

		output, err := run(t, "--db", dbPath(t), "applications")
		if err != nil || !strings.Contains(output, "There are no applications yet.") {
			t.Fatalf("applications: err = %v, output:\n%s", err, output)
		}
	})

	t.Run("lists the applications with their jobs and filters by state", func(t *testing.T) {
		t.Parallel()

		path := dbPath(t)
		jobID := addJob(t, path, "Go Developer")
		draft := addApplication(t, path, domain.Application{JobID: jobID, Channel: domain.ChannelEmail}, false)
		sent := addApplication(t, path, domain.Application{JobID: jobID, Channel: domain.ChannelLinkedIn}, true)

		output, err := run(t, "--db", path, "applications")
		if err != nil {
			t.Fatalf("applications: %v", err)
		}

		for _, want := range []string{"STATE", "draft", "sent", "linkedin", fmt.Sprintf("#%d Go Developer", jobID)} {
			if !strings.Contains(output, want) {
				t.Errorf("output has no %q:\n%s", want, output)
			}
		}

		output, err = run(t, "--db", path, "applications", "--state", "draft")
		if err != nil {
			t.Fatalf("applications --state draft: %v", err)
		}

		if !strings.Contains(output, fmt.Sprintf("%d  ", draft)) || strings.Contains(output, "linkedin") {
			t.Fatalf("applications --state draft has more than draft %d (sent %d):\n%s", draft, sent, output)
		}
	})

	t.Run("export writes the CV as a PDF into the export folder and prints the path", func(t *testing.T) {
		t.Parallel()

		path, exportDir := dbPath(t), t.TempDir()
		jobID := addJob(t, path, "Go Developer")
		application := domain.Application{JobID: jobID, Channel: domain.ChannelEmail, CV: "# Maria"}
		id := addApplication(t, path, application, false)

		output, err := run(t, "--db", path, "--export-dir", exportDir, "applications", "export", fmt.Sprint(id))
		if err != nil {
			t.Fatalf("applications export: %v", err)
		}

		pdfPath := filepath.Join(exportDir, fmt.Sprintf("%d Acme Go Developer", id), "CV.pdf")
		if !strings.Contains(output, "Go Developer at Acme") || !strings.Contains(output, pdfPath) {
			t.Fatalf("output has no job or no %s:\n%s", pdfPath, output)
		}

		if _, err := os.Stat(pdfPath); err != nil {
			t.Fatalf("the PDF is not there: %v", err)
		}
	})

	t.Run("export of an application without a CV says so", func(t *testing.T) {
		t.Parallel()

		path := dbPath(t)
		jobID := addJob(t, path, "Go Developer")
		id := addApplication(t, path, domain.Application{JobID: jobID, Channel: domain.ChannelEmail}, false)

		_, err := run(t, "--db", path, "--export-dir", t.TempDir(), "applications", "export", fmt.Sprint(id))
		if err == nil || !strings.Contains(err.Error(), "has no CV text") {
			t.Fatalf("err = %v, want the missing CV", err)
		}
	})

	t.Run("refuses an unknown state", func(t *testing.T) {
		t.Parallel()

		_, err := run(t, "--db", dbPath(t), "applications", "--state", "archived")
		if err == nil || !strings.Contains(err.Error(), "use one of: draft, sent") {
			t.Fatalf("err = %v, want the valid states", err)
		}
	})

	t.Run("job shows the applications for the job", func(t *testing.T) {
		t.Parallel()

		path := dbPath(t)
		jobID := addJob(t, path, "Go Developer")
		recipient := "hr@acme.example\x1b[31m"
		id := addApplication(t, path, domain.Application{
			JobID: jobID, Channel: domain.ChannelEmail, Recipient: recipient,
		}, true)

		output, err := run(t, "--db", path, "job", fmt.Sprint(jobID))
		if err != nil {
			t.Fatalf("job: %v", err)
		}

		if !strings.Contains(output, "Applications:") || !strings.Contains(output, fmt.Sprintf("#%d  sent ", id)) ||
			!strings.Contains(output, "email to hr@acme.example") || strings.Contains(output, "\x1b") {
			t.Fatalf("job output:\n%q", output)
		}
	})
}
