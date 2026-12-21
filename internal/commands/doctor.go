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

// ErrDoctorFailed tells that one or more checks failed.
var ErrDoctorFailed = errors.New("doctor found problems")

// Doctor checks the installation. It does not change what it checks. If the
// database does not exist, Doctor reports it and does not create it.
type Doctor struct {
	path         string
	latestSchema int
	version      string
	open         OpenDatabaseFunc
	out          io.Writer
}

func NewDoctor(path string, latestSchema int, version string, open OpenDatabaseFunc, out io.Writer) *Doctor {
	return &Doctor{path: path, latestSchema: latestSchema, version: version, open: open, out: out}
}

func (c *Doctor) Run(ctx context.Context) error {
	r := &report{out: c.out}
	r.printf("hirerelay %s (%s, %s/%s)", c.version, runtime.Version(), runtime.GOOS, runtime.GOARCH)

	if _, err := os.Stat(c.path); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			r.fail("database", "not found at %s; create it with: hirerelay init", c.path)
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
	out    io.Writer
	failed bool
	err    error
}

func (r *report) pass(check, format string, args ...any) {
	r.printf("  ok    %-9s %s", check, fmt.Sprintf(format, args...))
}

func (r *report) fail(check, format string, args ...any) {
	r.failed = true
	r.printf("  FAIL  %-9s %s", check, fmt.Sprintf(format, args...))
}

func (r *report) printf(format string, args ...any) {
	if r.err != nil {
		return
	}

	_, r.err = fmt.Fprintf(r.out, format+"\n", args...)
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
