// SPDX-License-Identifier: AGPL-3.0-only

// Package services contains the rules of each area of hirerelay. A service owns one thing: the tables of its area,
// such as the jobs or the watchlist, or one outside system, such as the job sources. A service does not use another
// service. Package usecases combines them.
package services

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/hirerelay/hirerelay/internal/domain"
)

const (
	DefaultJobPageSize = 20
	MaxJobPageSize     = 100
)

var ErrNothingToUpdate = errors.New("nothing to update: give a status, a note or both")

type JobService struct {
	repository jobRepository
}

func NewJobService(repository jobRepository) *JobService {
	return &JobService{repository: repository}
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
	statuses, err := statusesOrActive(filter.Statuses)
	if err != nil {
		return JobPage{}, err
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
		Criteria: filter.Criteria,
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

// Count returns the number of the jobs that Matching finds with the filter, on all pages.
func (s *JobService) Count(ctx context.Context, filter domain.JobFilter) (int, error) {
	statuses, err := statusesOrActive(filter.Statuses)
	if err != nil {
		return 0, err
	}

	return s.repository.CountMatching(ctx, domain.JobFilter{
		Statuses: statuses,
		Query:    filter.Query,
		Criteria: filter.Criteria,
	})
}

// SearchSummaries counts the new jobs that meet the conditions of each saved search, in the order of the searches.
func (s *JobService) SearchSummaries(
	ctx context.Context, searches []domain.SavedSearch,
) ([]domain.SearchSummary, error) {
	summaries := make([]domain.SearchSummary, len(searches))

	for i, search := range searches {
		newJobs := domain.JobFilter{Statuses: []domain.JobStatus{domain.StatusNew}, Criteria: search.Criteria}

		count, err := s.repository.CountMatching(ctx, newJobs)
		if err != nil {
			return nil, fmt.Errorf("saved search %q: %w", search.Name, err)
		}

		summaries[i] = domain.SearchSummary{Search: search, New: count}
	}

	return summaries, nil
}

// SyncCareerPage saves the jobs of one complete fetch of a career page, then closes the open jobs of the career page
// that the fetch did not have.
func (s *JobService) SyncCareerPage(
	ctx context.Context, careerPageID int64, fetched []domain.FetchedJob,
) (domain.CareerPageSync, error) {
	return s.repository.SyncCareerPage(ctx, careerPageID, fetched)
}

// SaveFound saves the jobs that an aggregator found and returns the number of new jobs. It closes no job, because an
// aggregator shows only its newest postings.
func (s *JobService) SaveFound(ctx context.Context, fetched []domain.FetchedJob) (int, error) {
	return s.repository.UpsertAll(ctx, fetched)
}

func (s *JobService) Details(ctx context.Context, id int64) (JobDetails, error) {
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

// ByIDs returns the jobs with the IDs. An ID that no job has is not in the map.
func (s *JobService) ByIDs(ctx context.Context, ids []int64) (map[int64]domain.Job, error) {
	return s.repository.ByIDs(ctx, ids)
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

	return s.Details(ctx, id)
}

// Add saves the job and gives it with its details. A job that is there already does not change, and Created is then
// false.
func (s *JobService) Add(ctx context.Context, fetched domain.FetchedJob) (AddedJob, error) {
	id, created, err := s.repository.Add(ctx, fetched.Job, fetched.Payload)
	if err != nil {
		return AddedJob{}, err
	}

	details, err := s.Details(ctx, id)

	return AddedJob{JobDetails: details, Created: created}, err
}

// statusesOrActive parses the statuses. No statuses give the active statuses, that is, all except dismissed.
func statusesOrActive(values []domain.JobStatus) ([]domain.JobStatus, error) {
	if len(values) == 0 {
		return domain.ActiveJobStatuses(), nil
	}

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
