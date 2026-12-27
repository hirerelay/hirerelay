// SPDX-License-Identifier: AGPL-3.0-only

package usecases

import (
	"context"

	"github.com/hirerelay/hirerelay/internal/domain"
)

type SavedSearchUseCase struct {
	savedSearchService savedSearchService
	jobService         jobService
}

func NewSavedSearchUseCase(savedSearchService savedSearchService, jobService jobService) *SavedSearchUseCase {
	return &SavedSearchUseCase{savedSearchService: savedSearchService, jobService: jobService}
}

// Summaries returns the saved searches ordered by name, each with the number of its new jobs.
func (u *SavedSearchUseCase) Summaries(ctx context.Context) ([]domain.SearchSummary, error) {
	searches, err := u.savedSearchService.All(ctx)
	if err != nil {
		return nil, err
	}

	return u.jobService.SearchSummaries(ctx, searches)
}

// Remove deletes the saved search with the name and returns the summaries of the searches that stay. A front end that
// shows the list after the change, such as the agent tool delete_search, then needs no second call. The jobs stay. If
// no search has the name, the error gives the names of the saved searches.
func (u *SavedSearchUseCase) Remove(ctx context.Context, name string) ([]domain.SearchSummary, error) {
	if err := u.savedSearchService.Remove(ctx, name); err != nil {
		return nil, err
	}

	return u.Summaries(ctx)
}
