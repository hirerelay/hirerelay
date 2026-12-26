// SPDX-License-Identifier: AGPL-3.0-only

package services

import (
	"context"
	"errors"
	"fmt"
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

type fetchRecorder interface {
	All(ctx context.Context) ([]domain.Board, error)
	MarkFetched(ctx context.Context, id int64) error
	MarkFailed(ctx context.Context, id int64, message string) error
}

type boardSyncer interface {
	SyncBoard(ctx context.Context, boardID int64, fetched []domain.FetchedJob) (domain.BoardSync, error)
}

type SearchService struct {
	boardRepository fetchRecorder
	jobRepository   boardSyncer
	policy          FetchPolicy
	logger          *slog.Logger
	sources         map[string]boardSource
}

// NewSearchService uses at least one worker and one attempt, whatever the policy says.
func NewSearchService(
	boardRepository fetchRecorder, jobRepository boardSyncer, policy FetchPolicy, logger *slog.Logger,
	boardSources ...boardSource,
) *SearchService {
	policy.Workers = max(policy.Workers, 1)
	policy.Attempts = max(policy.Attempts, 1)

	byName := make(map[string]boardSource, len(boardSources))
	for _, source := range boardSources {
		byName[source.Info().Name] = source
	}

	return &SearchService{
		boardRepository: boardRepository,
		jobRepository:   jobRepository,
		policy:          policy,
		logger:          logger,
		sources:         byName,
	}
}

// BoardResult tells what a search found on one board. If Err is not nil, the search saved nothing from the board.
type BoardResult struct {
	Board domain.Board
	Sync  domain.BoardSync
	Err   error
}

type SearchReport struct {
	Boards []BoardResult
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

// Run fetches every board on the watchlist and saves the postings as jobs. A board that fails does not stop the
// others, and it closes none of its jobs. Run returns an error only if it cannot read the watchlist or ctx ends.
func (s *SearchService) Run(ctx context.Context) (SearchReport, error) {
	boards, err := s.boardRepository.All(ctx)
	if err != nil {
		return SearchReport{}, err
	}

	results := make([]BoardResult, len(boards))
	slots := make(chan struct{}, s.policy.Workers)

	var workers sync.WaitGroup

	for i, board := range boards {
		search := func() {
			slots <- struct{}{}
			defer func() { <-slots }()

			results[i] = s.searchBoard(ctx, board)
		}

		workers.Go(search)
	}

	workers.Wait()

	return SearchReport{Boards: results}, ctx.Err()
}

func (s *SearchService) searchBoard(ctx context.Context, board domain.Board) BoardResult {
	sync, err := s.fetchBoard(ctx, board)
	if err != nil {
		if recordErr := s.boardRepository.MarkFailed(ctx, board.ID, err.Error()); recordErr != nil {
			err = errors.Join(err, recordErr)
		}

		return BoardResult{Board: board, Err: err}
	}

	return BoardResult{Board: board, Sync: sync, Err: s.boardRepository.MarkFetched(ctx, board.ID)}
}

func (s *SearchService) fetchBoard(ctx context.Context, board domain.Board) (domain.BoardSync, error) {
	source, ok := s.sources[board.Source]
	if !ok {
		return domain.BoardSync{}, fmt.Errorf("this version of hirerelay cannot read %s boards", board.Source)
	}

	postings, err := s.postings(ctx, source, board)
	if err != nil {
		return domain.BoardSync{}, err
	}

	fetched := make([]domain.FetchedJob, len(postings))
	for i, posting := range postings {
		fetched[i] = domain.FetchedJob{Job: jobFrom(posting).WithBoard(board), Payload: string(posting.Payload)}
	}

	return s.jobRepository.SyncBoard(ctx, board.ID, fetched)
}

func (s *SearchService) postings(
	ctx context.Context, source boardSource, board domain.Board,
) ([]sources.Posting, error) {
	fetch := func() ([]sources.Posting, error) {
		postings, err := source.Postings(ctx, board.Slug)
		return postings, retryDecision(err)
	}

	delays := backoff.NewExponentialBackOff()
	delays.InitialInterval = s.policy.FirstDelay
	delays.Multiplier = s.policy.Multiplier

	logRetry := func(err error, next time.Duration) {
		s.logger.DebugContext(ctx, "retrying board", "board", board.String(), "error", err, "delay", next)
	}

	postings, err := backoff.Retry(ctx, fetch,
		backoff.WithBackOff(delays),
		backoff.WithMaxTries(s.policy.Attempts),
		backoff.WithMaxElapsedTime(s.policy.MaxRetryTime),
		backoff.WithNotify(logRetry),
	)
	if retryErr := backoff.AsRetryError(err); retryErr != nil {
		return nil, retryErr.LastErr
	}

	return postings, err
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

func jobFrom(posting sources.Posting) domain.Job {
	return domain.Job{
		ExternalID:  posting.ExternalID,
		URL:         posting.URL,
		Title:       posting.Title,
		Company:     posting.Company,
		Location:    posting.Location,
		Workplace:   workplaceFrom(posting.Workplace),
		Description: posting.Description,
		PostedAt:    posting.PostedAt,
	}
}

func workplaceFrom(workplace sources.Workplace) domain.Workplace {
	switch workplace {
	case sources.WorkplaceRemote:
		return domain.WorkplaceRemote
	case sources.WorkplaceHybrid:
		return domain.WorkplaceHybrid
	case sources.WorkplaceOnsite:
		return domain.WorkplaceOnsite
	case sources.WorkplaceUnknown:
		return domain.WorkplaceUnknown
	}

	return domain.WorkplaceUnknown
}
