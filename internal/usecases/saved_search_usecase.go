// SPDX-License-Identifier: AGPL-3.0-only

package usecases

import (
	"context"
	"fmt"

	"github.com/hirerelay/hirerelay/internal/domain"
)

// SearchSummary is a saved search and the number of its jobs with the status new, that is, the jobs that the user did
// not look at yet.
type SearchSummary struct {
	Search domain.SavedSearch
	New    int
}

type SavedSearchUseCase struct {
	savedSearchService savedSearchService
	jobService         jobService
}

func NewSavedSearchUseCase(savedSearchService savedSearchService, jobService jobService) *SavedSearchUseCase {
	return &SavedSearchUseCase{savedSearchService: savedSearchService, jobService: jobService}
}

// Summaries returns the saved searches ordered by name, each with the number of its new jobs.
func (u *SavedSearchUseCase) Summaries(ctx context.Context) ([]SearchSummary, error) {
	searches, err := u.savedSearchService.All(ctx)
	if err != nil {
		return nil, err
	}

	summaries := make([]SearchSummary, len(searches))

	for i, search := range searches {
		newJobs := domain.JobFilter{Statuses: []domain.JobStatus{domain.StatusNew}, Criteria: search.Criteria}

		count, err := u.jobService.Count(ctx, newJobs)
		if err != nil {
			return nil, fmt.Errorf("saved search %q: %w", search.Name, err)
		}

		summaries[i] = SearchSummary{Search: search, New: count}
	}

	return summaries, nil
}
