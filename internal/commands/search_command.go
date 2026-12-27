// SPDX-License-Identifier: AGPL-3.0-only

package commands

import (
	"context"
	"errors"
	"fmt"
	"io"
	"text/tabwriter"

	"github.com/hirerelay/hirerelay/internal/usecases"
)

var ErrSearchIncomplete = errors.New("the search could not read some career pages or aggregators")

// SearchCommand reads every career page on the watchlist and the aggregators and reports what it found, then the number
// of new jobs of each saved search. If a career page or an aggregator fails, SearchCommand reports the others and then
// returns an error.
type SearchCommand struct {
	searchUseCase SearchUseCase
	out           io.Writer
}

func NewSearchCommand(searchUseCase SearchUseCase, out io.Writer) *SearchCommand {
	return &SearchCommand{searchUseCase: searchUseCase, out: out}
}

func (c *SearchCommand) Run(ctx context.Context) error {
	report, err := c.searchUseCase.Run(ctx)
	if err != nil {
		return err
	}

	if err := c.printCareerPages(report.CareerPages); err != nil {
		return err
	}

	if err := c.printAggregators(report.Aggregators); err != nil {
		return err
	}

	p := &printer{out: c.out}
	total := report.Total()
	p.printf("\nFound %d jobs: %d new, %d closed.", total.Found, total.New, total.Closed)
	p.printf(" Read them with: hirerelay jobs\n")

	printSearchSummaries(p, report.Searches)

	if p.err != nil {
		return p.err
	}

	if failed := report.Failed(); failed > 0 {
		return fmt.Errorf("%w: %d failed", ErrSearchIncomplete, failed)
	}

	return nil
}

func (c *SearchCommand) printCareerPages(results []usecases.CareerPageResult) error {
	if len(results) == 0 {
		_, err := fmt.Fprintf(c.out, "The watchlist is empty. %s\n", watchHint)
		return err
	}

	table := tabwriter.NewWriter(c.out, 0, 0, 2, ' ', 0)
	rows := &printer{out: table}

	for _, result := range results {
		outcome := fmt.Sprintf("%d found, %d new, %d closed", result.Sync.Found, result.Sync.New, result.Sync.Closed)
		if result.Err != nil {
			outcome = "failed: " + singleLine(result.Err.Error())
		}

		rows.printf("%s\t%s\t%s\n", singleLine(result.CareerPage.Company), result.CareerPage, outcome)
	}

	if rows.err != nil {
		return rows.err
	}

	return table.Flush()
}

func (c *SearchCommand) printAggregators(results []usecases.AggregatorResult) error {
	if len(results) == 0 {
		return nil
	}

	if results[0].Skip == usecases.SkipNoSavedSearch {
		_, err := fmt.Fprintf(c.out, "\nThe aggregators need a saved search. %s\n", saveSearchHint)
		return err
	}

	if _, err := fmt.Fprintf(c.out, "\nAggregators:\n"); err != nil {
		return err
	}

	table := tabwriter.NewWriter(c.out, 0, 0, 2, ' ', 0)
	rows := &printer{out: table}

	for _, result := range results {
		rows.printf("  %s\t%s\n", result.Aggregator.Name, aggregatorOutcome(result))
	}

	if rows.err != nil {
		return rows.err
	}

	return table.Flush()
}

// aggregatorOutcome tells what the search did with one aggregator, such as "40 found, 3 meet a saved search, 1 new".
func aggregatorOutcome(result usecases.AggregatorResult) string {
	if result.Err != nil {
		return "failed: " + singleLine(result.Err.Error())
	}

	switch result.Skip {
	case usecases.SkipNoSavedSearch:
		return "skipped: no saved search"
	case usecases.SkipRecentFetch:
		next := result.FetchedAt.Add(result.Aggregator.MinInterval)
		return fmt.Sprintf("skipped: read at %s, next read after %s", formatTime(result.FetchedAt), formatTime(next))
	case usecases.NotSkipped:
	}

	return fmt.Sprintf("%d found, %d meet a saved search, %d new", result.Found, result.Kept, result.New)
}
