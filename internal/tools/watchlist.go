// SPDX-License-Identifier: AGPL-3.0-only

package tools

import (
	"context"

	"github.com/hirerelay/hirerelay/internal/domain"
)

type careerPageSummary struct {
	ID         int64  `json:"id"`
	CareerPage string `json:"career_page" jsonschema:"the source and the slug, such as greenhouse:acme"`
	Company    string `json:"company"`
	AddedAt    string `json:"added_at"`
	FetchedAt  string `json:"fetched_at,omitempty" jsonschema:"when a search last read it without an error"`
	FetchError string `json:"fetch_error,omitempty" jsonschema:"the error of the last search, if it failed"`
}

type watchlistOutput struct {
	CareerPages []careerPageSummary `json:"career_pages"`
}

type watchCompanyInput struct {
	Address string `json:"address" jsonschema:"the URL of the career page or of a job on it, or source:slug"`
}

type unwatchCompanyInput struct {
	ID int64 `json:"id" jsonschema:"the career page ID from list_watchlist"`
}

type noInput struct{}

func listWatchlistTool(watchlistService WatchlistService) Tool {
	listWatchlist := func(ctx context.Context, _ noInput) (watchlistOutput, error) {
		careerPages, err := watchlistService.CareerPages(ctx)
		if err != nil {
			return watchlistOutput{}, err
		}

		return watchlistOutputOf(careerPages), nil
	}

	return mustNewTool(Tool{
		Name:  "list_watchlist",
		Title: "List the watchlist",
		Description: "List the career pages of the companies that search_jobs reads, ordered by company. " +
			"A career page with fetch_error failed in the last search.",
		SideEffect: SideEffectRead,
	}, listWatchlist)
}

func watchCompanyTool(watchlistUseCase WatchlistUseCase) Tool {
	watchCompany := func(ctx context.Context, input watchCompanyInput) (careerPageSummary, error) {
		careerPage, err := watchlistUseCase.Add(ctx, input.Address)
		if err != nil {
			return careerPageSummary{}, err
		}

		return careerPageSummaryOf(careerPage), nil
	}

	return mustNewTool(Tool{
		Name:  "watch_company",
		Title: "Watch a company",
		Description: "Add the career page of a company to the watchlist, so that search_jobs reads it. " +
			"hirerelay reads career pages on Greenhouse, Lever (global and EU) and Ashby. Give the URL of the " +
			"career page or of a job on it, such as https://job-boards.greenhouse.io/acme, " +
			"https://jobs.lever.co/acme, https://jobs.eu.lever.co/acme or https://jobs.ashbyhq.com/acme, or " +
			"source:slug, such as greenhouse:acme, lever:acme, lever-eu:acme or ashby:acme. hirerelay checks " +
			"that the career page exists. Adding a career page again changes nothing.",
		SideEffect:   SideEffectLocal,
		LoggedInputs: []string{"address"},
		OpenWorld:    true,
	}, watchCompany)
}

func unwatchCompanyTool(watchlistService WatchlistService) Tool {
	unwatchCompany := func(ctx context.Context, input unwatchCompanyInput) (watchlistOutput, error) {
		if err := watchlistService.Remove(ctx, input.ID); err != nil {
			return watchlistOutput{}, err
		}

		careerPages, err := watchlistService.CareerPages(ctx)
		if err != nil {
			return watchlistOutput{}, err
		}

		return watchlistOutputOf(careerPages), nil
	}

	return mustNewTool(Tool{
		Name:  "unwatch_company",
		Title: "Stop watching a company",
		Description: "Remove a career page from the watchlist. The saved jobs of the career page stay. " +
			"The result is the watchlist after the change.",
		SideEffect:   SideEffectLocal,
		LoggedInputs: []string{"id"},
	}, unwatchCompany)
}

func watchlistOutputOf(careerPages []domain.CareerPage) watchlistOutput {
	output := watchlistOutput{CareerPages: make([]careerPageSummary, len(careerPages))}
	for i, careerPage := range careerPages {
		output.CareerPages[i] = careerPageSummaryOf(careerPage)
	}

	return output
}

func careerPageSummaryOf(careerPage domain.CareerPage) careerPageSummary {
	return careerPageSummary{
		ID:         careerPage.ID,
		CareerPage: careerPage.String(),
		Company:    careerPage.Company,
		AddedAt:    formatTime(careerPage.AddedAt),
		FetchedAt:  formatOptionalTime(careerPage.FetchedAt),
		FetchError: careerPage.FetchError,
	}
}
