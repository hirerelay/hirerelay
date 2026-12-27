// SPDX-License-Identifier: AGPL-3.0-only

package services

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"

	"github.com/hirerelay/hirerelay/internal/domain"
)

var ErrUnknownBoard = errors.New("unknown board")

type boardRepository interface {
	Add(ctx context.Context, board domain.Board) (domain.Board, error)
	All(ctx context.Context) ([]domain.Board, error)
	DeleteByID(ctx context.Context, id int64) error
	MarkFetched(ctx context.Context, id int64) error
	MarkFailed(ctx context.Context, id int64, message string) error
}

type WatchlistService struct {
	repository boardRepository
	sources    []jobSource
}

func NewWatchlistService(repository boardRepository, jobSources ...jobSource) *WatchlistService {
	return &WatchlistService{repository: repository, sources: jobSources}
}

// Add puts the board of a company on the watchlist. The address is the URL of the board or of a job on it, or
// "source:slug", such as "greenhouse:acme". Add asks the source for the board first, so that a wrong address fails
// now and not in the next search.
func (s *WatchlistService) Add(ctx context.Context, address string) (domain.Board, error) {
	source, slug, err := s.parseAddress(address)
	if err != nil {
		return domain.Board{}, err
	}

	found, err := source.Board(ctx, slug)
	if err != nil {
		return domain.Board{}, err
	}

	return s.repository.Add(ctx, domain.NewBoard(source.Info().Name, slug, found.Company))
}

// Remove takes a board off the watchlist. The saved jobs of the board stay.
func (s *WatchlistService) Remove(ctx context.Context, id int64) error {
	return s.repository.DeleteByID(ctx, id)
}

func (s *WatchlistService) Boards(ctx context.Context) ([]domain.Board, error) {
	return s.repository.All(ctx)
}

// Fetch reads the postings of the board from its source in one attempt and gives them as jobs of the board. The
// caller decides about retries: an error of the source comes back as it is, such as sources.StatusError.
func (s *WatchlistService) Fetch(ctx context.Context, board domain.Board) ([]domain.FetchedJob, error) {
	source, ok := s.sourceNamed(board.Source)
	if !ok {
		return nil, fmt.Errorf("this version of hirerelay cannot read %s boards", board.Source)
	}

	postings, err := source.Postings(ctx, board.Slug)
	if err != nil {
		return nil, err
	}

	fetched := make([]domain.FetchedJob, len(postings))
	for i, posting := range postings {
		fetched[i] = domain.FetchedJob{Job: jobFrom(posting).WithBoard(board), Payload: string(posting.Payload)}
	}

	return fetched, nil
}

// MarkFetched records that a search read the board without an error.
func (s *WatchlistService) MarkFetched(ctx context.Context, id int64) error {
	return s.repository.MarkFetched(ctx, id)
}

// MarkFailed records the error of the last search of the board.
func (s *WatchlistService) MarkFailed(ctx context.Context, id int64, message string) error {
	return s.repository.MarkFailed(ctx, id, message)
}

func (s *WatchlistService) parseAddress(address string) (jobSource, string, error) {
	address = strings.TrimSpace(address)

	if name, slug, ok := strings.Cut(address, ":"); ok && !strings.HasPrefix(slug, "//") {
		if source, ok := s.sourceNamed(strings.ToLower(name)); ok {
			return source, slug, nil
		}

		return nil, "", s.unknownBoardError(address)
	}

	if !strings.Contains(address, "://") {
		address = "https://" + address
	}

	u, err := url.Parse(address)
	if err != nil {
		return nil, "", s.unknownBoardError(address)
	}

	for _, source := range s.sources {
		if slug, ok := source.SlugFromURL(u); ok {
			return source, slug, nil
		}
	}

	return nil, "", s.unknownBoardError(address)
}

func (s *WatchlistService) sourceNamed(name string) (jobSource, bool) {
	for _, source := range s.sources {
		if source.Info().Name == name {
			return source, true
		}
	}

	return nil, false
}

func (s *WatchlistService) unknownBoardError(address string) error {
	forms := make([]string, len(s.sources))
	for i, source := range s.sources {
		forms[i] = source.Info().Name + ":<slug>"
	}

	return fmt.Errorf("%w %q; give the URL of a supported job board or one of: %s",
		ErrUnknownBoard, address, strings.Join(forms, ", "))
}
