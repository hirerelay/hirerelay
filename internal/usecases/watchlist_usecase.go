// SPDX-License-Identifier: AGPL-3.0-only

package usecases

import (
	"context"

	"github.com/hirerelay/hirerelay/internal/domain"
)

type WatchlistUseCase struct {
	sourceService    sourceService
	watchlistService watchlistService
}

func NewWatchlistUseCase(sourceService sourceService, watchlistService watchlistService) *WatchlistUseCase {
	return &WatchlistUseCase{sourceService: sourceService, watchlistService: watchlistService}
}

// Add puts the career page of a company on the watchlist. The address is the URL of the career page or of a job on it,
// or "source:slug", such as "greenhouse:acme". Add asks the source for the career page first, so that a wrong address
// fails now and not in the next search.
func (u *WatchlistUseCase) Add(ctx context.Context, address string) (domain.CareerPage, error) {
	careerPage, err := u.sourceService.CareerPage(ctx, address)
	if err != nil {
		return domain.CareerPage{}, err
	}

	return u.watchlistService.Add(ctx, careerPage)
}
