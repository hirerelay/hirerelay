// SPDX-License-Identifier: AGPL-3.0-only

package services

import (
	"context"
	"net/url"

	"github.com/hirerelay/hirerelay/internal/domain"
	"github.com/hirerelay/hirerelay/sources"
)

type jobRepository interface {
	Add(ctx context.Context, job domain.Job, payload string) (int64, bool, error)
	Matching(ctx context.Context, filter domain.JobFilter) ([]domain.Job, error)
	CountMatching(ctx context.Context, filter domain.JobFilter) (int, error)
	SyncCareerPage(ctx context.Context, careerPageID int64, fetched []domain.FetchedJob) (domain.CareerPageSync, error)
	ByID(ctx context.Context, id int64) (domain.Job, error)
	Notes(ctx context.Context, jobID int64) ([]domain.Note, error)
	StatusChanges(ctx context.Context, jobID int64) ([]domain.StatusChange, error)
	Update(ctx context.Context, id int64, update domain.JobUpdate) error
}

type careerPageRepository interface {
	Add(ctx context.Context, careerPage domain.CareerPage) (domain.CareerPage, error)
	All(ctx context.Context) ([]domain.CareerPage, error)
	DeleteByID(ctx context.Context, id int64) error
	MarkFetched(ctx context.Context, id int64) error
	MarkFailed(ctx context.Context, id int64, message string) error
}

type savedSearchRepository interface {
	Save(ctx context.Context, search domain.SavedSearch) (domain.SavedSearch, bool, error)
	All(ctx context.Context) ([]domain.SavedSearch, error)
	ByName(ctx context.Context, name string) (domain.SavedSearch, error)
	DeleteByName(ctx context.Context, name string) error
}

// jobSource is a system that hirerelay reads postings from, such as Greenhouse: the career pages of the companies and
// their postings.
type jobSource interface {
	Info() sources.Info
	SlugFromURL(u *url.URL) (string, bool)
	PostingIDFromURL(u *url.URL) (slug, id string, ok bool)
	CareerPage(ctx context.Context, slug string) (sources.CareerPage, error)
	Postings(ctx context.Context, slug string) ([]sources.Posting, error)
	Posting(ctx context.Context, slug, id string) (sources.Posting, error)
}
