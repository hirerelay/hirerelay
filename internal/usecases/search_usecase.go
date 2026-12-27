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

// FetchPolicy tells how a search reads the career pages. Workers is the number of career pages that the search reads at
// the same time. Attempts counts the first attempt too. The pause before the second attempt is about FirstDelay, and
// each next pause is Multiplier times longer, with a random change of up to 50% so that the workers do not retry
// together. MaxRetryTime limits all retries of one career page.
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
	sourceService      sourceService
	jobService         jobService
	savedSearchService savedSearchService
	policy             FetchPolicy
	logger             *slog.Logger
}

// NewSearchUseCase uses at least one worker and one attempt, whatever the policy says.
func NewSearchUseCase(
	watchlistService watchlistService,
	sourceService sourceService,
	jobService jobService,
	savedSearchService savedSearchService,
	policy FetchPolicy,
	logger *slog.Logger,
) *SearchUseCase {
	policy.Workers = max(policy.Workers, 1)
	policy.Attempts = max(policy.Attempts, 1)

	return &SearchUseCase{
		watchlistService:   watchlistService,
		sourceService:      sourceService,
		jobService:         jobService,
		savedSearchService: savedSearchService,
		policy:             policy,
		logger:             logger,
	}
}

// CareerPageResult tells what a search found on one career page. If Err is not nil, the search saved nothing from the
// career page.
type CareerPageResult struct {
	CareerPage domain.CareerPage
	Sync       domain.CareerPageSync
	Err        error
}

// SearchReport tells what a search found on each career page, and how many new jobs each saved search has after it.
type SearchReport struct {
	CareerPages []CareerPageResult
	Searches    []domain.SearchSummary
}

func (r SearchReport) Total() domain.CareerPageSync {
	var total domain.CareerPageSync

	for _, result := range r.CareerPages {
		total.Found += result.Sync.Found
		total.New += result.Sync.New
		total.Closed += result.Sync.Closed
	}

	return total
}

func (r SearchReport) Failed() int {
	failed := 0

	for _, result := range r.CareerPages {
		if result.Err != nil {
			failed++
		}
	}

	return failed
}

// Run fetches every career page on the watchlist and saves the postings as jobs, then counts the new jobs of each saved
// search. A career page that fails does not stop the others, and it closes none of its jobs. Run returns an error only
// if it cannot read the watchlist or the saved searches, or if ctx ends.
func (u *SearchUseCase) Run(ctx context.Context) (SearchReport, error) {
	careerPages, err := u.watchlistService.CareerPages(ctx)
	if err != nil {
		return SearchReport{}, err
	}

	results := make([]CareerPageResult, len(careerPages))
	slots := make(chan struct{}, u.policy.Workers)

	var workers sync.WaitGroup

	for i, careerPage := range careerPages {
		search := func() {
			slots <- struct{}{}
			defer func() { <-slots }()

			results[i] = u.searchCareerPage(ctx, careerPage)
		}

		workers.Go(search)
	}

	workers.Wait()

	if err := ctx.Err(); err != nil {
		return SearchReport{CareerPages: results}, err
	}

	searches, err := u.savedSearchService.All(ctx)
	if err != nil {
		return SearchReport{CareerPages: results}, err
	}

	summaries, err := u.jobService.SearchSummaries(ctx, searches)
	if err != nil {
		return SearchReport{CareerPages: results}, err
	}

	return SearchReport{CareerPages: results, Searches: summaries}, nil
}

func (u *SearchUseCase) searchCareerPage(ctx context.Context, careerPage domain.CareerPage) CareerPageResult {
	sync, err := u.syncCareerPage(ctx, careerPage)
	if err != nil {
		if recordErr := u.watchlistService.MarkFailed(ctx, careerPage.ID, err.Error()); recordErr != nil {
			err = errors.Join(err, recordErr)
		}

		return CareerPageResult{CareerPage: careerPage, Err: err}
	}

	return CareerPageResult{CareerPage: careerPage, Sync: sync, Err: u.watchlistService.MarkFetched(ctx, careerPage.ID)}
}

// syncCareerPage fetches the postings of the career page and saves them as its jobs.
func (u *SearchUseCase) syncCareerPage(
	ctx context.Context,
	careerPage domain.CareerPage,
) (domain.CareerPageSync, error) {
	fetched, err := u.fetchWithRetry(ctx, careerPage)
	if err != nil {
		return domain.CareerPageSync{}, err
	}

	return u.jobService.SyncCareerPage(ctx, careerPage.ID, fetched)
}

func (u *SearchUseCase) fetchWithRetry(ctx context.Context, careerPage domain.CareerPage) ([]domain.FetchedJob, error) {
	fetch := func() ([]domain.FetchedJob, error) {
		fetched, err := u.sourceService.Postings(ctx, careerPage)
		return fetched, retryDecision(err)
	}

	delays := backoff.NewExponentialBackOff()
	delays.InitialInterval = u.policy.FirstDelay
	delays.Multiplier = u.policy.Multiplier

	logRetry := func(err error, next time.Duration) {
		u.logger.DebugContext(
			ctx,
			"retrying career page",
			"career_page",
			careerPage.String(),
			"error",
			err,
			"delay",
			next,
		)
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
// can go away; a missing career page, another status and a response that the source cannot read stay.
func retryDecision(err error) error {
	if err == nil {
		return nil
	}

	if statusErr, ok := errors.AsType[*sources.StatusError](err); ok {
		switch {
		case isTransient(statusErr.Status) && statusErr.RetryAfter > 0:
			return backoff.RetryAfter(statusErr.RetryAfter, err)
		case isTransient(statusErr.Status):
			return err
		default:
			return backoff.Permanent(err)
		}
	}

	if _, ok := errors.AsType[net.Error](err); ok && !errors.Is(err, context.Canceled) {
		return err
	}

	return backoff.Permanent(err)
}

func isTransient(status int) bool {
	return status == http.StatusTooManyRequests || status >= http.StatusInternalServerError
}
