// SPDX-License-Identifier: AGPL-3.0-only

package tools

import (
	"context"

	"github.com/hirerelay/hirerelay/internal/domain"
	"github.com/hirerelay/hirerelay/internal/services"
	"github.com/hirerelay/hirerelay/internal/usecases"
)

type JobService interface {
	Details(ctx context.Context, id int64) (services.JobDetails, error)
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
}

type ProfileService interface {
	Save(ctx context.Context, profile domain.Profile) (domain.ProfileVersion, bool, error)
	Current(ctx context.Context) (domain.ProfileVersion, error)
}

type JobUseCase interface {
	Matching(ctx context.Context, filter domain.JobFilter, searchName string) (services.JobPage, error)
	Add(ctx context.Context, manual domain.ManualJob) (services.AddedJob, error)
}

type WatchlistUseCase interface {
	Add(ctx context.Context, address string) (domain.CareerPage, error)
}

type SavedSearchUseCase interface {
	Summaries(ctx context.Context) ([]domain.SearchSummary, error)
	Remove(ctx context.Context, name string) ([]domain.SearchSummary, error)
}
