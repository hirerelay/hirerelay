// SPDX-License-Identifier: AGPL-3.0-only

package usecases

import (
	"context"

	"github.com/hirerelay/hirerelay/internal/domain"
	"github.com/hirerelay/hirerelay/internal/services"
)

type aggregatorService interface {
	LastFetch(ctx context.Context, aggregator domain.Aggregator) (domain.AggregatorFetch, error)
	MarkFetched(ctx context.Context, aggregator domain.Aggregator) error
}

type applicationService interface {
	ByID(ctx context.Context, id int64) (domain.Application, error)
	Save(ctx context.Context, application domain.Application) (domain.Application, error)
	MarkSent(ctx context.Context, id int64) (domain.Application, error)
	ForJob(ctx context.Context, jobID int64) ([]domain.Application, error)
	Matching(ctx context.Context, filter domain.ApplicationFilter) ([]domain.Application, error)
}

type exportService interface {
	WriteCV(ctx context.Context, application domain.Application, job domain.Job, name string) (string, error)
}

type jobService interface {
	Add(ctx context.Context, fetched domain.FetchedJob) (services.AddedJob, error)
	ByIDs(ctx context.Context, ids []int64) (map[int64]domain.Job, error)
	Details(ctx context.Context, id int64) (services.JobDetails, error)
	Update(ctx context.Context, id int64, update domain.JobUpdate) (services.JobDetails, error)
	Matching(ctx context.Context, filter domain.JobFilter) (services.JobPage, error)
	SaveFound(ctx context.Context, fetched []domain.FetchedJob) (int, error)
	SearchSummaries(ctx context.Context, searches []domain.SavedSearch) ([]domain.SearchSummary, error)
	SyncCareerPage(ctx context.Context, careerPageID int64, fetched []domain.FetchedJob) (domain.CareerPageSync, error)
}

type profileService interface {
	Current(ctx context.Context) (domain.ProfileVersion, error)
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
	Aggregators() []domain.Aggregator
	AggregatorPostings(ctx context.Context, name string, queries []string) ([]domain.FetchedJob, error)
}

type watchlistService interface {
	Add(ctx context.Context, careerPage domain.CareerPage) (domain.CareerPage, error)
	CareerPages(ctx context.Context) ([]domain.CareerPage, error)
	MarkFetched(ctx context.Context, id int64) error
	MarkFailed(ctx context.Context, id int64, message string) error
}
