// SPDX-License-Identifier: AGPL-3.0-only

package repositories_test

import (
	"errors"
	"slices"
	"testing"

	"github.com/hirerelay/hirerelay/internal/domain"
	"github.com/hirerelay/hirerelay/internal/repositories"
)

func addBoard(t *testing.T, repository *repositories.BoardRepository, slug, company string) domain.Board {
	t.Helper()

	board, err := repository.Add(t.Context(), domain.Board{Source: "greenhouse", Slug: slug, Company: company})
	if err != nil {
		t.Fatalf("add board %s: %v", slug, err)
	}

	return board
}

func allBoards(t *testing.T, repository *repositories.BoardRepository) []domain.Board {
	t.Helper()

	boards, err := repository.All(t.Context())
	if err != nil {
		t.Fatalf("all boards: %v", err)
	}

	return boards
}

func TestBoardRepository_Add(t *testing.T) {
	t.Parallel()

	t.Run("stores the board with an ID and the time it was added", func(t *testing.T) {
		t.Parallel()

		repository := repositories.NewBoardRepository(openDatabase(t))
		board := addBoard(t, repository, "acme", "Acme")

		if board.ID == 0 || board.String() != "greenhouse:acme" || board.Company != "Acme" {
			t.Fatalf("board = %+v", board)
		}

		checkRecent(t, "added at", board.AddedAt)

		if !board.FetchedAt.IsZero() || board.FetchError != "" {
			t.Fatalf("a new board has fetch data: %+v", board)
		}
	})

	t.Run("adding the same board again keeps it and updates the company name", func(t *testing.T) {
		t.Parallel()

		repository := repositories.NewBoardRepository(openDatabase(t))
		first := addBoard(t, repository, "acme", "acme")
		again := addBoard(t, repository, "acme", "Acme Corp")

		if again.ID != first.ID || again.Company != "Acme Corp" || !again.AddedAt.Equal(first.AddedAt) {
			t.Fatalf("again = %+v, first = %+v", again, first)
		}

		if boards := allBoards(t, repository); len(boards) != 1 {
			t.Fatalf("watchlist has %d boards, want 1", len(boards))
		}
	})
}

func TestBoardRepository_All(t *testing.T) {
	t.Parallel()

	repository := repositories.NewBoardRepository(openDatabase(t))
	addBoard(t, repository, "zeta", "Zeta")
	addBoard(t, repository, "acme", "acme")
	addBoard(t, repository, "beta", "Beta")

	var companies []string
	for _, board := range allBoards(t, repository) {
		companies = append(companies, board.Company)
	}

	if want := []string{"acme", "Beta", "Zeta"}; !slices.Equal(companies, want) {
		t.Fatalf("companies = %v, want %v (ordered by name, case ignored)", companies, want)
	}
}

func TestBoardRepository_DeleteByID(t *testing.T) {
	t.Parallel()

	t.Run("removes the board from the watchlist", func(t *testing.T) {
		t.Parallel()

		repository := repositories.NewBoardRepository(openDatabase(t))
		board := addBoard(t, repository, "acme", "Acme")

		if err := repository.DeleteByID(t.Context(), board.ID); err != nil {
			t.Fatalf("delete: %v", err)
		}

		if boards := allBoards(t, repository); len(boards) != 0 {
			t.Fatalf("watchlist = %+v, want empty", boards)
		}
	})

	t.Run("a missing board is ErrNotFound", func(t *testing.T) {
		t.Parallel()

		repository := repositories.NewBoardRepository(openDatabase(t))
		if err := repository.DeleteByID(t.Context(), 42); !errors.Is(err, repositories.ErrNotFound) {
			t.Fatalf("err = %v, want ErrNotFound", err)
		}
	})
}

func TestBoardRepository_MarkFetched(t *testing.T) {
	t.Parallel()

	t.Run("a successful fetch sets the time and clears the last error", func(t *testing.T) {
		t.Parallel()

		repository := repositories.NewBoardRepository(openDatabase(t))
		board := addBoard(t, repository, "acme", "Acme")

		if err := repository.MarkFailed(t.Context(), board.ID, "timeout"); err != nil {
			t.Fatalf("mark failed: %v", err)
		}

		if err := repository.MarkFetched(t.Context(), board.ID); err != nil {
			t.Fatalf("mark fetched: %v", err)
		}

		fetched := allBoards(t, repository)[0]
		checkRecent(t, "fetched at", fetched.FetchedAt)

		if fetched.FetchError != "" {
			t.Fatalf("fetch error = %q, want empty", fetched.FetchError)
		}
	})

	t.Run("a failed fetch keeps the time of the last successful one", func(t *testing.T) {
		t.Parallel()

		repository := repositories.NewBoardRepository(openDatabase(t))
		board := addBoard(t, repository, "acme", "Acme")

		if err := repository.MarkFetched(t.Context(), board.ID); err != nil {
			t.Fatalf("mark fetched: %v", err)
		}

		fetchedAt := allBoards(t, repository)[0].FetchedAt

		if err := repository.MarkFailed(t.Context(), board.ID, "the server answered 502 Bad Gateway"); err != nil {
			t.Fatalf("mark failed: %v", err)
		}

		failed := allBoards(t, repository)[0]
		if !failed.FetchedAt.Equal(fetchedAt) || failed.FetchError != "the server answered 502 Bad Gateway" {
			t.Fatalf("board = %+v, want fetched at %v and the error", failed, fetchedAt)
		}
	})
}
