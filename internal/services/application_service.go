// SPDX-License-Identifier: AGPL-3.0-only

package services

import (
	"context"
	"errors"
	"fmt"

	"github.com/hirerelay/hirerelay/internal/domain"
)

var (
	ErrApplicationSent    = errors.New("a sent application does not change; save a new application instead")
	ErrApplicationJobDiff = errors.New("an application stays with its job")
)

type ApplicationService struct {
	repository applicationRepository
}

func NewApplicationService(repository applicationRepository) *ApplicationService {
	return &ApplicationService{repository: repository}
}

// Save adds a new application if the ID is 0. Otherwise it replaces the draft with the ID. A sent application does
// not change, and a draft cannot move to a different job.
func (s *ApplicationService) Save(ctx context.Context, application domain.Application) (domain.Application, error) {
	application, err := domain.NewApplication(application)
	if err != nil {
		return domain.Application{}, err
	}

	if application.ID == 0 {
		return s.repository.Add(ctx, application)
	}

	saved, err := s.repository.ByID(ctx, application.ID)
	if err != nil {
		return domain.Application{}, err
	}

	switch {
	case saved.Sent():
		return domain.Application{}, applicationSentError(saved)
	case saved.JobID != application.JobID:
		return domain.Application{}, applicationJobDiffError(saved, application.JobID)
	}

	return s.repository.UpdateDraft(ctx, application)
}

// MarkSent records that the user sent the application. An application that was sent before keeps its time of sending.
func (s *ApplicationService) MarkSent(ctx context.Context, id int64) (domain.Application, error) {
	return s.repository.MarkSent(ctx, id)
}

func (s *ApplicationService) ByID(ctx context.Context, id int64) (domain.Application, error) {
	return s.repository.ByID(ctx, id)
}

// ForJob returns the applications for a job, oldest first.
func (s *ApplicationService) ForJob(ctx context.Context, jobID int64) ([]domain.Application, error) {
	return s.repository.ForJob(ctx, jobID)
}

// Matching returns the applications that match the filter, the last sent or changed first.
func (s *ApplicationService) Matching(
	ctx context.Context, filter domain.ApplicationFilter,
) ([]domain.Application, error) {
	if filter.State != "" {
		state, err := domain.ParseApplicationState(string(filter.State))
		if err != nil {
			return nil, err
		}

		filter.State = state
	}

	return s.repository.Matching(ctx, filter)
}

func applicationSentError(saved domain.Application) error {
	return fmt.Errorf("application %d: %w", saved.ID, ErrApplicationSent)
}

func applicationJobDiffError(saved domain.Application, jobID int64) error {
	const format = "application %d is for job %d, not job %d: %w"

	return fmt.Errorf(format, saved.ID, saved.JobID, jobID, ErrApplicationJobDiff)
}
