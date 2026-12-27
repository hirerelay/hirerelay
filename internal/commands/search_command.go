// SPDX-License-Identifier: AGPL-3.0-only

package commands

import (
	"context"
	"errors"
	"fmt"
	"io"
	"text/tabwriter"
)

var ErrSearchIncomplete = errors.New("the search could not read some career pages")

// SearchCommand reads every career page on the watchlist and reports what it found, then the number of new jobs of each
// saved search. If a career page fails, SearchCommand reports the others and then returns an error.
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

	p := &printer{out: c.out}

	if len(report.CareerPages) == 0 {
		p.printf("The watchlist is empty. %s\n", watchHint)
		return p.err
	}

	table := tabwriter.NewWriter(c.out, 0, 0, 2, ' ', 0)
	tableRows := &printer{out: table}

	for _, result := range report.CareerPages {
		outcome := fmt.Sprintf("%d found, %d new, %d closed", result.Sync.Found, result.Sync.New, result.Sync.Closed)
		if result.Err != nil {
			outcome = "failed: " + singleLine(result.Err.Error())
		}

		tableRows.printf("%s\t%s\t%s\n", singleLine(result.CareerPage.Company), result.CareerPage, outcome)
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

	printSearchSummaries(p, report.Searches)

	if p.err != nil {
		return p.err
	}

	if failed := report.Failed(); failed > 0 {
		return fmt.Errorf("%w: %d of %d career pages", ErrSearchIncomplete, failed, len(report.CareerPages))
	}

	return nil
}
