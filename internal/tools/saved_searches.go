// SPDX-License-Identifier: AGPL-3.0-only

package tools

import (
	"context"

	"github.com/hirerelay/hirerelay/internal/domain"
)

type savedSearch struct {
	Name             string   `json:"name"`
	Titles           []string `json:"titles"`
	Keywords         []string `json:"keywords"`
	Match            string   `json:"match" jsonschema:"any: one keyword is enough; all: each keyword is necessary"`
	Exclusions       []string `json:"exclusions"`
	Locations        []string `json:"locations"`
	Workplaces       []string `json:"workplaces"`
	Seniority        []string `json:"seniority"`
	Relocation       bool     `json:"relocation"`
	PostedWithinDays int      `json:"posted_within_days" jsonschema:"0 sets no limit"`
}

type searchSummary struct {
	savedSearch
	NewJobs int `json:"new_jobs" jsonschema:"the number of jobs with the status new that meet the conditions"`
}

type listSearchesOutput struct {
	Searches []searchSummary `json:"searches"`
}

type saveSearchInput struct {
	Name             string   `json:"name" jsonschema:"a short name for the search, such as product in Cyprus"`
	Titles           []string `json:"titles,omitempty"`
	Keywords         []string `json:"keywords,omitempty"`
	Match            string   `json:"match,omitempty" jsonschema:"any (the default) or all"`
	Exclusions       []string `json:"exclusions,omitempty" jsonschema:"the title and the company contain none of them"`
	Locations        []string `json:"locations,omitempty"`
	Workplaces       []string `json:"workplaces,omitempty" jsonschema:"a job with an unknown workplace also matches"`
	Seniority        []string `json:"seniority,omitempty"`
	Relocation       bool     `json:"relocation,omitempty"`
	PostedWithinDays int      `json:"posted_within_days,omitempty"`
}

type saveSearchOutput struct {
	savedSearch
	Created bool `json:"created" jsonschema:"true for a new search; false if a search with this name was replaced"`
}

type deleteSearchInput struct {
	Name string `json:"name" jsonschema:"the name of the saved search, from list_searches"`
}

func listSearchesTool(savedSearchUseCase SavedSearchUseCase) Tool {
	listSearches := func(ctx context.Context, _ noInput) (listSearchesOutput, error) {
		return searchesOf(ctx, savedSearchUseCase)
	}

	return mustNewTool(Tool{
		Name:  "list_searches",
		Title: "List the saved searches",
		Description: "List the saved searches by name, with their conditions and the number of their jobs with the " +
			"status new. To read the jobs of a search, use list_jobs with search set to its name.",
		SideEffect: SideEffectRead,
	}, listSearches)
}

func saveSearchTool(savedSearchService SavedSearchService) Tool {
	saveSearch := func(ctx context.Context, input saveSearchInput) (saveSearchOutput, error) {
		workplaces := make([]domain.Workplace, len(input.Workplaces))
		for i, workplace := range input.Workplaces {
			workplaces[i] = domain.Workplace(workplace)
		}

		search, created, err := savedSearchService.Save(ctx, input.Name, domain.JobCriteria{
			Titles:           input.Titles,
			Keywords:         input.Keywords,
			Match:            domain.KeywordMatch(input.Match),
			Exclusions:       input.Exclusions,
			Locations:        input.Locations,
			Workplaces:       workplaces,
			Seniority:        input.Seniority,
			Relocation:       input.Relocation,
			PostedWithinDays: input.PostedWithinDays,
		})
		if err != nil {
			return saveSearchOutput{}, err
		}

		return saveSearchOutput{savedSearch: savedSearchOf(search), Created: created}, nil
	}

	tool := mustNewTool(Tool{
		Name:  "save_search",
		Title: "Save a search",
		Description: "Save the conditions of the jobs that the user looks for under a name. Then list_jobs with " +
			"search shows only the jobs that meet them, and search_jobs and list_searches count their new jobs. " +
			"A job matches when it meets each condition that is given. Titles, keywords, exclusions, locations " +
			"and seniority are phrases that match whole words, in upper or lower case, with or without accents: " +
			"\"product manager\" does not match \"product management\", so give each form that the user wants. " +
			"Put the roles in titles, with each related role that the user accepts, such as product owner. Put " +
			"the skills, languages and industries in keywords: a posting tells them in its description. " +
			"Use only the conditions that the user asked for. Saving a search with the name of a saved search " +
			"replaces it.",
		SideEffect: SideEffectLocal,
	}, saveSearch)
	properties := tool.InputSchema.Properties
	properties["titles"].Description = "phrases; the title contains one of them, such as product manager"
	properties["keywords"].Description = "phrases; the title or the description contains one of them, or each of " +
		"them if match is all"
	properties["locations"].Description = "phrases; the location contains one of them, such as a city, a country " +
		"or Europe"
	properties["seniority"].Description = "phrases; the title contains one of them, such as senior or lead"
	properties["relocation"].Description = "true: the posting tells about relocation or visa sponsorship"
	properties["posted_within_days"].Description = "the job was posted in this number of days; 0 sets no limit"
	properties["match"].Enum = keywordMatchEnum()
	properties["workplaces"].Items.Enum = searchWorkplaceEnum()

	return tool
}

func deleteSearchTool(savedSearchService SavedSearchService, savedSearchUseCase SavedSearchUseCase) Tool {
	deleteSearch := func(ctx context.Context, input deleteSearchInput) (listSearchesOutput, error) {
		if err := savedSearchService.Remove(ctx, input.Name); err != nil {
			return listSearchesOutput{}, err
		}

		return searchesOf(ctx, savedSearchUseCase)
	}

	return mustNewTool(Tool{
		Name:        "delete_search",
		Title:       "Delete a saved search",
		Description: "Remove a saved search. The jobs stay. The result is the list of saved searches after the change.",
		SideEffect:  SideEffectLocal,
	}, deleteSearch)
}

func searchesOf(ctx context.Context, savedSearchUseCase SavedSearchUseCase) (listSearchesOutput, error) {
	summaries, err := savedSearchUseCase.Summaries(ctx)
	if err != nil {
		return listSearchesOutput{}, err
	}

	output := listSearchesOutput{Searches: make([]searchSummary, len(summaries))}
	for i, summary := range summaries {
		output.Searches[i] = searchSummary{savedSearch: savedSearchOf(summary.Search), NewJobs: summary.New}
	}

	return output, nil
}

func savedSearchOf(search domain.SavedSearch) savedSearch {
	criteria := search.Criteria

	workplaces := make([]string, len(criteria.Workplaces))
	for i, workplace := range criteria.Workplaces {
		workplaces[i] = string(workplace)
	}

	return savedSearch{
		Name:             search.Name,
		Titles:           criteria.Titles,
		Keywords:         criteria.Keywords,
		Match:            string(criteria.Match),
		Exclusions:       criteria.Exclusions,
		Locations:        criteria.Locations,
		Workplaces:       workplaces,
		Seniority:        criteria.Seniority,
		Relocation:       criteria.Relocation,
		PostedWithinDays: criteria.PostedWithinDays,
	}
}

func keywordMatchEnum() []any {
	matches := domain.KeywordMatches()

	enum := make([]any, len(matches))
	for i, match := range matches {
		enum[i] = string(match)
	}

	return enum
}

func searchWorkplaceEnum() []any {
	return []any{
		string(domain.WorkplaceRemote), string(domain.WorkplaceHybrid), string(domain.WorkplaceOnsite),
	}
}
