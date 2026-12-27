// SPDX-License-Identifier: AGPL-3.0-only

package commands

import (
	"context"
	"errors"
	"fmt"
	"io"
	"text/tabwriter"
)

var (
	ErrNoAddress      = errors.New("give the URL of a career page or source:slug: hirerelay watch add <address>")
	ErrNoCareerPageID = errors.New("give the career page ID from hirerelay watch: hirerelay watch remove <id>")
)

const watchHint = "Add a company by the URL of its Greenhouse, Lever or Ashby career page: hirerelay watch add <URL>"

// WatchlistCommand shows the career pages on the watchlist and the result of their last search.
type WatchlistCommand struct {
	watchlistService WatchlistService
	out              io.Writer
}

func NewWatchlistCommand(watchlistService WatchlistService, out io.Writer) *WatchlistCommand {
	return &WatchlistCommand{watchlistService: watchlistService, out: out}
}

func (c *WatchlistCommand) Run(ctx context.Context) error {
	careerPages, err := c.watchlistService.CareerPages(ctx)
	if err != nil {
		return err
	}

	p := &printer{out: c.out}

	if len(careerPages) == 0 {
		p.printf("The watchlist is empty. %s\n", watchHint)
		return p.err
	}

	table := tabwriter.NewWriter(c.out, 0, 0, 2, ' ', 0)
	tableRows := &printer{out: table}
	tableRows.printf("ID\tCAREER PAGE\tCOMPANY\tLAST SEARCH\n")

	for _, careerPage := range careerPages {
		lastSearch := "not yet"

		switch {
		case careerPage.FetchError != "":
			lastSearch = "failed: " + singleLine(careerPage.FetchError)
		case !careerPage.FetchedAt.IsZero():
			lastSearch = formatTime(careerPage.FetchedAt)
		}

		tableRows.printf("%d\t%s\t%s\t%s\n", careerPage.ID, careerPage, singleLine(careerPage.Company), lastSearch)
	}

	if tableRows.err != nil {
		return tableRows.err
	}

	return table.Flush()
}

// WatchCommand adds career pages to the watchlist. If one address fails, WatchCommand adds the others and then returns
// the errors.
type WatchCommand struct {
	watchlistUseCase WatchlistUseCase
	out              io.Writer
}

func NewWatchCommand(watchlistUseCase WatchlistUseCase, out io.Writer) *WatchCommand {
	return &WatchCommand{watchlistUseCase: watchlistUseCase, out: out}
}

func (c *WatchCommand) Run(ctx context.Context, addresses []string) error {
	if len(addresses) == 0 {
		return ErrNoAddress
	}

	p := &printer{out: c.out}

	var failures []error

	for _, address := range addresses {
		careerPage, err := c.watchlistUseCase.Add(ctx, address)
		if err != nil {
			failures = append(failures, err)
			continue
		}

		p.printf("Watching %s (%s), career page %d\n", singleLine(careerPage.Company), careerPage, careerPage.ID)
	}

	if p.err != nil {
		return p.err
	}

	return errors.Join(failures...)
}

// UnwatchCommand removes a career page from the watchlist. The saved jobs of the career page stay.
type UnwatchCommand struct {
	watchlistService WatchlistService
	out              io.Writer
}

func NewUnwatchCommand(watchlistService WatchlistService, out io.Writer) *UnwatchCommand {
	return &UnwatchCommand{watchlistService: watchlistService, out: out}
}

func (c *UnwatchCommand) Run(ctx context.Context, id int64) error {
	if id <= 0 {
		return ErrNoCareerPageID
	}

	if err := c.watchlistService.Remove(ctx, id); err != nil {
		return err
	}

	_, err := fmt.Fprintf(c.out, "Stopped watching career page %d. Its saved jobs stay.\n", id)

	return err
}
