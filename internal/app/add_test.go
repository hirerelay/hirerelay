// SPDX-License-Identifier: AGPL-3.0-only

package app_test

import (
	"bytes"
	"errors"
	"io"
	"strings"
	"testing"

	"github.com/hirerelay/hirerelay/internal/app"
	"github.com/hirerelay/hirerelay/internal/commands"
	"github.com/hirerelay/hirerelay/internal/domain"
)

func runWithInput(t *testing.T, input string, args ...string) (string, error) {
	t.Helper()

	var out bytes.Buffer
	err := app.Run(t.Context(), append([]string{"hirerelay"}, args...), strings.NewReader(input), &out, io.Discard)

	return out.String(), err
}

func TestAddCommand(t *testing.T) {
	t.Parallel()

	t.Run("adds a posting from another site once", func(t *testing.T) {
		t.Parallel()

		path := dbPath(t)
		args := []string{
			"--db", path, "add", "https://www.linkedin.com/jobs/view/4012345678/?trk=public",
			"--title", "Platform Engineer", "--company", "Zeta", "--workplace", "hybrid",
			"--description", "Run Kubernetes.",
		}

		out, err := run(t, args...)
		if err != nil {
			t.Fatalf("add: %v", err)
		}

		wants := []string{
			"Added job #1.", "Platform Engineer", "https://www.linkedin.com/jobs/view/4012345678",
			"Source:    manual", "Run Kubernetes.",
		}
		for _, want := range wants {
			if !strings.Contains(out, want) {
				t.Errorf("output does not contain %q:\n%s", want, out)
			}
		}

		again, err := run(t, args...)
		if err != nil || !strings.Contains(again, "Job #1 is in the list already and did not change.") {
			t.Fatalf("second add: err = %v, output:\n%s", err, again)
		}
	})

	t.Run("reads the text of a post from stdin and shows no empty fields", func(t *testing.T) {
		t.Parallel()

		out, err := runWithInput(t, "Remote Go job.\nWrite to @acme_hr.\n",
			"--db", dbPath(t), "add", "--title", "Go Developer", "--description", "-")
		if err != nil {
			t.Fatalf("add: %v", err)
		}

		if !strings.Contains(out, "Write to @acme_hr.") || strings.Contains(out, "URL:") ||
			strings.Contains(out, "Company:") || strings.Contains(out, "Location:") {
			t.Fatalf("output:\n%s", out)
		}
	})

	t.Run("without input or without a title it tells what to give", func(t *testing.T) {
		t.Parallel()

		if _, err := run(t, "--db", dbPath(t), "add"); !errors.Is(err, commands.ErrNoJobInput) {
			t.Errorf("no input: err = %v, want ErrNoJobInput", err)
		}

		_, err := run(t, "--db", dbPath(t), "add", "https://t.me/remote_jobs/12")
		if !errors.Is(err, domain.ErrNoJobTitle) || !strings.Contains(err.Error(), "--title") {
			t.Errorf("no title: err = %v, want ErrNoJobTitle with a hint about --title", err)
		}
	})
}
