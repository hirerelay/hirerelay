// SPDX-License-Identifier: AGPL-3.0-only

package app_test

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"
)

type logLine map[string]any

func readLog(t *testing.T, dbPath string) []logLine {
	t.Helper()

	data, err := os.ReadFile(logPathOf(dbPath))
	if err != nil {
		t.Fatalf("read the log: %v", err)
	}

	var lines []logLine

	for text := range strings.Lines(string(data)) {
		var line logLine
		if err := json.Unmarshal([]byte(text), &line); err != nil {
			t.Fatalf("log line %q is not JSON: %v", text, err)
		}

		lines = append(lines, line)
	}

	return lines
}

func logPathOf(dbPath string) string {
	return filepath.Join(filepath.Dir(dbPath), "hirerelay.log")
}

func linesWithMessage(lines []logLine, message string) []logLine {
	var found []logLine

	for _, line := range lines {
		if line["msg"] == message {
			found = append(found, line)
		}
	}

	return found
}

func onlyLineWithMessage(t *testing.T, lines []logLine, message string) logLine {
	t.Helper()

	found := linesWithMessage(lines, message)
	if len(found) != 1 {
		t.Fatalf("log has %d lines %q, want 1: %v", len(found), message, lines)
	}

	return found[0]
}

func TestLog(t *testing.T) {
	t.Parallel()

	t.Run("a command writes its start and end as JSON lines next to the database", func(t *testing.T) {
		t.Parallel()

		path := dbPath(t)

		if _, err := run(t, "--db", path, "jobs"); err != nil {
			t.Fatalf("jobs: %v", err)
		}

		info, err := os.Stat(logPathOf(path))
		if err != nil {
			t.Fatalf("stat the log: %v", err)
		}

		if perm := info.Mode().Perm(); runtime.GOOS != "windows" && perm != 0o600 {
			t.Errorf("log mode = %o, want 600", perm)
		}

		lines := readLog(t, path)
		started := onlyLineWithMessage(t, lines, "command started")
		finished := onlyLineWithMessage(t, lines, "command finished")

		session, _ := started["session"].(string)
		if !regexp.MustCompile(`^[0-9a-f]{8}$`).MatchString(session) {
			t.Errorf("session = %q, want eight hex characters", session)
		}

		for _, line := range lines {
			if line["session"] != session || line["call"] != float64(1) {
				t.Errorf("line %v: want session %s and call 1", line, session)
			}
		}

		for key, want := range map[string]any{"command": "jobs", "db": path, "level": "INFO"} {
			if started[key] != want {
				t.Errorf("start: %s = %v, want %v", key, started[key], want)
			}
		}

		for _, key := range []string{"version", "platform", "export_dir", "pid"} {
			if started[key] == nil {
				t.Errorf("start lacks %s: %v", key, started)
			}
		}

		if finished["command"] != "jobs" || finished["duration_ms"] == nil || finished["error"] != nil {
			t.Errorf("end = %v, want the command, its duration and no error", finished)
		}
	})

	t.Run("the first command logs the migrations that it applies", func(t *testing.T) {
		t.Parallel()

		path := dbPath(t)

		if _, err := run(t, "--db", path, "init"); err != nil {
			t.Fatalf("init: %v", err)
		}

		lines := readLog(t, path)
		if started := onlyLineWithMessage(t, lines, "command started"); started["command"] != "init" {
			t.Errorf("start = %v, want the command init", started)
		}

		if len(linesWithMessage(lines, "applied migration")) == 0 {
			t.Errorf("log has no applied migration: %v", lines)
		}
	})

	t.Run("a subcommand is logged with its full name", func(t *testing.T) {
		t.Parallel()

		path := dbPath(t)

		if _, err := run(t, "--db", path, "searches", "save", "backend", "--title", "backend"); err != nil {
			t.Fatalf("searches save: %v", err)
		}

		started := onlyLineWithMessage(t, readLog(t, path), "command started")
		if started["command"] != "searches save" {
			t.Errorf("command = %v, want searches save", started["command"])
		}
	})

	t.Run("a failed command logs its error", func(t *testing.T) {
		t.Parallel()

		path := dbPath(t)

		_, runErr := run(t, "--db", path, "job", "42")
		if runErr == nil {
			t.Fatal("job 42: no error, want not found")
		}

		finished := onlyLineWithMessage(t, readLog(t, path), "command finished")
		if finished["error"] != runErr.Error() {
			t.Errorf("error = %v, want %q", finished["error"], runErr.Error())
		}
	})

	t.Run("the log of each run is appended with its own session", func(t *testing.T) {
		t.Parallel()

		path := dbPath(t)

		for range 2 {
			if _, err := run(t, "--db", path, "jobs"); err != nil {
				t.Fatalf("jobs: %v", err)
			}
		}

		starts := linesWithMessage(readLog(t, path), "command started")
		if len(starts) != 2 || starts[0]["session"] == starts[1]["session"] {
			t.Errorf("starts = %v, want two with different sessions", starts)
		}
	})

	t.Run("doctor makes no log file", func(t *testing.T) {
		t.Parallel()

		path := dbPath(t)

		if _, err := run(t, "--db", path, "doctor"); err == nil {
			t.Fatal("doctor: no error, want a missing database")
		}

		if _, err := os.Stat(filepath.Dir(path)); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("stat the data folder: %v, want no folder", err)
		}
	})
}
