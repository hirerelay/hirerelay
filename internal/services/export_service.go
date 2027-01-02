// SPDX-License-Identifier: AGPL-3.0-only

package services

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"unicode"

	"github.com/hirerelay/hirerelay/internal/domain"
	"github.com/hirerelay/hirerelay/internal/render"
)

const (
	cvFileSuffix      = "_CV.pdf"
	cvFileWithoutName = "CV.pdf"
	maxFileNameRunes  = 80
	privateFolderMode = 0o700
	unsafeFileRunes   = `/\:*?"<>|`
)

var (
	ErrNoExportFolder = errors.New("there is no folder for exports; give one with --export-dir or " +
		"HIRERELAY_EXPORT_DIR")
	ErrNoCV = errors.New("the application has no CV text; save the CV with the application first")
)

// ExportService owns the export folder: it writes the files that the user sends, such as the PDF of a CV. Each
// application gets its own folder in it. It logs the path and the size of each file that it writes.
type ExportService struct {
	logger *slog.Logger
	folder string
}

func NewExportService(logger *slog.Logger, folder string) *ExportService {
	return &ExportService{logger: logger, folder: folder}
}

// WriteCV renders the CV of an application as a PDF and gives the path of the file. The file is named after the user,
// because the recruiter sees the name. A new export replaces the file.
func (s *ExportService) WriteCV(
	ctx context.Context, application domain.Application, job domain.Job, name string,
) (string, error) {
	if s.folder == "" {
		return "", ErrNoExportFolder
	}

	if strings.TrimSpace(application.CV) == "" {
		return "", fmt.Errorf("application %d: %w", application.ID, ErrNoCV)
	}

	name = strings.TrimSpace(name)

	data, err := render.PDF(application.CV, render.Metadata{Title: cvTitleOf(name), Author: name})
	if err != nil {
		return "", fmt.Errorf("application %d: %w", application.ID, err)
	}

	if err := ctx.Err(); err != nil {
		return "", err
	}

	folderName := fileNameOf(fmt.Sprintf("%d %s %s", application.ID, job.Company, job.Title))
	folder := filepath.Join(s.folder, folderName)
	path := filepath.Join(folder, cvFileNameOf(name))

	if err := os.MkdirAll(folder, privateFolderMode); err != nil {
		return "", exportFolderError(err, folder)
	}

	if err := replaceFile(path, data); err != nil {
		return "", exportFolderError(err, folder)
	}

	s.logger.InfoContext(ctx, "exported", "path", path, "bytes", len(data))

	return path, nil
}

// replaceFile writes the data into a temporary file next to the path and renames it, so a reader never sees half a
// file. The temporary file has mode 0600.
func replaceFile(path string, data []byte) error {
	temporary, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".*")
	if err != nil {
		return err
	}

	_, writeErr := temporary.Write(data)
	closeErr := temporary.Close()

	if err := errors.Join(writeErr, closeErr); err != nil {
		return errors.Join(err, os.Remove(temporary.Name()))
	}

	if err := os.Rename(temporary.Name(), path); err != nil {
		return errors.Join(err, os.Remove(temporary.Name()))
	}

	return nil
}

func exportFolderError(err error, folder string) error {
	if errors.Is(err, fs.ErrPermission) {
		const format = "write to %s: %w; allow the access to the folder, or give a different folder with " +
			"--export-dir or HIRERELAY_EXPORT_DIR"

		return fmt.Errorf(format, folder, err)
	}

	return fmt.Errorf("write to %s: %w", folder, err)
}

func cvTitleOf(name string) string {
	if name == "" {
		return "CV"
	}

	return name + " CV"
}

func cvFileNameOf(name string) string {
	cleaned := fileNameOf(name)
	if cleaned == "" {
		return cvFileWithoutName
	}

	return strings.ReplaceAll(cleaned, " ", "_") + cvFileSuffix
}

// fileNameOf makes a text safe as a file name on all file systems: no path separators, no characters that Windows
// refuses, no control characters, no dots or spaces at the ends, and at most 80 characters. The text can come from a
// posting.
func fileNameOf(text string) string {
	safe := strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || strings.ContainsRune(unsafeFileRunes, r) {
			return ' '
		}

		return r
	}, text)

	runes := []rune(strings.Join(strings.Fields(safe), " "))
	if len(runes) > maxFileNameRunes {
		runes = runes[:maxFileNameRunes]
	}

	return strings.Trim(string(runes), " .")
}
