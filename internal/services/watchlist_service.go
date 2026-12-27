// SPDX-License-Identifier: AGPL-3.0-only

package services

import (
	"context"

	"github.com/hirerelay/hirerelay/internal/domain"
)

// WatchlistService keeps the career pages of the companies that the user follows.
type WatchlistService struct {
	repository careerPageRepository
}

func NewWatchlistService(repository careerPageRepository) *WatchlistService {
	return &WatchlistService{repository: repository}
}

// Add puts the career page on the watchlist. If the career page is there already, Add updates the name of its
// company.
func (s *WatchlistService) Add(ctx context.Context, careerPage domain.CareerPage) (domain.CareerPage, error) {
	return s.repository.Add(ctx, careerPage)
}

// Remove takes a career page off the watchlist. The saved jobs of the career page stay.
func (s *WatchlistService) Remove(ctx context.Context, id int64) error {
	return s.repository.DeleteByID(ctx, id)
}

func (s *WatchlistService) CareerPages(ctx context.Context) ([]domain.CareerPage, error) {
	return s.repository.All(ctx)
}

// MarkFetched records that a search read the career page without an error.
func (s *WatchlistService) MarkFetched(ctx context.Context, id int64) error {
	return s.repository.MarkFetched(ctx, id)
}

// MarkFailed records the error of the last search of the career page.
func (s *WatchlistService) MarkFailed(ctx context.Context, id int64, message string) error {
	return s.repository.MarkFailed(ctx, id, message)
}
