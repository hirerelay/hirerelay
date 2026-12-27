// SPDX-License-Identifier: AGPL-3.0-only

package services

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/hirerelay/hirerelay/internal/domain"
	"github.com/hirerelay/hirerelay/internal/repositories"
)

type savedSearchRepository interface {
	Save(ctx context.Context, search domain.SavedSearch) (domain.SavedSearch, bool, error)
	All(ctx context.Context) ([]domain.SavedSearch, error)
	ByName(ctx context.Context, name string) (domain.SavedSearch, error)
	DeleteByName(ctx context.Context, name string) error
}

type SavedSearchService struct {
	repository savedSearchRepository
}

func NewSavedSearchService(repository savedSearchRepository) *SavedSearchService {
	return &SavedSearchService{repository: repository}
}

// Save stores a search and returns it with true. If a search with the same name exists, Save replaces it and returns
// false.
func (s *SavedSearchService) Save(
	ctx context.Context, name string, criteria domain.JobCriteria,
) (domain.SavedSearch, bool, error) {
	search, err := domain.NewSavedSearch(name, criteria)
	if err != nil {
		return domain.SavedSearch{}, false, err
	}

	return s.repository.Save(ctx, search)
}

// All returns the saved searches ordered by name.
func (s *SavedSearchService) All(ctx context.Context) ([]domain.SavedSearch, error) {
	return s.repository.All(ctx)
}

// ByName finds a search with no difference between upper and lower case. If no search has the name, the error gives
// the names of the saved searches.
func (s *SavedSearchService) ByName(ctx context.Context, name string) (domain.SavedSearch, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return domain.SavedSearch{}, domain.ErrNoSearchName
	}

	search, err := s.repository.ByName(ctx, name)
	if errors.Is(err, repositories.ErrNotFound) {
		searches, listErr := s.repository.All(ctx)
		if listErr != nil {
			return domain.SavedSearch{}, errors.Join(err, listErr)
		}

		return domain.SavedSearch{}, unknownSearchError(err, searches)
	}

	return search, err
}

func (s *SavedSearchService) Remove(ctx context.Context, name string) error {
	name = strings.TrimSpace(name)
	if name == "" {
		return domain.ErrNoSearchName
	}

	err := s.repository.DeleteByName(ctx, name)
	if errors.Is(err, repositories.ErrNotFound) {
		searches, listErr := s.repository.All(ctx)
		if listErr != nil {
			return errors.Join(err, listErr)
		}

		return unknownSearchError(err, searches)
	}

	return err
}

// unknownSearchError adds the names of the searches to err, so that the user or the model can correct the name.
func unknownSearchError(err error, searches []domain.SavedSearch) error {
	if len(searches) == 0 {
		return fmt.Errorf("%w; there are no saved searches", err)
	}

	names := make([]string, len(searches))
	for i, search := range searches {
		names[i] = search.Name
	}

	return fmt.Errorf("%w; the saved searches are: %s", err, strings.Join(names, ", "))
}
