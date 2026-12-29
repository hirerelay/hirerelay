// SPDX-License-Identifier: AGPL-3.0-only

// Package usecases combines the services of different areas into the steps that the CLI, the agent tools and the web
// interface do. A use case gives data, not text: each front end shows it in its own form.
package usecases

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/hirerelay/hirerelay/internal/domain"
	"github.com/hirerelay/hirerelay/internal/services"
	"github.com/hirerelay/hirerelay/sources"
)

type JobUseCase struct {
	jobService         jobService
	applicationService applicationService
	savedSearchService savedSearchService
	sourceService      sourceService
}

// JobDetails is a job with its notes, its status history and its applications.
type JobDetails struct {
	services.JobDetails
	Applications []domain.Application
}

func NewJobUseCase(
	jobService jobService,
	applicationService applicationService,
	savedSearchService savedSearchService,
	sourceService sourceService,
) *JobUseCase {
	return &JobUseCase{
		jobService:         jobService,
		applicationService: applicationService,
		savedSearchService: savedSearchService,
		sourceService:      sourceService,
	}
}

// Details gives the job with its notes, its status history and its applications, oldest first.
func (u *JobUseCase) Details(ctx context.Context, id int64) (JobDetails, error) {
	details, err := u.jobService.Details(ctx, id)
	if err != nil {
		return JobDetails{}, err
	}

	applications, err := u.applicationService.ForJob(ctx, id)
	if err != nil {
		return JobDetails{}, err
	}

	return JobDetails{JobDetails: details, Applications: applications}, nil
}

// Add saves a job that the user gives by hand. If a source reads the URL, Add takes the posting from the source and
// uses the fields of manual only if the career page no longer has the posting. A job that is there already does not
// change. Add makes one request and does not retry, because the user waits for the result.
func (u *JobUseCase) Add(ctx context.Context, manual domain.ManualJob) (services.AddedJob, error) {
	if manual.Workplace != "" {
		workplace, err := domain.ParseWorkplace(string(manual.Workplace))
		if err != nil {
			return services.AddedJob{}, err
		}

		manual.Workplace = workplace
	}

	var (
		fetched domain.FetchedJob
		found   bool
		err     error
	)

	if strings.TrimSpace(manual.URL) != "" {
		fetched, found, err = u.sourceService.Posting(ctx, manual.URL, manual.Company)
	}

	switch {
	case errors.Is(err, sources.ErrNotFound) && strings.TrimSpace(manual.Title) == "":
		return services.AddedJob{}, fmt.Errorf("%w; to add it by hand, give its title and text", err)
	case errors.Is(err, sources.ErrNotFound):
		found = false
	case err != nil:
		return services.AddedJob{}, err
	}

	if !found {
		job, err := manual.Job()
		if err != nil {
			return services.AddedJob{}, err
		}

		fetched = domain.FetchedJob{Job: job}
	}

	return u.jobService.Add(ctx, fetched)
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
