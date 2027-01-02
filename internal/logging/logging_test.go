// SPDX-License-Identifier: AGPL-3.0-only

package logging_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"testing"

	"github.com/hirerelay/hirerelay/internal/logging"
)

func TestRotate(t *testing.T) {
	t.Parallel()

	t.Run("a file larger than the limit becomes the .1 file and replaces the old one", func(t *testing.T) {
		t.Parallel()

		path := filepath.Join(t.TempDir(), "hirerelay.log")
		writeFile(t, path, "0123456789")
		writeFile(t, path+".1", "old")

		if err := logging.Rotate(path, 5); err != nil {
			t.Fatalf("rotate: %v", err)
		}

		if _, err := os.Stat(path); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("stat %s: %v, want no file", path, err)
		}

		if got := readFile(t, path+".1"); got != "0123456789" {
			t.Errorf(".1 file = %q, want the rotated log", got)
		}
	})

	t.Run("a file within the limit stays", func(t *testing.T) {
		t.Parallel()

		path := filepath.Join(t.TempDir(), "hirerelay.log")
		writeFile(t, path, "01234")

		if err := logging.Rotate(path, 5); err != nil {
			t.Fatalf("rotate: %v", err)
		}

		if got := readFile(t, path); got != "01234" {
			t.Errorf("log = %q, want it unchanged", got)
		}

		if _, err := os.Stat(path + ".1"); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("stat .1 file: %v, want no file", err)
		}
	})

	t.Run("a missing file is no error", func(t *testing.T) {
		t.Parallel()

		if err := logging.Rotate(filepath.Join(t.TempDir(), "missing", "hirerelay.log"), 5); err != nil {
			t.Fatalf("rotate: %v", err)
		}
	})
}

func TestOpenFile(t *testing.T) {
	t.Parallel()

	t.Run("creates the folder and a private file", func(t *testing.T) {
		t.Parallel()

		path := filepath.Join(t.TempDir(), "data", "hirerelay.log")

		file, err := logging.OpenFile(path)
		if err != nil {
			t.Fatalf("open: %v", err)
		}

		closeFile(t, file)

		info, err := os.Stat(path)
		if err != nil {
			t.Fatalf("stat: %v", err)
		}

		if perm := info.Mode().Perm(); runtime.GOOS != "windows" && perm != 0o600 {
			t.Errorf("mode = %o, want 600", perm)
		}
	})

	t.Run("appends to the lines that are there", func(t *testing.T) {
		t.Parallel()

		path := filepath.Join(t.TempDir(), "hirerelay.log")
		writeFile(t, path, "first\n")

		file, err := logging.OpenFile(path)
		if err != nil {
			t.Fatalf("open: %v", err)
		}

		if _, err := file.WriteString("second\n"); err != nil {
			t.Fatalf("write: %v", err)
		}

		closeFile(t, file)

		if got := readFile(t, path); got != "first\nsecond\n" {
			t.Errorf("log = %q, want both lines", got)
		}
	})
}

func TestNewSessionID(t *testing.T) {
	t.Parallel()

	first, second := logging.NewSessionID(), logging.NewSessionID()

	if !regexp.MustCompile(`^[0-9a-f]{8}$`).MatchString(first) {
		t.Errorf("session ID = %q, want eight hex characters", first)
	}

	if first == second {
		t.Errorf("two session IDs are both %q, want different ones", first)
	}
}

func TestCalls(t *testing.T) {
	t.Parallel()

	t.Run("each call gets the next number", func(t *testing.T) {
		t.Parallel()

		var calls logging.Calls

		var stderr, file bytes.Buffer

		logger := logging.NewWithFile("3f9a0c1e", slog.LevelWarn, &stderr, &file)

		for range 2 {
			logger.InfoContext(calls.Start(t.Context()), "tool call")
		}

		records := decodeLines(t, &file)
		if len(records) != 2 {
			t.Fatalf("log has %d lines, want 2:\n%s", len(records), file.String())
		}

		for i, record := range records {
			if want := float64(i + 1); record["call"] != want {
				t.Errorf("line %d: call = %v, want %v", i+1, record["call"], want)
			}
		}
	})

	t.Run("parallel calls get different numbers", func(t *testing.T) {
		t.Parallel()

		var (
			calls   logging.Calls
			workers sync.WaitGroup
			file    bytes.Buffer
		)

		logger := logging.NewWithFile("3f9a0c1e", slog.LevelWarn, &bytes.Buffer{}, &file)

		for range 50 {
			workers.Go(func() { logger.InfoContext(calls.Start(t.Context()), "tool call") })
		}

		workers.Wait()

		seen := make(map[float64]bool)
		for _, record := range decodeLines(t, &file) {
			call, _ := record["call"].(float64)
			if seen[call] {
				t.Errorf("call %v appears twice", call)
			}

			seen[call] = true
		}

		if len(seen) != 50 {
			t.Errorf("log has %d different calls, want 50", len(seen))
		}
	})
}

