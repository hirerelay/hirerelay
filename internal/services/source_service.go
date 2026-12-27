// SPDX-License-Identifier: AGPL-3.0-only

package services

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"

	"github.com/hirerelay/hirerelay/internal/domain"
	"github.com/hirerelay/hirerelay/sources"
)

var ErrUnknownCareerPage = errors.New("unknown career page")

// SourceService is the only part of hirerelay that reads the job sources. It gives career pages and postings in the
// format of hirerelay, but it does not save them. Each call makes one attempt, and an error of a source comes back as
// it is, such as sources.StatusError, so that the caller can decide about retries.
type SourceService struct {
	registry sourceRegistry
}

func NewSourceService(jobSources ...jobSource) *SourceService {
	return &SourceService{registry: jobSources}
}

// CareerPage finds the career page of the address and asks its source if the page exists. The address is the URL of
// the career page or of a job on it, or "source:slug", such as "greenhouse:acme". The career page is not saved.
func (s *SourceService) CareerPage(ctx context.Context, address string) (domain.CareerPage, error) {
	source, slug, err := s.parseAddress(address)
	if err != nil {
		return domain.CareerPage{}, err
	}

	found, err := source.CareerPage(ctx, slug)
	if err != nil {
		return domain.CareerPage{}, err
	}

	return domain.NewCareerPage(source.Info().Name, slug, found.Company), nil
}

// Postings reads the postings of the career page and gives them as jobs of the career page.
func (s *SourceService) Postings(ctx context.Context, careerPage domain.CareerPage) ([]domain.FetchedJob, error) {
	source, ok := s.registry.named(careerPage.Source)
	if !ok {
		return nil, fmt.Errorf("this version of hirerelay cannot read %s career pages", careerPage.Source)
	}

	postings, err := source.Postings(ctx, careerPage.Slug)
	if err != nil {
		return nil, err
	}

	fetched := make([]domain.FetchedJob, len(postings))
	for i, posting := range postings {
		job := jobFrom(posting).WithCareerPage(careerPage)
		fetched[i] = domain.FetchedJob{Job: job, Payload: string(posting.Payload)}
	}

	return fetched, nil
}

// Posting reads the posting at the URL and gives it as a job. It returns false if no source reads the URL. If the
// source gives no company, the job gets the company that the caller gives or else the slug of the career page.
func (s *SourceService) Posting(ctx context.Context, address, company string) (domain.FetchedJob, bool, error) {
	u, err := domain.CanonicalURL(address)
	if err != nil {
		return domain.FetchedJob{}, false, err
	}

	source, slug, id, ok := s.registry.forPostingURL(u)
	if !ok {
		return domain.FetchedJob{}, false, nil
	}

	posting, err := source.Posting(ctx, slug, id)
	if err != nil {
		return domain.FetchedJob{}, false, err
	}

	job := jobFrom(posting)
	job.Source = source.Info().Name
	job.Company = cmp.Or(job.Company, strings.TrimSpace(company), slug)

	return domain.FetchedJob{Job: job, Payload: string(posting.Payload)}, true, nil
}

func (s *SourceService) parseAddress(address string) (jobSource, string, error) {
	address = strings.TrimSpace(address)

	if name, slug, ok := strings.Cut(address, ":"); ok && !strings.HasPrefix(slug, "//") {
		if source, ok := s.registry.named(strings.ToLower(name)); ok {
			return source, slug, nil
		}

		return nil, "", unknownCareerPageError(address, s.registry.names())
	}

	if !strings.Contains(address, "://") {
		address = "https://" + address
	}

	u, err := url.Parse(address)
	if err != nil {
		return nil, "", unknownCareerPageError(address, s.registry.names())
	}

	if source, slug, ok := s.registry.forCareerPageURL(u); ok {
		return source, slug, nil
	}

	return nil, "", unknownCareerPageError(address, s.registry.names())
}

func unknownCareerPageError(address string, sourceNames []string) error {
	forms := make([]string, len(sourceNames))
	for i, name := range sourceNames {
		forms[i] = name + ":<slug>"
	}

	return fmt.Errorf("%w %q; give the URL of a supported career page or one of: %s",
		ErrUnknownCareerPage, address, strings.Join(forms, ", "))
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
