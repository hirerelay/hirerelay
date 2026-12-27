// SPDX-License-Identifier: AGPL-3.0-only

package usecases

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"sync"
	"time"

	"github.com/cenkalti/backoff/v7"

	"github.com/hirerelay/hirerelay/internal/domain"
	"github.com/hirerelay/hirerelay/sources"
)

// FetchPolicy tells how a search reads the boards. Workers is the number of boards that the search reads at the same
// time. Attempts counts the first attempt too. The pause before the second attempt is about FirstDelay, and each next
// pause is Multiplier times longer, with a random change of up to 50% so that the workers do not retry together.
// MaxRetryTime limits all retries of one board.
type FetchPolicy struct {
	Workers      int
	Attempts     uint
	FirstDelay   time.Duration
	Multiplier   float64
	MaxRetryTime time.Duration
}

func DefaultFetchPolicy() FetchPolicy {
	return FetchPolicy{
		Workers:      4,
		Attempts:     3,
		FirstDelay:   500 * time.Millisecond,
		Multiplier:   2,
		MaxRetryTime: 30 * time.Second,
	}
}

type SearchUseCase struct {
	watchlistService   watchlistService
	jobService         jobService
	savedSearchService savedSearchService
	policy             FetchPolicy
	logger             *slog.Logger
}

// NewSearchUseCase uses at least one worker and one attempt, whatever the policy says.
func NewSearchUseCase(
	watchlistService watchlistService,
	jobService jobService,
	savedSearchService savedSearchService,
	policy FetchPolicy,
	logger *slog.Logger,
) *SearchUseCase {
	policy.Workers = max(policy.Workers, 1)
	policy.Attempts = max(policy.Attempts, 1)

	return &SearchUseCase{
		watchlistService:   watchlistService,
		jobService:         jobService,
		savedSearchService: savedSearchService,
		policy:             policy,
		logger:             logger,
	}
}

// BoardResult tells what a search found on one board. If Err is not nil, the search saved nothing from the board.
type BoardResult struct {
	Board domain.Board
	Sync  domain.BoardSync
	Err   error
}

// SearchReport tells what a search found on each board, and how many new jobs each saved search has after it.
type SearchReport struct {
	Boards   []BoardResult
	Searches []domain.SearchSummary
}

func (r SearchReport) Total() domain.BoardSync {
	var total domain.BoardSync

	for _, result := range r.Boards {
		total.Found += result.Sync.Found
		total.New += result.Sync.New
		total.Closed += result.Sync.Closed
	}

	return total
}

func (r SearchReport) Failed() int {
	failed := 0

	for _, result := range r.Boards {
		if result.Err != nil {
			failed++
		}
	}

	return failed
}

// Run fetches every board on the watchlist and saves the postings as jobs, then counts the new jobs of each saved
// search. A board that fails does not stop the others, and it closes none of its jobs. Run returns an error only if it
// cannot read the watchlist or the saved searches, or if ctx ends.
func (u *SearchUseCase) Run(ctx context.Context) (SearchReport, error) {
	boards, err := u.watchlistService.Boards(ctx)
	if err != nil {
		return SearchReport{}, err
	}

	results := make([]BoardResult, len(boards))
	slots := make(chan struct{}, u.policy.Workers)

	var workers sync.WaitGroup

	for i, board := range boards {
		search := func() {
			slots <- struct{}{}
			defer func() { <-slots }()

			results[i] = u.searchBoard(ctx, board)
		}

		workers.Go(search)
	}

	workers.Wait()

	if err := ctx.Err(); err != nil {
		return SearchReport{Boards: results}, err
	}

	searches, err := u.savedSearchService.All(ctx)
	if err != nil {
		return SearchReport{Boards: results}, err
	}

	summaries, err := u.jobService.SearchSummaries(ctx, searches)
	if err != nil {
		return SearchReport{Boards: results}, err
	}

	return SearchReport{Boards: results, Searches: summaries}, nil
}

func (u *SearchUseCase) searchBoard(ctx context.Context, board domain.Board) BoardResult {
	sync, err := u.syncBoard(ctx, board)
	if err != nil {
		if recordErr := u.watchlistService.MarkFailed(ctx, board.ID, err.Error()); recordErr != nil {
			err = errors.Join(err, recordErr)
		}

		return BoardResult{Board: board, Err: err}
	}

	return BoardResult{Board: board, Sync: sync, Err: u.watchlistService.MarkFetched(ctx, board.ID)}
}

// syncBoard fetches the postings of the board and saves them as its jobs.
func (u *SearchUseCase) syncBoard(ctx context.Context, board domain.Board) (domain.BoardSync, error) {
	fetched, err := u.fetchWithRetry(ctx, board)
	if err != nil {
		return domain.BoardSync{}, err
	}

	return u.jobService.SyncBoard(ctx, board.ID, fetched)
}

func (u *SearchUseCase) fetchWithRetry(ctx context.Context, board domain.Board) ([]domain.FetchedJob, error) {
	fetch := func() ([]domain.FetchedJob, error) {
		fetched, err := u.watchlistService.Fetch(ctx, board)
		return fetched, retryDecision(err)
	}

	delays := backoff.NewExponentialBackOff()
	delays.InitialInterval = u.policy.FirstDelay
	delays.Multiplier = u.policy.Multiplier

	logRetry := func(err error, next time.Duration) {
		u.logger.DebugContext(ctx, "retrying board", "board", board.String(), "error", err, "delay", next)
	}

	fetched, err := backoff.Retry(ctx, fetch,
		backoff.WithBackOff(delays),
		backoff.WithMaxTries(u.policy.Attempts),
		backoff.WithMaxElapsedTime(u.policy.MaxRetryTime),
		backoff.WithNotify(logRetry),
	)
	if retryErr := backoff.AsRetryError(err); retryErr != nil {
		return nil, retryErr.LastErr
	}

	return fetched, err
}

// retryDecision marks as permanent the errors that a next attempt cannot fix. A 429 or 5xx status and a network error
// can go away; a missing board, another status and a response that the source cannot read stay.
func retryDecision(err error) error {
	var statusErr *sources.StatusError

	var netErr net.Error

	switch {
	case err == nil:
		return nil
	case errors.As(err, &statusErr) && isTransient(statusErr.Status) && statusErr.RetryAfter > 0:
		return backoff.RetryAfter(statusErr.RetryAfter, err)
	case errors.As(err, &statusErr) && isTransient(statusErr.Status):
		return err
	case errors.As(err, &netErr) && !errors.Is(err, context.Canceled):
		return err
	default:
		return backoff.Permanent(err)
	}
}

func isTransient(status int) bool {
	return status == http.StatusTooManyRequests || status >= http.StatusInternalServerError
}
