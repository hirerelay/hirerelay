// SPDX-License-Identifier: AGPL-3.0-only

// Package commands contains the actions of the CLI commands.
package commands

import (
	"context"

	"github.com/hirerelay/hirerelay/internal/domain"
	"github.com/hirerelay/hirerelay/internal/harness"
	"github.com/hirerelay/hirerelay/internal/services"
	"github.com/hirerelay/hirerelay/internal/usecases"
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
	Update(ctx context.Context, id int64, update domain.JobUpdate) (services.JobDetails, error)
}

type WatchlistService interface {
	Remove(ctx context.Context, id int64) error
	CareerPages(ctx context.Context) ([]domain.CareerPage, error)
}

type SearchUseCase interface {
	Run(ctx context.Context) (usecases.SearchReport, error)
}

type SavedSearchService interface {
	Save(ctx context.Context, name string, criteria domain.JobCriteria) (domain.SavedSearch, bool, error)
	Remove(ctx context.Context, name string) error
}

type ProfileService interface {
	Current(ctx context.Context) (domain.ProfileVersion, error)
}

type JobUseCase interface {
	Details(ctx context.Context, id int64) (usecases.JobDetails, error)
	Matching(ctx context.Context, filter domain.JobFilter, searchName string) (services.JobPage, error)
	Add(ctx context.Context, manual domain.ManualJob) (services.AddedJob, error)
}

type ApplicationUseCase interface {
	Export(ctx context.Context, id int64) (usecases.ExportedApplication, error)
	Matching(ctx context.Context, filter domain.ApplicationFilter) ([]usecases.JobApplication, error)
}

type WatchlistUseCase interface {
	Add(ctx context.Context, address string) (domain.CareerPage, error)
}

type SavedSearchUseCase interface {
	Summaries(ctx context.Context) ([]domain.SearchSummary, error)
}

type HarnessConnector interface {
	Statuses(server harness.Server) []harness.Status
	Connect(ctx context.Context, name harness.Name, server harness.Server, dryRun bool) (harness.Change, error)
}

// MCPServerFunc gives the command that a harness runs to start this hirerelay.
type MCPServerFunc func() (harness.Server, error)
