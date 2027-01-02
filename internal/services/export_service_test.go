// SPDX-License-Identifier: AGPL-3.0-only

package services_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/hirerelay/hirerelay/internal/domain"
	"github.com/hirerelay/hirerelay/internal/render"
	"github.com/hirerelay/hirerelay/internal/services"
)

func newExportService(folder string) *services.ExportService {
	return services.NewExportService(slog.New(slog.DiscardHandler), folder)
}

func TestExportService_WriteCV(t *testing.T) {
	t.Parallel()

	application := domain.Application{ID: 7, JobID: 3, CV: "# Maria Ivanova\n\n- Go"}
	job := domain.Job{ID: 3, Company: "Acme", Title: "Go Developer"}

	t.Run("logs the path and the size of the file, but not its text", func(t *testing.T) {
		t.Parallel()

		var log bytes.Buffer

		exportService := services.NewExportService(slog.New(slog.NewJSONHandler(&log, nil)), t.TempDir())

		path, err := exportService.WriteCV(t.Context(), application, job, "Maria Ivanova")
		if err != nil {
			t.Fatalf("WriteCV: %v", err)
		}

		info, err := os.Stat(path)
		if err != nil {
			t.Fatalf("stat: %v", err)
		}

		var line struct {
			Msg   string `json:"msg"`
			Path  string `json:"path"`
			Bytes int64  `json:"bytes"`
		}
		if err := json.Unmarshal(log.Bytes(), &line); err != nil {
			t.Fatalf("log %q: %v", log.String(), err)
		}

		if line.Msg != "exported" || line.Path != path || line.Bytes != info.Size() {
			t.Errorf("log = %+v, want exported %s with %d bytes", line, path, info.Size())
		}

		if strings.Contains(log.String(), "- Go") || strings.Count(log.String(), "\n") != 1 {
			t.Errorf("log = %q, want one line without the CV", log.String())
		}
	})

	t.Run("writes the PDF into the folder of the application, named after the user", func(t *testing.T) {
		t.Parallel()

		folder := t.TempDir()

		path, err := newExportService(folder).WriteCV(t.Context(), application, job, "Maria Ivanova")
		if err != nil {
			t.Fatalf("WriteCV: %v", err)
		}

		if want := filepath.Join(folder, "7 Acme Go Developer", "Maria_Ivanova_CV.pdf"); path != want {
			t.Fatalf("path = %q, want %q", path, want)
		}

		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("read the PDF: %v", err)
		}

		if !bytes.HasPrefix(data, []byte("%PDF-")) {
			t.Fatalf("the file is not a PDF: %q", data[:min(len(data), 16)])
		}

		info, err := os.Stat(path)
		if err != nil {
			t.Fatalf("stat: %v", err)
		}

		if runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
			t.Errorf("mode = %v, want 0600", info.Mode().Perm())
		}
	})

	t.Run("a new export replaces the file and leaves no temporary file", func(t *testing.T) {
		t.Parallel()

		exportService := newExportService(t.TempDir())

		first, err := exportService.WriteCV(t.Context(), application, job, "Maria Ivanova")
		if err != nil {
			t.Fatalf("first WriteCV: %v", err)
		}

		changed := application
		changed.CV = "# Maria Ivanova\n\n- Go\n- SQL"

		second, err := exportService.WriteCV(t.Context(), changed, job, "Maria Ivanova")
		if err != nil {
			t.Fatalf("second WriteCV: %v", err)
		}

		if first != second {
			t.Fatalf("paths differ: %q and %q", first, second)
		}

		entries, err := os.ReadDir(filepath.Dir(second))
		if err != nil {
			t.Fatalf("read the folder: %v", err)
		}

		if len(entries) != 1 {
			t.Fatalf("the folder has %d files, want 1: %v", len(entries), entries)
		}
	})

	t.Run("names from the posting and the profile stay inside the export folder", func(t *testing.T) {
		t.Parallel()

		folder := t.TempDir()
		hostile := domain.Job{ID: 3, Company: "../../etc", Title: "Dev\x1b[31m/ops: *lead*?"}

		path, err := newExportService(folder).WriteCV(t.Context(), application, hostile, " ../Maria ")
		if err != nil {
			t.Fatalf("WriteCV: %v", err)
		}

		want := filepath.Join(folder, "7 .. .. etc Dev [31m ops lead", "Maria_CV.pdf")
		if path != want {
			t.Fatalf("path = %q, want %q", path, want)
		}
	})

	t.Run("without a name in the profile the file is CV.pdf", func(t *testing.T) {
		t.Parallel()

		path, err := newExportService(t.TempDir()).WriteCV(t.Context(), application, job, "")
		if err != nil {
			t.Fatalf("WriteCV: %v", err)
		}

		if filepath.Base(path) != "CV.pdf" {
			t.Fatalf("file = %q, want CV.pdf", filepath.Base(path))
		}
	})

	t.Run("an application without a CV gives ErrNoCV", func(t *testing.T) {
		t.Parallel()

		empty := application
		empty.CV = " \n"

		_, err := newExportService(t.TempDir()).WriteCV(t.Context(), empty, job, "Maria")
		if !errors.Is(err, services.ErrNoCV) {
			t.Fatalf("err = %v, want ErrNoCV", err)
		}
	})

	t.Run("a character that the font does not have gives the render error", func(t *testing.T) {
		t.Parallel()

		emoji := application
		emoji.CV = "# Maria 🚀"

		_, err := newExportService(t.TempDir()).WriteCV(t.Context(), emoji, job, "Maria")
		if !errors.Is(err, render.ErrMissingCharacters) {
			t.Fatalf("err = %v, want ErrMissingCharacters", err)
		}
	})

	t.Run("without an export folder the error tells how to give one", func(t *testing.T) {
		t.Parallel()

		_, err := newExportService("").WriteCV(t.Context(), application, job, "Maria")
		if !errors.Is(err, services.ErrNoExportFolder) || !strings.Contains(err.Error(), "HIRERELAY_EXPORT_DIR") {
			t.Fatalf("err = %v, want ErrNoExportFolder that names HIRERELAY_EXPORT_DIR", err)
		}
	})
}
