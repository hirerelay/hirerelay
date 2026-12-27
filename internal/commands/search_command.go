// SPDX-License-Identifier: AGPL-3.0-only

package commands

import (
	"context"
	"errors"
	"fmt"
	"io"
	"text/tabwriter"
)

var ErrSearchIncomplete = errors.New("the search could not read some boards")

// SearchCommand reads every board on the watchlist and reports what it found, then the number of new jobs of each
// saved search. If a board fails, SearchCommand reports the others and then returns an error.
type SearchCommand struct {
	searchService      SearchService
	savedSearchUseCase SavedSearchUseCase
	out                io.Writer
}

func NewSearchCommand(
	searchService SearchService, savedSearchUseCase SavedSearchUseCase, out io.Writer,
) *SearchCommand {
	return &SearchCommand{searchService: searchService, savedSearchUseCase: savedSearchUseCase, out: out}
}

func (c *SearchCommand) Run(ctx context.Context) error {
	report, err := c.searchService.Run(ctx)
	if err != nil {
		return err
	}

	p := &printer{out: c.out}

	if len(report.Boards) == 0 {
		p.printf("The watchlist is empty. %s\n", watchHint)
		return p.err
	}

	table := tabwriter.NewWriter(c.out, 0, 0, 2, ' ', 0)
	tableRows := &printer{out: table}

	for _, result := range report.Boards {
		outcome := fmt.Sprintf("%d found, %d new, %d closed", result.Sync.Found, result.Sync.New, result.Sync.Closed)
		if result.Err != nil {
			outcome = "failed: " + singleLine(result.Err.Error())
		}

		tableRows.printf("%s\t%s\t%s\n", singleLine(result.Board.Company), result.Board, outcome)
	}

	if tableRows.err != nil {
		return tableRows.err
	}

	if err := table.Flush(); err != nil {
		return err
	}

	total := report.Total()
	p.printf("\nFound %d jobs: %d new, %d closed.", total.Found, total.New, total.Closed)
	p.printf(" Read them with: hirerelay jobs\n")

	summaries, err := c.savedSearchUseCase.Summaries(ctx)
	if err != nil {
		return err
	}

	printSearchSummaries(p, summaries)

	if p.err != nil {
		return p.err
	}

	if failed := report.Failed(); failed > 0 {
		return fmt.Errorf("%w: %d of %d boards", ErrSearchIncomplete, failed, len(report.Boards))
	}

	return nil
}
