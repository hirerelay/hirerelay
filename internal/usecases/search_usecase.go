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

// FetchPolicy tells how a search reads the career pages and the aggregators. Workers is the number of career pages and
// aggregators that the search reads at the same time. Attempts counts the first attempt too. The pause before the
// second attempt is about FirstDelay, and each next pause is Multiplier times longer, with a random change of up to 50%
// so that the workers do not retry together. MaxRetryTime limits all retries of one career page or aggregator.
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
	aggregatorService  aggregatorService
	sourceService      sourceService
	jobService         jobService
	savedSearchService savedSearchService
	policy             FetchPolicy
	logger             *slog.Logger
}

// NewSearchUseCase uses at least one worker and one attempt, whatever the policy says.
func NewSearchUseCase(
	watchlistService watchlistService,
	aggregatorService aggregatorService,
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
		aggregatorService:  aggregatorService,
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

// AggregatorSkip tells why a search did not read an aggregator.
type AggregatorSkip string

const (
	NotSkipped        AggregatorSkip = ""
	SkipNoSavedSearch AggregatorSkip = "no_saved_search"
	SkipRecentFetch   AggregatorSkip = "recent_fetch"
)

// AggregatorResult tells what a search found on one aggregator. Found counts the postings that the aggregator gave,
// Kept the postings that meet a saved search, and New the kept postings that hirerelay did not have before. Skip tells
// why the search did not read the aggregator; for SkipRecentFetch, FetchedAt is the time of the last read. If Err is
// not nil, the search saved nothing from the aggregator.
type AggregatorResult struct {
	Aggregator domain.Aggregator
	Found      int
	Kept       int
	New        int
	Skip       AggregatorSkip
	FetchedAt  time.Time
	Err        error
}

// SearchReport tells what a search found on each career page and on each aggregator, and how many new jobs each saved
// search has after it.
type SearchReport struct {
	CareerPages []CareerPageResult
	Aggregators []AggregatorResult
	Searches    []domain.SearchSummary
}

// Total counts the jobs that the search saved: all jobs of the career pages, and the jobs of the aggregators that meet
// a saved search.
func (r SearchReport) Total() domain.CareerPageSync {
	var total domain.CareerPageSync

	for _, result := range r.CareerPages {
		total.Found += result.Sync.Found
		total.New += result.Sync.New
		total.Closed += result.Sync.Closed
	}

	for _, result := range r.Aggregators {
		total.Found += result.Kept
		total.New += result.New
	}

	return total
}

// Failed counts the career pages and the aggregators that the search could not read.
func (r SearchReport) Failed() int {
	failed := 0

	for _, result := range r.CareerPages {
		if result.Err != nil {
			failed++
		}
	}

	for _, result := range r.Aggregators {
		if result.Err != nil {
			failed++
		}
	}

	return failed
}

// Run fetches every career page on the watchlist and saves the postings as jobs. It also reads each aggregator that
// was not read within its minimum interval and saves the postings that meet a saved search; without saved searches, it
// reads no aggregator. Then Run counts the new jobs of each saved search. A career page or an aggregator that fails
// does not stop the others, and a career page that fails closes none of its jobs. Run returns an error only if it
// cannot read the watchlist or the saved searches, or if ctx ends.
func (u *SearchUseCase) Run(ctx context.Context) (SearchReport, error) {
	careerPages, err := u.watchlistService.CareerPages(ctx)
	if err != nil {
		return SearchReport{}, err
	}

	searches, err := u.savedSearchService.All(ctx)
	if err != nil {
		return SearchReport{}, err
	}

	aggregators := u.sourceService.Aggregators()
	report := SearchReport{
		CareerPages: make([]CareerPageResult, len(careerPages)),
		Aggregators: make([]AggregatorResult, len(aggregators)),
	}
	slots := make(chan struct{}, u.policy.Workers)

	var workers sync.WaitGroup

	for i, careerPage := range careerPages {
		search := func() {
			slots <- struct{}{}
			defer func() { <-slots }()

			report.CareerPages[i] = u.searchCareerPage(ctx, careerPage)
		}

		workers.Go(search)
	}

	for i, aggregator := range aggregators {
		search := func() {
			slots <- struct{}{}
			defer func() { <-slots }()

			report.Aggregators[i] = u.searchAggregator(ctx, aggregator, searches)
		}

		workers.Go(search)
	}

	workers.Wait()

	if err := ctx.Err(); err != nil {
		return report, err
	}

	report.Searches, err = u.jobService.SearchSummaries(ctx, searches)

	return report, err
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
	fetch := func() ([]domain.FetchedJob, error) {
		return u.sourceService.Postings(ctx, careerPage)
	}

	fetched, err := u.fetchWithRetry(ctx, careerPage.String(), fetch)
	if err != nil {
		return domain.CareerPageSync{}, err
	}

	return u.jobService.SyncCareerPage(ctx, careerPage.ID, fetched)
}

func (u *SearchUseCase) searchAggregator(
	ctx context.Context,
	aggregator domain.Aggregator,
	searches []domain.SavedSearch,
) AggregatorResult {
	if len(searches) == 0 {
		return AggregatorResult{Aggregator: aggregator, Skip: SkipNoSavedSearch}
	}

	last, err := u.aggregatorService.LastFetch(ctx, aggregator)
	if err != nil {
		return AggregatorResult{Aggregator: aggregator, Err: err}
	}

	if last.Recent {
		return AggregatorResult{Aggregator: aggregator, Skip: SkipRecentFetch, FetchedAt: last.FetchedAt}
	}

	result, err := u.readAggregator(ctx, aggregator, searches)
	if err != nil {
		return AggregatorResult{Aggregator: aggregator, Err: err}
	}

	result.Err = u.aggregatorService.MarkFetched(ctx, aggregator)

	return result
}

// readAggregator fetches the postings that the aggregator gives for the queries of the saved searches, and saves the
// postings that meet one of the searches.
func (u *SearchUseCase) readAggregator(
	ctx context.Context,
	aggregator domain.Aggregator,
	searches []domain.SavedSearch,
) (AggregatorResult, error) {
	queries := domain.SearchQueries(searches)
	fetch := func() ([]domain.FetchedJob, error) {
		return u.sourceService.AggregatorPostings(ctx, aggregator.Name, queries)
	}

	fetched, err := u.fetchWithRetry(ctx, aggregator.Name, fetch)
	if err != nil {
		return AggregatorResult{}, err
	}

	kept := domain.MatchingAny(searches, fetched)

	newJobs, err := u.jobService.SaveFound(ctx, kept)
	if err != nil {
		return AggregatorResult{}, err
	}

	return AggregatorResult{Aggregator: aggregator, Found: len(fetched), Kept: len(kept), New: newJobs}, nil
}

// fetchWithRetry calls fetch again after the errors that can go away, as FetchPolicy tells. It logs each retry and the
// result, and the target names what fetch reads in the log.
func (u *SearchUseCase) fetchWithRetry(
	ctx context.Context,
	target string,
	fetch func() ([]domain.FetchedJob, error),
) ([]domain.FetchedJob, error) {
	attempts := 0
	attempt := func() ([]domain.FetchedJob, error) {
		attempts++
		fetched, err := fetch()

		return fetched, retryDecision(err)
	}

	delays := backoff.NewExponentialBackOff()
	delays.InitialInterval = u.policy.FirstDelay
	delays.Multiplier = u.policy.Multiplier

	logRetry := func(err error, next time.Duration) {
		u.logger.InfoContext(ctx, "retrying a fetch", "target", target, "error", err, "delay_ms", next.Milliseconds())
	}

	started := time.Now()

	fetched, err := backoff.Retry(ctx, attempt,
		backoff.WithBackOff(delays),
		backoff.WithMaxTries(u.policy.Attempts),
		backoff.WithMaxElapsedTime(u.policy.MaxRetryTime),
		backoff.WithNotify(logRetry),
	)
	if retryErr := backoff.AsRetryError(err); retryErr != nil {
		fetched, err = nil, retryErr.LastErr
	}

	u.logger.InfoContext(ctx, "fetch", fetchAttrs(target, attempts, time.Since(started), len(fetched), err)...)

	return fetched, err
}

func fetchAttrs(target string, attempts int, duration time.Duration, jobs int, err error) []any {
	attrs := []any{"target", target, "attempts", attempts, "duration_ms", duration.Milliseconds()}
	if err != nil {
		return append(attrs, "error", err)
	}

	return append(attrs, "jobs", jobs)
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
