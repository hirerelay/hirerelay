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
// DoctorCommand reports it and does not create it.
type DoctorCommand struct {
	dbPath       string
	latestSchema int
	version      string
	open         OpenDatabaseFunc
	out          io.Writer
}

func NewDoctorCommand(
	dbPath string, latestSchema int, version string, open OpenDatabaseFunc, out io.Writer,
) *DoctorCommand {
	return &DoctorCommand{dbPath: dbPath, latestSchema: latestSchema, version: version, open: open, out: out}
}

func (c *DoctorCommand) Run(ctx context.Context) error {
	r := &report{printer: printer{out: c.out}}
	r.printf("hirerelay %s (%s, %s/%s)\n", c.version, runtime.Version(), runtime.GOOS, runtime.GOARCH)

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
