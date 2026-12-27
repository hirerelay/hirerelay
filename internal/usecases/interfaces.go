// SPDX-License-Identifier: AGPL-3.0-only

package usecases

import (
	"context"

	"github.com/hirerelay/hirerelay/internal/domain"
	"github.com/hirerelay/hirerelay/internal/services"
)

type jobService interface {
	Matching(ctx context.Context, filter domain.JobFilter) (services.JobPage, error)
	Count(ctx context.Context, filter domain.JobFilter) (int, error)
}

type savedSearchService interface {
	All(ctx context.Context) ([]domain.SavedSearch, error)
	ByName(ctx context.Context, name string) (domain.SavedSearch, error)
}
