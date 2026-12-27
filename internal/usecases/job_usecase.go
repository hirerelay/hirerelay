// SPDX-License-Identifier: AGPL-3.0-only

// Package usecases combines the services of different areas into the steps that the CLI, the agent tools and the web
// interface do. A use case gives data, not text: each front end shows it in its own form.
package usecases

import (
	"context"
	"strings"

	"github.com/hirerelay/hirerelay/internal/domain"
	"github.com/hirerelay/hirerelay/internal/services"
)

type JobUseCase struct {
	jobService         jobService
	savedSearchService savedSearchService
}

func NewJobUseCase(jobService jobService, savedSearchService savedSearchService) *JobUseCase {
	return &JobUseCase{jobService: jobService, savedSearchService: savedSearchService}
}

// Matching returns one page of the jobs that match the filter. If searchName is not empty, the conditions of the saved
// search with this name replace filter.Criteria. If no search has the name, the error gives the names of the saved
// searches.
func (u *JobUseCase) Matching(
	ctx context.Context, filter domain.JobFilter, searchName string,
) (services.JobPage, error) {
	if strings.TrimSpace(searchName) == "" {
		return u.jobService.Matching(ctx, filter)
	}

	search, err := u.savedSearchService.ByName(ctx, searchName)
	if err != nil {
		return services.JobPage{}, err
	}

	filter.Criteria = search.Criteria

	return u.jobService.Matching(ctx, filter)
}
