// SPDX-License-Identifier: AGPL-3.0-only

package services_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/hirerelay/hirerelay/internal/repositories"
	"github.com/hirerelay/hirerelay/internal/services"
	"github.com/hirerelay/hirerelay/sources"
)

func newWatchlistService(t *testing.T) (*services.WatchlistService, *fakeSource) {
	t.Helper()

	source := newFakeSource()
	source.addBoard("acme", "Acme")

	return services.NewWatchlistService(repositories.NewBoardRepository(openDatabase(t)), source), source
}

func TestWatchlistService_Add(t *testing.T) {
	t.Parallel()

	for _, address := range []string{
		"fake:acme",
		" FAKE:acme ",
		"https://boards.example.com/acme",
		"https://boards.example.com/acme/jobs/42",
		"boards.example.com/acme",
	} {
		t.Run("adds the board from "+address, func(t *testing.T) {
			t.Parallel()

			watchlistService, _ := newWatchlistService(t)

			board, err := watchlistService.Add(t.Context(), address)
			if err != nil {
				t.Fatalf("add %q: %v", address, err)
			}

			if board.ID == 0 || board.String() != "fake:acme" || board.Company != "Acme" {
				t.Fatalf("board = %+v", board)
			}
		})
	}

	t.Run("a board without a company name gets its slug as the name", func(t *testing.T) {
		t.Parallel()

		watchlistService, source := newWatchlistService(t)
		source.addBoard("nameless", "")

		board, err := watchlistService.Add(t.Context(), "fake:nameless")
		if err != nil || board.Company != "nameless" {
			t.Fatalf("board = %+v, err = %v", board, err)
		}
	})

	t.Run("an address of an unknown source names the supported forms", func(t *testing.T) {
		t.Parallel()

		watchlistService, _ := newWatchlistService(t)

		for _, address := range []string{"lever:acme", "https://acme.com/careers", "acme", ""} {
			_, err := watchlistService.Add(t.Context(), address)
			if !errors.Is(err, services.ErrUnknownBoard) {
				t.Errorf("add %q: err = %v, want ErrUnknownBoard", address, err)
				continue
			}

			if !strings.Contains(err.Error(), "fake:") {
				t.Errorf("add %q: the error does not show the form source:slug: %v", address, err)
			}
		}
	})

	t.Run("a board that the source does not have is not added", func(t *testing.T) {
		t.Parallel()

		watchlistService, _ := newWatchlistService(t)

		if _, err := watchlistService.Add(t.Context(), "fake:nobody"); !errors.Is(err, sources.ErrNotFound) {
			t.Fatalf("err = %v, want sources.ErrNotFound", err)
		}

		boards, err := watchlistService.Boards(t.Context())
		if err != nil || len(boards) != 0 {
			t.Fatalf("watchlist = %+v, err = %v; want empty", boards, err)
		}
	})
}

func TestWatchlistService_Remove(t *testing.T) {
	t.Parallel()

	watchlistService, _ := newWatchlistService(t)

	board, err := watchlistService.Add(t.Context(), "fake:acme")
	if err != nil {
		t.Fatalf("add: %v", err)
	}

	if err := watchlistService.Remove(t.Context(), board.ID); err != nil {
		t.Fatalf("remove: %v", err)
	}

	if err := watchlistService.Remove(t.Context(), board.ID); !errors.Is(err, repositories.ErrNotFound) {
		t.Fatalf("second remove: err = %v, want ErrNotFound", err)
	}
}
