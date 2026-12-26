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
	ErrNoAddress = errors.New("give the URL of a job board or source:slug: hirerelay watch add <address>")
	ErrNoBoardID = errors.New("give the board ID from hirerelay watch: hirerelay watch remove <id>")
)

const watchHint = "Add a company by the URL of its Greenhouse, Lever or Ashby job board: hirerelay watch add <URL>"

// WatchlistCommand shows the boards on the watchlist and the result of their last search.
type WatchlistCommand struct {
	watchlistService WatchlistService
	out              io.Writer
}

func NewWatchlistCommand(watchlistService WatchlistService, out io.Writer) *WatchlistCommand {
	return &WatchlistCommand{watchlistService: watchlistService, out: out}
}

func (c *WatchlistCommand) Run(ctx context.Context) error {
	boards, err := c.watchlistService.Boards(ctx)
	if err != nil {
		return err
	}

	p := &printer{out: c.out}

	if len(boards) == 0 {
		p.printf("The watchlist is empty. %s\n", watchHint)
		return p.err
	}

	table := tabwriter.NewWriter(c.out, 0, 0, 2, ' ', 0)
	tableRows := &printer{out: table}
	tableRows.printf("ID\tBOARD\tCOMPANY\tLAST SEARCH\n")

	for _, board := range boards {
		lastSearch := "not yet"

		switch {
		case board.FetchError != "":
			lastSearch = "failed: " + singleLine(board.FetchError)
		case !board.FetchedAt.IsZero():
			lastSearch = formatTime(board.FetchedAt)
		}

		tableRows.printf("%d\t%s\t%s\t%s\n", board.ID, board, singleLine(board.Company), lastSearch)
	}

	if tableRows.err != nil {
		return tableRows.err
	}

	return table.Flush()
}

// WatchCommand adds boards to the watchlist. If one address fails, WatchCommand adds the others and then returns the
// errors.
type WatchCommand struct {
	watchlistService WatchlistService
	out              io.Writer
}

func NewWatchCommand(watchlistService WatchlistService, out io.Writer) *WatchCommand {
	return &WatchCommand{watchlistService: watchlistService, out: out}
}

func (c *WatchCommand) Run(ctx context.Context, addresses []string) error {
	if len(addresses) == 0 {
		return ErrNoAddress
	}

	p := &printer{out: c.out}

	var failures []error

	for _, address := range addresses {
		board, err := c.watchlistService.Add(ctx, address)
		if err != nil {
			failures = append(failures, err)
			continue
		}

		p.printf("Watching %s (%s), board %d\n", singleLine(board.Company), board, board.ID)
	}

	if p.err != nil {
		return p.err
	}

	return errors.Join(failures...)
}

// UnwatchCommand removes a board from the watchlist. The saved jobs of the board stay.
type UnwatchCommand struct {
	watchlistService WatchlistService
	out              io.Writer
}

func NewUnwatchCommand(watchlistService WatchlistService, out io.Writer) *UnwatchCommand {
	return &UnwatchCommand{watchlistService: watchlistService, out: out}
}

func (c *UnwatchCommand) Run(ctx context.Context, id int64) error {
	if id <= 0 {
		return ErrNoBoardID
	}

	if err := c.watchlistService.Remove(ctx, id); err != nil {
		return err
	}

	_, err := fmt.Fprintf(c.out, "Stopped watching board %d. Its saved jobs stay.\n", id)

	return err
}
