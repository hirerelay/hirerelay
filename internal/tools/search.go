// SPDX-License-Identifier: AGPL-3.0-only

package tools

import (
	"context"

	"github.com/hirerelay/hirerelay/internal/domain"
	"github.com/hirerelay/hirerelay/internal/usecases"
)

type careerPageSearch struct {
	CareerPage string `json:"career_page" jsonschema:"the source and the slug, such as greenhouse:acme"`
	Company    string `json:"company"`
	Found      int    `json:"found" jsonschema:"the number of open postings on the career page"`
	New        int    `json:"new" jsonschema:"the number of postings that hirerelay did not have before"`
	Closed     int    `json:"closed" jsonschema:"the number of saved jobs that are no longer on the career page"`
	Error      string `json:"error,omitempty" jsonschema:"why the search could not read the career page"`
}

type aggregatorSearch struct {
	Aggregator     string `json:"aggregator" jsonschema:"the name of the aggregator, such as remotive"`
	Found          int    `json:"found" jsonschema:"the number of postings that the aggregator gave"`
	Kept           int    `json:"kept" jsonschema:"the number of postings that meet a saved search and were saved"`
	New            int    `json:"new" jsonschema:"the number of kept postings that hirerelay did not have before"`
	Skipped        string `json:"skipped,omitempty" jsonschema:"why the search did not read the aggregator"`
	NextFetchAfter string `json:"next_fetch_after,omitempty" jsonschema:"when a search can read the aggregator again"`
	Error          string `json:"error,omitempty" jsonschema:"why the search could not read the aggregator"`
}

type searchNewJobs struct {
	Name    string `json:"name"`
	NewJobs int    `json:"new_jobs" jsonschema:"the number of jobs with the status new that meet the conditions"`
}

type searchJobsOutput struct {
	CareerPages []careerPageSearch `json:"career_pages"`
	Aggregators []aggregatorSearch `json:"aggregators"`
	Found       int                `json:"found" jsonschema:"the number of postings that the search saved"`
	New         int                `json:"new"`
	Closed      int                `json:"closed"`
	Failed      int                `json:"failed" jsonschema:"the number of career pages and aggregators that failed"`
	Searches    []searchNewJobs    `json:"searches" jsonschema:"the saved searches"`
}

func searchJobsTool(searchUseCase SearchUseCase) Tool {
	searchJobs := func(ctx context.Context, _ noInput) (searchJobsOutput, error) {
		report, err := searchUseCase.Run(ctx)
		if err != nil {
			return searchJobsOutput{}, err
		}

		return searchOutputOf(report), nil
	}

	return mustNewTool(Tool{
		Name:  "search_jobs",
		Title: "Search for new jobs",
		Description: "Read the career page of every company on the watchlist and the aggregators, which are job " +
			"sites with the postings of many companies, such as Remotive or the Hacker News \"Who is hiring?\" " +
			"thread. Save all postings of the career pages, and the postings of the aggregators that meet a " +
			"saved search: without saved searches, the aggregators are skipped, so save one with save_search " +
			"first. An aggregator that was read recently is skipped until its terms allow the next read. " +
			"New postings get the status new; saved jobs that left their career page are marked closed. " +
			"A career page or an aggregator that fails does not stop the others. The result also counts the " +
			"new jobs of each saved search. Then use list_jobs with the status new, and with search set to a " +
			"saved search, to read the new jobs. To follow a company, add it with watch_company.",
		SideEffect: SideEffectLocal,
		OpenWorld:  true,
	}, searchJobs)
}

func searchOutputOf(report usecases.SearchReport) searchJobsOutput {
	total := report.Total()

	output := searchJobsOutput{
		CareerPages: make([]careerPageSearch, len(report.CareerPages)),
		Aggregators: make([]aggregatorSearch, len(report.Aggregators)),
		Found:       total.Found,
		New:         total.New,
		Closed:      total.Closed,
		Failed:      report.Failed(),
		Searches:    searchNewJobsOf(report.Searches),
	}

	for i, result := range report.CareerPages {
		output.CareerPages[i] = careerPageSearch{
			CareerPage: result.CareerPage.String(),
			Company:    result.CareerPage.Company,
			Found:      result.Sync.Found,
			New:        result.Sync.New,
			Closed:     result.Sync.Closed,
		}

		if result.Err != nil {
			output.CareerPages[i].Error = result.Err.Error()
		}
	}

	for i, result := range report.Aggregators {
		output.Aggregators[i] = aggregatorSearchOf(result)
	}

	return output
}

func aggregatorSearchOf(result usecases.AggregatorResult) aggregatorSearch {
	search := aggregatorSearch{
		Aggregator: result.Aggregator.Name,
		Found:      result.Found,
		Kept:       result.Kept,
		New:        result.New,
		Skipped:    string(result.Skip),
	}

	if result.Skip == usecases.SkipRecentFetch {
		search.NextFetchAfter = formatTime(result.FetchedAt.Add(result.Aggregator.MinInterval))
	}

	if result.Err != nil {
		search.Error = result.Err.Error()
	}

	return search
}

func searchNewJobsOf(summaries []domain.SearchSummary) []searchNewJobs {
	counts := make([]searchNewJobs, len(summaries))
	for i, summary := range summaries {
		counts[i] = searchNewJobs{Name: summary.Search.Name, NewJobs: summary.New}
	}

	return counts
}
