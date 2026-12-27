// SPDX-License-Identifier: AGPL-3.0-only

package usecases

import (
	"context"

	"github.com/hirerelay/hirerelay/internal/domain"
	"github.com/hirerelay/hirerelay/internal/services"
)

type jobService interface {
	Add(ctx context.Context, fetched domain.FetchedJob) (services.AddedJob, error)
	Matching(ctx context.Context, filter domain.JobFilter) (services.JobPage, error)
	SearchSummaries(ctx context.Context, searches []domain.SavedSearch) ([]domain.SearchSummary, error)
	SyncCareerPage(ctx context.Context, careerPageID int64, fetched []domain.FetchedJob) (domain.CareerPageSync, error)
}

type savedSearchService interface {
	All(ctx context.Context) ([]domain.SavedSearch, error)
	ByName(ctx context.Context, name string) (domain.SavedSearch, error)
	Remove(ctx context.Context, name string) error
}

type sourceService interface {
	CareerPage(ctx context.Context, address string) (domain.CareerPage, error)
	Postings(ctx context.Context, careerPage domain.CareerPage) ([]domain.FetchedJob, error)
	Posting(ctx context.Context, address, company string) (domain.FetchedJob, bool, error)
}

type watchlistService interface {
	Add(ctx context.Context, careerPage domain.CareerPage) (domain.CareerPage, error)
	CareerPages(ctx context.Context) ([]domain.CareerPage, error)
	MarkFetched(ctx context.Context, id int64) error
	MarkFailed(ctx context.Context, id int64, message string) error
}
