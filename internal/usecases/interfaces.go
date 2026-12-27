// SPDX-License-Identifier: AGPL-3.0-only

package usecases

import (
	"context"

	"github.com/hirerelay/hirerelay/internal/domain"
	"github.com/hirerelay/hirerelay/internal/services"
)

type jobService interface {
	Matching(ctx context.Context, filter domain.JobFilter) (services.JobPage, error)
	SearchSummaries(ctx context.Context, searches []domain.SavedSearch) ([]domain.SearchSummary, error)
	SyncBoard(ctx context.Context, boardID int64, fetched []domain.FetchedJob) (domain.BoardSync, error)
}

type savedSearchService interface {
	All(ctx context.Context) ([]domain.SavedSearch, error)
	ByName(ctx context.Context, name string) (domain.SavedSearch, error)
	Remove(ctx context.Context, name string) error
}

type watchlistService interface {
	Boards(ctx context.Context) ([]domain.Board, error)
	Fetch(ctx context.Context, board domain.Board) ([]domain.FetchedJob, error)
	MarkFetched(ctx context.Context, id int64) error
	MarkFailed(ctx context.Context, id int64, message string) error
}
