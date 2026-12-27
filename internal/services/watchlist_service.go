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

var ErrUnknownCareerPage = errors.New("unknown career page")

type careerPageRepository interface {
	Add(ctx context.Context, careerPage domain.CareerPage) (domain.CareerPage, error)
	All(ctx context.Context) ([]domain.CareerPage, error)
	DeleteByID(ctx context.Context, id int64) error
	MarkFetched(ctx context.Context, id int64) error
	MarkFailed(ctx context.Context, id int64, message string) error
}

type WatchlistService struct {
	repository careerPageRepository
	sources    []jobSource
}

func NewWatchlistService(repository careerPageRepository, jobSources ...jobSource) *WatchlistService {
	return &WatchlistService{repository: repository, sources: jobSources}
}

// Add puts the career page of a company on the watchlist. The address is the URL of the career page or of a job on it,
// or "source:slug", such as "greenhouse:acme". Add asks the source for the career page first, so that a wrong address
// fails now and not in the next search.
func (s *WatchlistService) Add(ctx context.Context, address string) (domain.CareerPage, error) {
	source, slug, err := s.parseAddress(address)
	if err != nil {
		return domain.CareerPage{}, err
	}

	found, err := source.CareerPage(ctx, slug)
	if err != nil {
		return domain.CareerPage{}, err
	}

	return s.repository.Add(ctx, domain.NewCareerPage(source.Info().Name, slug, found.Company))
}

// Remove takes a career page off the watchlist. The saved jobs of the career page stay.
func (s *WatchlistService) Remove(ctx context.Context, id int64) error {
	return s.repository.DeleteByID(ctx, id)
}

func (s *WatchlistService) CareerPages(ctx context.Context) ([]domain.CareerPage, error) {
	return s.repository.All(ctx)
}

// Fetch reads the postings of the career page from its source in one attempt and gives them as jobs of the career page.
// The caller decides about retries: an error of the source comes back as it is, such as sources.StatusError.
func (s *WatchlistService) Fetch(ctx context.Context, careerPage domain.CareerPage) ([]domain.FetchedJob, error) {
	source, ok := s.sourceNamed(careerPage.Source)
	if !ok {
		return nil, fmt.Errorf("this version of hirerelay cannot read %s career pages", careerPage.Source)
	}

	postings, err := source.Postings(ctx, careerPage.Slug)
	if err != nil {
		return nil, err
	}

	fetched := make([]domain.FetchedJob, len(postings))
	for i, posting := range postings {
		fetched[i] = domain.FetchedJob{
			Job:     jobFrom(posting).WithCareerPage(careerPage),
			Payload: string(posting.Payload),
		}
	}

	return fetched, nil
}

// MarkFetched records that a search read the career page without an error.
func (s *WatchlistService) MarkFetched(ctx context.Context, id int64) error {
	return s.repository.MarkFetched(ctx, id)
}

// MarkFailed records the error of the last search of the career page.
func (s *WatchlistService) MarkFailed(ctx context.Context, id int64, message string) error {
	return s.repository.MarkFailed(ctx, id, message)
}

func (s *WatchlistService) parseAddress(address string) (jobSource, string, error) {
	address = strings.TrimSpace(address)

	if name, slug, ok := strings.Cut(address, ":"); ok && !strings.HasPrefix(slug, "//") {
		if source, ok := s.sourceNamed(strings.ToLower(name)); ok {
			return source, slug, nil
		}

		return nil, "", s.unknownCareerPageError(address)
	}

	if !strings.Contains(address, "://") {
		address = "https://" + address
	}

	u, err := url.Parse(address)
	if err != nil {
		return nil, "", s.unknownCareerPageError(address)
	}

	for _, source := range s.sources {
		if slug, ok := source.SlugFromURL(u); ok {
			return source, slug, nil
		}
	}

	return nil, "", s.unknownCareerPageError(address)
}

func (s *WatchlistService) sourceNamed(name string) (jobSource, bool) {
	for _, source := range s.sources {
		if source.Info().Name == name {
			return source, true
		}
	}

	return nil, false
}

func (s *WatchlistService) unknownCareerPageError(address string) error {
	forms := make([]string, len(s.sources))
	for i, source := range s.sources {
		forms[i] = source.Info().Name + ":<slug>"
	}

	return fmt.Errorf("%w %q; give the URL of a supported career page or one of: %s",
		ErrUnknownCareerPage, address, strings.Join(forms, ", "))
}
