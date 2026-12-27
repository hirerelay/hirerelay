// SPDX-License-Identifier: AGPL-3.0-only

package commands

import (
	"context"
	"fmt"
	"io"
	"strings"
	"text/tabwriter"

	"github.com/hirerelay/hirerelay/internal/domain"
	"github.com/hirerelay/hirerelay/internal/usecases"
)

const (
	saveSearchHint = "Save one: hirerelay searches save <name> --title \"product manager,product owner\" " +
		"--location Cyprus"
	readSearchHint = "Read the new jobs of a search with: hirerelay jobs --search <name> --status new"
)

// SavedSearchesCommand shows the saved searches with the number of their new jobs.
type SavedSearchesCommand struct {
	savedSearchUseCase SavedSearchUseCase
	out                io.Writer
}

func NewSavedSearchesCommand(savedSearchUseCase SavedSearchUseCase, out io.Writer) *SavedSearchesCommand {
	return &SavedSearchesCommand{savedSearchUseCase: savedSearchUseCase, out: out}
}

func (c *SavedSearchesCommand) Run(ctx context.Context) error {
	summaries, err := c.savedSearchUseCase.Summaries(ctx)
	if err != nil {
		return err
	}

	p := &printer{out: c.out}

	if len(summaries) == 0 {
		p.printf("There are no saved searches. %s\n", saveSearchHint)
		return p.err
	}

	table := tabwriter.NewWriter(c.out, 0, 0, 2, ' ', 0)
	tableRows := &printer{out: table}
	tableRows.printf("NAME\tNEW\tCONDITIONS\n")

	for _, summary := range summaries {
		search := summary.Search
		tableRows.printf("%s\t%d\t%s\n", singleLine(search.Name), summary.New, describeCriteria(search.Criteria))
	}

	if tableRows.err != nil {
		return tableRows.err
	}

	if err := table.Flush(); err != nil {
		return err
	}

	p.printf("%s\n", readSearchHint)

	return p.err
}

// SaveSearchCommand saves a search. A search with the same name is replaced.
type SaveSearchCommand struct {
	savedSearchService SavedSearchService
	out                io.Writer
}

func NewSaveSearchCommand(savedSearchService SavedSearchService, out io.Writer) *SaveSearchCommand {
	return &SaveSearchCommand{savedSearchService: savedSearchService, out: out}
}

func (c *SaveSearchCommand) Run(ctx context.Context, name string, criteria domain.JobCriteria) error {
	search, created, err := c.savedSearchService.Save(ctx, name, criteria)
	if err != nil {
		return err
	}

	action := "Saved"
	if !created {
		action = "Replaced"
	}

	p := &printer{out: c.out}
	p.printf("%s search %q: %s\n", action, singleLine(search.Name), describeCriteria(search.Criteria))
	p.printf("Read its jobs with: hirerelay jobs --search %q\n", singleLine(search.Name))

	return p.err
}

// RemoveSearchCommand removes a saved search. The jobs stay.
type RemoveSearchCommand struct {
	savedSearchService SavedSearchService
	out                io.Writer
}

func NewRemoveSearchCommand(savedSearchService SavedSearchService, out io.Writer) *RemoveSearchCommand {
	return &RemoveSearchCommand{savedSearchService: savedSearchService, out: out}
}

func (c *RemoveSearchCommand) Run(ctx context.Context, name string) error {
	if err := c.savedSearchService.Remove(ctx, name); err != nil {
		return err
	}

	_, err := fmt.Fprintf(c.out, "Removed search %q. The jobs stay.\n", singleLine(strings.TrimSpace(name)))

	return err
}

func printSearchSummaries(p *printer, summaries []usecases.SearchSummary) {
	if len(summaries) == 0 {
		return
	}

	p.printf("\nSaved searches:\n")

	for _, summary := range summaries {
		p.printf("  %s: %d new\n", singleLine(summary.Search.Name), summary.New)
	}

	p.printf("%s\n", readSearchHint)
}

// describeCriteria gives the conditions on one line, such as "titles: product manager; locations: Cyprus".
func describeCriteria(criteria domain.JobCriteria) string {
	var parts []string

	addList := func(label string, values []string) {
		if len(values) > 0 {
			parts = append(parts, label+": "+singleLine(strings.Join(values, ", ")))
		}
	}

	addList("titles", criteria.Titles)
	addList("keywords ("+string(criteria.Match)+")", criteria.Keywords)
	addList("exclude", criteria.Exclusions)
	addList("locations", criteria.Locations)
	addList("workplaces", stringsOf(criteria.Workplaces))
	addList("seniority", criteria.Seniority)

	if criteria.Relocation {
		parts = append(parts, "relocation")
	}

	if criteria.PostedWithinDays > 0 {
		parts = append(parts, fmt.Sprintf("posted within %d days", criteria.PostedWithinDays))
	}

	return strings.Join(parts, "; ")
}

func stringsOf[S ~string](values []S) []string {
	converted := make([]string, len(values))
	for i, value := range values {
		converted[i] = string(value)
	}

	return converted
}
