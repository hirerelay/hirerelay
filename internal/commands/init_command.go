// SPDX-License-Identifier: AGPL-3.0-only

package commands

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
)

// InitCommand creates the database. If the database exists, InitCommand only reports it.
type InitCommand struct {
	dbPath string
	open   OpenDatabaseFunc
	out    io.Writer
}

func NewInitCommand(dbPath string, open OpenDatabaseFunc, out io.Writer) *InitCommand {
	return &InitCommand{dbPath: dbPath, open: open, out: out}
}

func (c *InitCommand) Run(ctx context.Context) error {
	_, statErr := os.Stat(c.dbPath)
	existed := !errors.Is(statErr, fs.ErrNotExist)

	database, err := c.open(ctx)
	if err != nil {
		return err
	}

	schema, err := database.SchemaVersion(ctx)
	if err != nil {
		return err
	}

	if existed {
		_, err = fmt.Fprintf(c.out, "Database already initialized: %s (schema %d)\n", database.Path(), schema)
	} else {
		_, err = fmt.Fprintf(c.out, "Created database: %s (schema %d)\n", database.Path(), schema)
	}

	if err != nil {
		return err
	}

	_, err = fmt.Fprintln(c.out, "Check the setup with: hirerelay doctor")

	return err
}
