// SPDX-License-Identifier: AGPL-3.0-only

// Package commands contains the actions of the CLI commands.
package commands

import "context"

// Database is the part of an open database that the commands use.
type Database interface {
	Path() string
	SchemaVersion(ctx context.Context) (int, error)
	JournalMode(ctx context.Context) (string, error)
	CheckWritable(ctx context.Context) error
}

// OpenDatabaseFunc opens the configured database. If necessary, it creates and
// migrates the database.
type OpenDatabaseFunc func(ctx context.Context) (Database, error)
