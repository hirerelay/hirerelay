// SPDX-License-Identifier: AGPL-3.0-only

package tools

import (
	"context"

	"github.com/hirerelay/hirerelay/internal/domain"
	"github.com/hirerelay/hirerelay/internal/services"
)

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
