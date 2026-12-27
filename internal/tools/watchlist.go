// SPDX-License-Identifier: AGPL-3.0-only

package tools

import (
	"context"

	"github.com/hirerelay/hirerelay/internal/domain"
)

type boardSummary struct {
	ID         int64  `json:"id"`
	Board      string `json:"board" jsonschema:"the source and the slug of the board, such as greenhouse:acme"`
	Company    string `json:"company"`
	AddedAt    string `json:"added_at"`
	FetchedAt  string `json:"fetched_at,omitempty" jsonschema:"when a search last read the board without an error"`
	FetchError string `json:"fetch_error,omitempty" jsonschema:"the error of the last search, if it failed"`
}

type watchlistOutput struct {
	Boards []boardSummary `json:"boards"`
}

type watchCompanyInput struct {
	Address string `json:"address" jsonschema:"the URL of the job board or of a job on it, or source:slug"`
}

type unwatchCompanyInput struct {
	ID int64 `json:"id" jsonschema:"the board ID from list_watchlist"`
}

type noInput struct{}

func listWatchlistTool(watchlistService WatchlistService) Tool {
	listWatchlist := func(ctx context.Context, _ noInput) (watchlistOutput, error) {
		boards, err := watchlistService.Boards(ctx)
		if err != nil {
			return watchlistOutput{}, err
		}

		return watchlistOutputOf(boards), nil
	}

	return mustNewTool(Tool{
		Name:  "list_watchlist",
		Title: "List the watchlist",
		Description: "List the job boards of the companies that search_jobs reads, ordered by company. " +
			"A board with fetch_error failed in the last search.",
		SideEffect: SideEffectRead,
	}, listWatchlist)
}

func watchCompanyTool(watchlistService WatchlistService) Tool {
	watchCompany := func(ctx context.Context, input watchCompanyInput) (boardSummary, error) {
		board, err := watchlistService.Add(ctx, input.Address)
		if err != nil {
			return boardSummary{}, err
		}

		return boardSummaryOf(board), nil
	}

	return mustNewTool(Tool{
		Name:  "watch_company",
		Title: "Watch a company",
		Description: "Add the job board of a company to the watchlist, so that search_jobs reads it. hirerelay reads " +
			"boards on Greenhouse, Lever (global and EU) and Ashby. Give the URL of the board or of a job on it, " +
			"such as https://job-boards.greenhouse.io/acme, https://jobs.lever.co/acme, " +
			"https://jobs.eu.lever.co/acme or https://jobs.ashbyhq.com/acme, or source:slug, such as " +
			"greenhouse:acme, lever:acme, lever-eu:acme or ashby:acme. hirerelay checks that the board exists. " +
			"Adding a board again changes nothing.",
		SideEffect: SideEffectLocal,
		OpenWorld:  true,
	}, watchCompany)
}

func unwatchCompanyTool(watchlistService WatchlistService) Tool {
	unwatchCompany := func(ctx context.Context, input unwatchCompanyInput) (watchlistOutput, error) {
		if err := watchlistService.Remove(ctx, input.ID); err != nil {
			return watchlistOutput{}, err
		}

		boards, err := watchlistService.Boards(ctx)
		if err != nil {
			return watchlistOutput{}, err
		}

		return watchlistOutputOf(boards), nil
	}

	return mustNewTool(Tool{
		Name:  "unwatch_company",
		Title: "Stop watching a company",
		Description: "Remove a job board from the watchlist. The saved jobs of the board stay. " +
			"The result is the watchlist after the change.",
		SideEffect: SideEffectLocal,
	}, unwatchCompany)
}

func watchlistOutputOf(boards []domain.Board) watchlistOutput {
	output := watchlistOutput{Boards: make([]boardSummary, len(boards))}
	for i, board := range boards {
		output.Boards[i] = boardSummaryOf(board)
	}

	return output
}

func boardSummaryOf(board domain.Board) boardSummary {
	return boardSummary{
		ID:         board.ID,
		Board:      board.String(),
		Company:    board.Company,
		AddedAt:    formatTime(board.AddedAt),
		FetchedAt:  formatOptionalTime(board.FetchedAt),
		FetchError: board.FetchError,
	}
}
