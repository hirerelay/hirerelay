// SPDX-License-Identifier: AGPL-3.0-only

package tools

import (
	"context"

	"github.com/hirerelay/hirerelay/internal/services"
	"github.com/hirerelay/hirerelay/internal/usecases"
)

type boardSearch struct {
	Board   string `json:"board" jsonschema:"the source and the slug of the board, such as greenhouse:acme"`
	Company string `json:"company"`
	Found   int    `json:"found" jsonschema:"the number of open postings on the board"`
	New     int    `json:"new" jsonschema:"the number of postings that hirerelay did not have before"`
	Closed  int    `json:"closed" jsonschema:"the number of saved jobs that are no longer on the board"`
	Error   string `json:"error,omitempty" jsonschema:"why the search could not read the board"`
}

type searchNewJobs struct {
	Name    string `json:"name"`
	NewJobs int    `json:"new_jobs" jsonschema:"the number of jobs with the status new that meet the conditions"`
}

type searchJobsOutput struct {
	Boards   []boardSearch   `json:"boards"`
	Found    int             `json:"found"`
	New      int             `json:"new"`
	Closed   int             `json:"closed"`
	Failed   int             `json:"failed" jsonschema:"the number of boards that the search could not read"`
	Searches []searchNewJobs `json:"searches" jsonschema:"the saved searches"`
}

func searchJobsTool(searchService SearchService, savedSearchUseCase SavedSearchUseCase) Tool {
	searchJobs := func(ctx context.Context, _ noInput) (searchJobsOutput, error) {
		report, err := searchService.Run(ctx)
		if err != nil {
			return searchJobsOutput{}, err
		}

		summaries, err := savedSearchUseCase.Summaries(ctx)
		if err != nil {
			return searchJobsOutput{}, err
		}

		output := searchOutputOf(report)
		output.Searches = searchNewJobsOf(summaries)

		return output, nil
	}

	return mustNewTool(Tool{
		Name:  "search_jobs",
		Title: "Search for new jobs",
		Description: "Read the job board of every company on the watchlist and save the postings as jobs. New " +
			"postings get the status new; saved jobs that left their board are marked closed. A board that fails " +
			"does not stop the others. The result also counts the new jobs of each saved search. Then use " +
			"list_jobs with the status new, and with search set to a saved search if there is one, to read the " +
			"new jobs. If the watchlist is empty, add companies with watch_company first.",
		SideEffect: SideEffectLocal,
		OpenWorld:  true,
	}, searchJobs)
}

func searchOutputOf(report services.SearchReport) searchJobsOutput {
	total := report.Total()

	output := searchJobsOutput{
		Boards: make([]boardSearch, len(report.Boards)),
		Found:  total.Found,
		New:    total.New,
		Closed: total.Closed,
		Failed: report.Failed(),
	}

	for i, result := range report.Boards {
		output.Boards[i] = boardSearch{
			Board:   result.Board.String(),
			Company: result.Board.Company,
			Found:   result.Sync.Found,
			New:     result.Sync.New,
			Closed:  result.Sync.Closed,
		}

		if result.Err != nil {
			output.Boards[i].Error = result.Err.Error()
		}
	}

	return output
}

func searchNewJobsOf(summaries []usecases.SearchSummary) []searchNewJobs {
	counts := make([]searchNewJobs, len(summaries))
	for i, summary := range summaries {
		counts[i] = searchNewJobs{Name: summary.Search.Name, NewJobs: summary.New}
	}

	return counts
}
