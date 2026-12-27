// SPDX-License-Identifier: AGPL-3.0-only

package services_test

import (
	"errors"
	"testing"

	"github.com/hirerelay/hirerelay/internal/domain"
	"github.com/hirerelay/hirerelay/internal/repositories"
	"github.com/hirerelay/hirerelay/internal/services"
	"github.com/hirerelay/hirerelay/internal/testsupport"
)

func newWatchlistService(t *testing.T) *services.WatchlistService {
	t.Helper()

	return services.NewWatchlistService(repositories.NewCareerPageRepository(testsupport.OpenDatabase(t)))
}

func TestWatchlistService_Add(t *testing.T) {
	t.Parallel()

	t.Run("a career page that is there already gets the new company name", func(t *testing.T) {
		t.Parallel()

		watchlistService := newWatchlistService(t)

		first, err := watchlistService.Add(t.Context(), domain.NewCareerPage("greenhouse", "acme", "Acme"))
		if err != nil || first.ID == 0 {
			t.Fatalf("add = %+v, %v", first, err)
		}

		again, err := watchlistService.Add(t.Context(), domain.NewCareerPage("greenhouse", "acme", "Acme Corp"))
		if err != nil || again.ID != first.ID || again.Company != "Acme Corp" {
			t.Fatalf("second add = %+v, %v; want career page %d with the new company", again, err, first.ID)
		}

		careerPages, err := watchlistService.CareerPages(t.Context())
		if err != nil || len(careerPages) != 1 {
			t.Fatalf("watchlist = %+v, err = %v; want one career page", careerPages, err)
		}
	})
}

func TestWatchlistService_Remove(t *testing.T) {
	t.Parallel()

	watchlistService := newWatchlistService(t)

	careerPage, err := watchlistService.Add(t.Context(), domain.NewCareerPage("greenhouse", "acme", "Acme"))
	if err != nil {
		t.Fatalf("add: %v", err)
	}

	if err := watchlistService.Remove(t.Context(), careerPage.ID); err != nil {
		t.Fatalf("remove: %v", err)
	}

	if err := watchlistService.Remove(t.Context(), careerPage.ID); !errors.Is(err, repositories.ErrNotFound) {
		t.Fatalf("second remove: err = %v, want ErrNotFound", err)
	}
}
