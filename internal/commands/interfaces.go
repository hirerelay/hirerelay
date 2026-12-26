// SPDX-License-Identifier: AGPL-3.0-only

// Package commands contains the actions of the CLI commands.
package commands

import (
	"context"

	"github.com/hirerelay/hirerelay/internal/domain"
	"github.com/hirerelay/hirerelay/internal/harness"
	"github.com/hirerelay/hirerelay/internal/services"
)

type Database interface {
	Path() string
	SchemaVersion(ctx context.Context) (int, error)
	JournalMode(ctx context.Context) (string, error)
	CheckWritable(ctx context.Context) error
}

// OpenDatabaseFunc opens the configured database. If necessary, it creates and migrates the database.
type OpenDatabaseFunc func(ctx context.Context) (Database, error)

type JobService interface {
	Add(ctx context.Context, manual domain.ManualJob) (services.AddedJob, error)
	Matching(ctx context.Context, filter domain.JobFilter) (services.JobPage, error)
	ByID(ctx context.Context, id int64) (services.JobDetails, error)
	Update(ctx context.Context, id int64, update domain.JobUpdate) (services.JobDetails, error)
}

type WatchlistService interface {
	Add(ctx context.Context, address string) (domain.Board, error)
	Remove(ctx context.Context, id int64) error
	Boards(ctx context.Context) ([]domain.Board, error)
}

type SearchService interface {
	Run(ctx context.Context) (services.SearchReport, error)
}

type HarnessConnector interface {
	Statuses(server harness.Server) []harness.Status
	Connect(ctx context.Context, name harness.Name, server harness.Server, dryRun bool) (harness.Change, error)
}

// MCPServerFunc gives the command that a harness runs to start this hirerelay.
type MCPServerFunc func() (harness.Server, error)
