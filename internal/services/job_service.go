// SPDX-License-Identifier: AGPL-3.0-only

// Package services contains the use cases of hirerelay. The CLI and the agent tools call the same services.
package services

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"

	"github.com/hirerelay/hirerelay/internal/domain"
	"github.com/hirerelay/hirerelay/sources"
)

const (
	DefaultJobPageSize = 20
	MaxJobPageSize     = 100
)

var ErrNothingToUpdate = errors.New("nothing to update: give a status, a note or both")

type jobRepository interface {
	Add(ctx context.Context, job domain.Job, payload string) (int64, bool, error)
	Matching(ctx context.Context, filter domain.JobFilter) ([]domain.Job, error)
	ByID(ctx context.Context, id int64) (domain.Job, error)
	Notes(ctx context.Context, jobID int64) ([]domain.Note, error)
	StatusChanges(ctx context.Context, jobID int64) ([]domain.StatusChange, error)
	Update(ctx context.Context, id int64, update domain.JobUpdate) error
}

// postingSource gives one posting by its URL, such as a job on a Greenhouse board.
type postingSource interface {
	Info() sources.Info
	PostingIDFromURL(u *url.URL) (slug, id string, ok bool)
	Posting(ctx context.Context, slug, id string) (sources.Posting, error)
}

type JobService struct {
	repository jobRepository
	sources    []postingSource
}

func NewJobService(repository jobRepository, postingSources ...postingSource) *JobService {
	return &JobService{repository: repository, sources: postingSources}
}

// AddedJob is the job that Add saved or found. Created is false if the job was there already.
type AddedJob struct {
	JobDetails
	Created bool
}

type JobPage struct {
	Jobs       []domain.Job
	HasMore    bool
	NextOffset int
}

type JobDetails struct {
	Job     domain.Job
	Notes   []domain.Note
	History []domain.StatusChange
}

// Matching returns one page of the jobs that match the filter. Without statuses in the filter, the page has all jobs
// except the dismissed ones. A limit of 0 means DefaultJobPageSize; a limit above MaxJobPageSize means MaxJobPageSize.
func (s *JobService) Matching(ctx context.Context, filter domain.JobFilter) (JobPage, error) {
	statuses, err := parseStatuses(filter.Statuses)
	if err != nil {
		return JobPage{}, err
	}

	if len(statuses) == 0 {
		statuses = domain.ActiveJobStatuses()
	}

	limit := filter.Limit
	if limit <= 0 {
		limit = DefaultJobPageSize
	}

	limit = min(limit, MaxJobPageSize)
	offset := max(filter.Offset, 0)

	jobs, err := s.repository.Matching(ctx, domain.JobFilter{
		Statuses: statuses,
		Query:    filter.Query,
		Limit:    limit + 1,
		Offset:   offset,
	})
	if err != nil {
		return JobPage{}, err
	}

	page := JobPage{Jobs: jobs}
	if len(jobs) > limit {
		page = JobPage{Jobs: jobs[:limit], HasMore: true, NextOffset: offset + limit}
	}

	return page, nil
}

func (s *JobService) ByID(ctx context.Context, id int64) (JobDetails, error) {
	job, err := s.repository.ByID(ctx, id)
	if err != nil {
		return JobDetails{}, err
	}

	notes, err := s.repository.Notes(ctx, id)
	if err != nil {
		return JobDetails{}, err
	}

	history, err := s.repository.StatusChanges(ctx, id)
	if err != nil {
		return JobDetails{}, err
	}

	return JobDetails{Job: job, Notes: notes, History: history}, nil
}

// Update changes the status of a job, adds a note, or does both. It returns the job after the update.
func (s *JobService) Update(ctx context.Context, id int64, update domain.JobUpdate) (JobDetails, error) {
	update.Note = strings.TrimSpace(update.Note)

	if update.Status != "" {
		status, err := domain.ParseJobStatus(string(update.Status))
		if err != nil {
			return JobDetails{}, err
		}

		update.Status = status
	}

	if update.IsEmpty() {
		return JobDetails{}, ErrNothingToUpdate
	}

	if err := s.repository.Update(ctx, id, update); err != nil {
		return JobDetails{}, err
	}

	return s.ByID(ctx, id)
}

// Add saves a job that the user gives by hand. If the URL is a posting on a board that a source reads, Add takes the
// posting from the source and uses the fields of manual only if the board no longer has the posting. A job that is
// there already does not change. Add makes one request and does not retry, because the user waits for the result.
func (s *JobService) Add(ctx context.Context, manual domain.ManualJob) (AddedJob, error) {
	if manual.Workplace != "" {
		workplace, err := domain.ParseWorkplace(string(manual.Workplace))
		if err != nil {
			return AddedJob{}, err
		}

		manual.Workplace = workplace
	}

	fetched, found, err := s.postingByURL(ctx, manual)

	switch {
	case errors.Is(err, sources.ErrNotFound) && strings.TrimSpace(manual.Title) == "":
		return AddedJob{}, fmt.Errorf("%w; to add it by hand, give its title and text", err)
	case errors.Is(err, sources.ErrNotFound):
		found = false
	case err != nil:
		return AddedJob{}, err
	}

	if !found {
		job, err := manual.Job()
		if err != nil {
			return AddedJob{}, err
		}

		fetched = domain.FetchedJob{Job: job}
	}

	id, created, err := s.repository.Add(ctx, fetched.Job, fetched.Payload)
	if err != nil {
		return AddedJob{}, err
	}

	details, err := s.ByID(ctx, id)

	return AddedJob{JobDetails: details, Created: created}, err
}

// postingByURL asks the source of the URL for the posting. It returns false if no source reads the URL. A posting
// without a company gets the company of manual or else the board slug.
func (s *JobService) postingByURL(ctx context.Context, manual domain.ManualJob) (domain.FetchedJob, bool, error) {
	if strings.TrimSpace(manual.URL) == "" {
		return domain.FetchedJob{}, false, nil
	}

	u, err := domain.CanonicalURL(manual.URL)
	if err != nil {
		return domain.FetchedJob{}, false, err
	}

	for _, source := range s.sources {
		slug, id, ok := source.PostingIDFromURL(u)
		if !ok {
			continue
		}

		posting, err := source.Posting(ctx, slug, id)
		if err != nil {
			return domain.FetchedJob{}, false, err
		}

		job := jobFrom(posting)
		job.Source = source.Info().Name
		job.Company = cmp.Or(job.Company, strings.TrimSpace(manual.Company), slug)

		return domain.FetchedJob{Job: job, Payload: string(posting.Payload)}, true, nil
	}

	return domain.FetchedJob{}, false, nil
}

func parseStatuses(values []domain.JobStatus) ([]domain.JobStatus, error) {
	statuses := make([]domain.JobStatus, 0, len(values))
	for _, value := range values {
		status, err := domain.ParseJobStatus(string(value))
		if err != nil {
			return nil, fmt.Errorf("filter: %w", err)
		}

		statuses = append(statuses, status)
	}

	return statuses, nil
}
