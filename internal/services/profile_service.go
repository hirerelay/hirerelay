// SPDX-License-Identifier: AGPL-3.0-only

package services

import (
	"context"
	"errors"

	"github.com/hirerelay/hirerelay/internal/domain"
	"github.com/hirerelay/hirerelay/internal/repositories"
)

type ProfileService struct {
	repository profileRepository
}

func NewProfileService(repository profileRepository) *ProfileService {
	return &ProfileService{repository: repository}
}

// Save checks and cleans the profile and stores it as a new version with true. If the profile is the same as the
// current one, Save stores nothing and returns the current version with false.
func (s *ProfileService) Save(ctx context.Context, profile domain.Profile) (domain.ProfileVersion, bool, error) {
	cleaned, err := domain.NewProfile(profile)
	if err != nil {
		return domain.ProfileVersion{}, false, err
	}

	return s.repository.Save(ctx, cleaned)
}

// Current gives the latest version of the profile. Before the first save, it gives version 0 with an empty profile:
// a user without a profile is a normal state, not an error.
func (s *ProfileService) Current(ctx context.Context) (domain.ProfileVersion, error) {
	latest, err := s.repository.Latest(ctx)
	if errors.Is(err, repositories.ErrNotFound) {
		return domain.ProfileVersion{}, nil
	}

	return latest, err
}