func TestNewWithFile(t *testing.T) {
	t.Parallel()

	t.Run("the file gets JSON lines from Info up and stderr gets text from Warn up", func(t *testing.T) {
		t.Parallel()

		var stderr, file bytes.Buffer

		logger := logging.NewWithFile("3f9a0c1e", slog.LevelWarn, &stderr, &file)
		ctx := new(logging.Calls).Start(t.Context())

		logger.DebugContext(ctx, "debug detail")
		logger.InfoContext(ctx, "tool call", "tool", "get_job", "duration_ms", 3)
		logger.WarnContext(ctx, "rotate the log", "error", "denied")

		records := decodeLines(t, &file)
		if len(records) != 2 {
			t.Fatalf("file has %d lines, want Info and Warn:\n%s", len(records), file.String())
		}

		want := map[string]any{
			"level": "INFO", "msg": "tool call", "session": "3f9a0c1e", "call": float64(1),
			"tool": "get_job", "duration_ms": float64(3),
		}
		for key, value := range want {
			if records[0][key] != value {
				t.Errorf("%s = %v, want %v", key, records[0][key], value)
			}
		}

		text := stderr.String()
		if strings.Count(text, "\n") != 1 ||
			!strings.Contains(text, `level=WARN msg="rotate the log" session=3f9a0c1e`) {
			t.Errorf("stderr = %q, want only the Warn line as text with the session", text)
		}
	})

	t.Run("the call number comes before the attributes of the line", func(t *testing.T) {
		t.Parallel()

		var file bytes.Buffer

		logger := logging.NewWithFile("3f9a0c1e", slog.LevelWarn, &bytes.Buffer{}, &file)
		logger.InfoContext(new(logging.Calls).Start(t.Context()), "fetch", "target", "remotive")

		line := file.String()
		if !strings.Contains(line, `"session":"3f9a0c1e","call":1,"target":"remotive"`) {
			t.Errorf("line = %s, want session, call and then the attributes", line)
		}
	})

	t.Run("a line outside a call has no call number", func(t *testing.T) {
		t.Parallel()

		var file bytes.Buffer

		logger := logging.NewWithFile("3f9a0c1e", slog.LevelWarn, &bytes.Buffer{}, &file)
		logger.InfoContext(t.Context(), "command started")

		if records := decodeLines(t, &file); len(records) != 1 || records[0]["call"] != nil {
			t.Errorf("file = %s, want one line without call", file.String())
		}
	})

	t.Run("at Debug both get Debug", func(t *testing.T) {
		t.Parallel()

		var stderr, file bytes.Buffer

		logger := logging.NewWithFile("3f9a0c1e", slog.LevelDebug, &stderr, &file)
		logger.DebugContext(t.Context(), "debug detail")

		if !strings.Contains(file.String(), `"level":"DEBUG"`) {
			t.Errorf("file = %q, want the Debug line", file.String())
		}

		if !strings.Contains(stderr.String(), "level=DEBUG") {
			t.Errorf("stderr = %q, want the Debug line", stderr.String())
		}
	})
}

func TestNew(t *testing.T) {
	t.Parallel()

	var stderr bytes.Buffer

	logger := logging.New("3f9a0c1e", slog.LevelWarn, &stderr)
	logger.InfoContext(t.Context(), "command started")
	logger.WarnContext(t.Context(), "busy")

	if text := stderr.String(); strings.Contains(text, "command started") || !strings.Contains(text, "busy") {
		t.Errorf("stderr = %q, want only the Warn line", text)
	}
}

func decodeLines(t *testing.T, buffer *bytes.Buffer) []map[string]any {
	t.Helper()

	var records []map[string]any

	for line := range strings.Lines(buffer.String()) {
		var record map[string]any
		if err := json.Unmarshal([]byte(line), &record); err != nil {
			t.Fatalf("line %q is not JSON: %v", line, err)
		}

		records = append(records, record)
	}

	return records
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()

	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}

func readFile(t *testing.T, path string) string {
	t.Helper()

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}

	return string(data)
}

func closeFile(t *testing.T, file *os.File) {
	t.Helper()

	if err := file.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}
}
