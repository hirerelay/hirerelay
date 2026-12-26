// SPDX-License-Identifier: AGPL-3.0-only

// Package services contains the use cases of hirerelay. The CLI and the agent tools call the same services.
package services

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/hirerelay/hirerelay/internal/domain"
)

const (
	DefaultJobPageSize = 20
	MaxJobPageSize     = 100
)

var ErrNothingToUpdate = errors.New("nothing to update: give a status, a note or both")

type jobRepository interface {
	Matching(ctx context.Context, filter domain.JobFilter) ([]domain.Job, error)
	ByID(ctx context.Context, id int64) (domain.Job, error)
	Notes(ctx context.Context, jobID int64) ([]domain.Note, error)
	StatusChanges(ctx context.Context, jobID int64) ([]domain.StatusChange, error)
	Update(ctx context.Context, id int64, update domain.JobUpdate) error
}

type JobService struct {
	repository jobRepository
}

func NewJobService(repository jobRepository) *JobService {
	return &JobService{repository: repository}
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
		statuses = activeStatuses()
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

	if update.Status == "" && update.Note == "" {
		return JobDetails{}, ErrNothingToUpdate
	}

	if err := s.repository.Update(ctx, id, update); err != nil {
		return JobDetails{}, err
	}

	return s.ByID(ctx, id)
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

func activeStatuses() []domain.JobStatus {
	isDismissed := func(status domain.JobStatus) bool { return status == domain.StatusDismissed }

	return slices.DeleteFunc(domain.JobStatuses(), isDismissed)
}
