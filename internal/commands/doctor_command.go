// SPDX-License-Identifier: AGPL-3.0-only

package commands

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"runtime"
)

var ErrDoctorFailed = errors.New("doctor found problems")

// DoctorCommand checks the installation. It does not change what it checks. If the database does not exist,
// DoctorCommand reports it and does not create it. It shows where the log file is, for a bug report.
type DoctorCommand struct {
	dbPath       string
	logPath      string
	latestSchema int
	version      string
	open         OpenDatabaseFunc
	out          io.Writer
}

func NewDoctorCommand(
	dbPath, logPath string, latestSchema int, version string, open OpenDatabaseFunc, out io.Writer,
) *DoctorCommand {
	return &DoctorCommand{
		dbPath: dbPath, logPath: logPath, latestSchema: latestSchema, version: version, open: open, out: out,
	}
}

func (c *DoctorCommand) Run(ctx context.Context) error {
	r := &report{printer: printer{out: c.out}}
	r.printf("hirerelay %s (%s, %s/%s)\n", c.version, runtime.Version(), runtime.GOOS, runtime.GOARCH)

	switch info, err := os.Stat(c.logPath); {
	case errors.Is(err, fs.ErrNotExist):
		r.pass("log", "no log yet; it will be at %s", c.logPath)
	case err != nil:
		r.fail("log", "%v", err)
	default:
		r.pass("log", "%s (JSON Lines, %s)", c.logPath, readableSize(info.Size()))
	}

	if _, err := os.Stat(c.dbPath); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			r.fail("database", "not found at %s; create it with: hirerelay init", c.dbPath)
		} else {
			r.fail("database", "%v", err)
		}

		return r.result()
	}

	database, err := c.open(ctx)
	if err != nil {
		r.fail("database", "%v", err)
		return r.result()
	}

	r.pass("database", "%s", database.Path())

	if schema, err := database.SchemaVersion(ctx); err != nil {
		r.fail("schema", "%v", err)
	} else {
		r.pass("schema", "version %d (this binary: %d)", schema, c.latestSchema)
	}

	switch mode, err := database.JournalMode(ctx); {
	case err != nil:
		r.fail("journal", "%v", err)
	case mode != "wal":
		r.fail("journal", "%s, want wal: the MCP server and the web UI can't share the file safely", mode)
	default:
		r.pass("journal", "%s", mode)
	}

	if err := database.CheckWritable(ctx); err != nil {
		r.fail("writable", "%v", err)
	} else {
		r.pass("writable", "yes")
	}

	return r.result()
}

func readableSize(size int64) string {
	const kilobyte, megabyte = 1 << 10, 1 << 20

	switch {
	case size >= megabyte:
		return fmt.Sprintf("%.1f MB", float64(size)/megabyte)
	case size >= kilobyte:
		return fmt.Sprintf("%.1f KB", float64(size)/kilobyte)
	default:
		return fmt.Sprintf("%d bytes", size)
	}
}

type report struct {
	printer
	failed bool
}

func (r *report) pass(check, format string, args ...any) {
	r.printf("  ok    %-9s %s\n", check, fmt.Sprintf(format, args...))
}

func (r *report) fail(check, format string, args ...any) {
	r.failed = true
	r.printf("  FAIL  %-9s %s\n", check, fmt.Sprintf(format, args...))
}

func (r *report) result() error {
	if r.err != nil {
		return r.err
	}

	if r.failed {
		return ErrDoctorFailed
	}

	return nil
}
