// SPDX-License-Identifier: AGPL-3.0-only

package app_test

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hirerelay/hirerelay/internal/app"
	"github.com/hirerelay/hirerelay/internal/commands"
)

func run(t *testing.T, args ...string) (string, error) {
	t.Helper()

	var out bytes.Buffer
	err := app.Run(t.Context(), append([]string{"hirerelay"}, args...), strings.NewReader(""), &out, io.Discard)

	return out.String(), err
}

func dbPath(t *testing.T) string {
	t.Helper()

	return filepath.Join(t.TempDir(), "data", "hirerelay.db")
}

func TestInit(t *testing.T) {
	t.Parallel()

	t.Run("creates the database and says what to do next", func(t *testing.T) {
		t.Parallel()

		path := dbPath(t)

		out, err := run(t, "--db", path, "init")
		if err != nil {
			t.Fatalf("init: %v", err)
		}

		if _, err := os.Stat(path); err != nil {
			t.Fatalf("database file: %v", err)
		}

		for _, want := range []string{"Created database", path, "hirerelay doctor"} {
			if !strings.Contains(out, want) {
				t.Errorf("output lacks %q:\n%s", want, out)
			}
		}
	})

	t.Run("running it again keeps the database and says so", func(t *testing.T) {
		t.Parallel()

		path := dbPath(t)

		if _, err := run(t, "--db", path, "init"); err != nil {
			t.Fatalf("first init: %v", err)
		}

		out, err := run(t, "--db", path, "init")
		if err != nil {
			t.Fatalf("second init: %v", err)
		}

		if !strings.Contains(out, "already initialized") {
			t.Fatalf("output = %q, want it to say the database already exists", out)
		}
	})
}

func TestDoctor(t *testing.T) {
	t.Parallel()

	t.Run("passes after init", func(t *testing.T) {
		t.Parallel()

		path := dbPath(t)

		if _, err := run(t, "--db", path, "init"); err != nil {
			t.Fatalf("init: %v", err)
		}

		out, err := run(t, "--db", path, "doctor")
		if err != nil {
			t.Fatalf("doctor: %v\n%s", err, out)
		}

		if strings.Contains(out, "FAIL") {
			t.Fatalf("doctor reported a failure:\n%s", out)
		}

		wants := []string{"database", "schema", "journal", "wal", "writable", logPathOf(path), "JSON Lines"}
		for _, want := range wants {
			if !strings.Contains(out, want) {
				t.Errorf("output lacks %q:\n%s", want, out)
			}
		}
	})

	t.Run("reports a missing database without creating it", func(t *testing.T) {
		t.Parallel()

		path := dbPath(t)

		out, err := run(t, "--db", path, "doctor")
		if !errors.Is(err, commands.ErrDoctorFailed) {
			t.Fatalf("err = %v, want ErrDoctorFailed", err)
		}

		if !strings.Contains(out, "hirerelay init") {
			t.Errorf("output doesn't point to init:\n%s", out)
		}

		if !strings.Contains(out, "no log yet") {
			t.Errorf("output doesn't say that there is no log:\n%s", out)
		}

		if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("doctor created the database (stat err = %v)", err)
		}
	})
}

func TestVersionFlag(t *testing.T) {
	t.Parallel()

	out, err := run(t, "--version")
	if err != nil {
		t.Fatalf("--version: %v", err)
	}

	if !strings.HasPrefix(out, "hirerelay version ") {
		t.Fatalf("output = %q, want it to start with \"hirerelay version \"", out)
	}
}

func TestDBPathFromEnvironment(t *testing.T) {
	path := dbPath(t)
	t.Setenv("HIRERELAY_DB", path)

	if _, err := run(t, "init"); err != nil {
		t.Fatalf("init: %v", err)
	}

	if _, err := os.Stat(path); err != nil {
		t.Fatalf("HIRERELAY_DB was ignored: %v", err)
	}
}
