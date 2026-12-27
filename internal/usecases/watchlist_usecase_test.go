// SPDX-License-Identifier: AGPL-3.0-only

package usecases_test

import (
	"errors"
	"testing"

	"github.com/hirerelay/hirerelay/internal/repositories"
	"github.com/hirerelay/hirerelay/internal/services"
	"github.com/hirerelay/hirerelay/internal/testsupport"
	"github.com/hirerelay/hirerelay/internal/usecases"
	"github.com/hirerelay/hirerelay/sources"
)

func TestWatchlistUseCase_Add(t *testing.T) {
	t.Parallel()

	newWatchlist := func(t *testing.T) (*usecases.WatchlistUseCase, *services.WatchlistService) {
		t.Helper()

		source := testsupport.NewFakeSource()
		source.AddCareerPage("acme", "Acme")
		watchlistService := services.NewWatchlistService(
			repositories.NewCareerPageRepository(testsupport.OpenDatabase(t)),
		)

		return usecases.NewWatchlistUseCase(services.NewSourceService(source), watchlistService), watchlistService
	}

	t.Run("saves the career page that the source has", func(t *testing.T) {
		t.Parallel()

		watchlistUseCase, _ := newWatchlist(t)

		careerPage, err := watchlistUseCase.Add(t.Context(), "https://careers.example.com/acme/jobs/42")
		if err != nil || careerPage.ID == 0 || careerPage.String() != "fake:acme" || careerPage.Company != "Acme" {
			t.Fatalf("Add = %+v, %v; want the saved career page fake:acme", careerPage, err)
		}
	})

	t.Run("a career page that the source does not have is not saved", func(t *testing.T) {
		t.Parallel()

		watchlistUseCase, watchlistService := newWatchlist(t)

		if _, err := watchlistUseCase.Add(t.Context(), "fake:nobody"); !errors.Is(err, sources.ErrNotFound) {
			t.Fatalf("err = %v, want sources.ErrNotFound", err)
		}

		careerPages, err := watchlistService.CareerPages(t.Context())
		if err != nil || len(careerPages) != 0 {
			t.Fatalf("watchlist = %+v, err = %v; want empty", careerPages, err)
		}
	})
}
