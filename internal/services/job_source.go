// SPDX-License-Identifier: AGPL-3.0-only

package services

import (
	"context"
	"net/url"

	"github.com/hirerelay/hirerelay/internal/domain"
	"github.com/hirerelay/hirerelay/sources"
)

// jobSource is a career page system that hirerelay reads, such as Greenhouse: the career pages of the companies and
// their postings.
type jobSource interface {
	Info() sources.Info
	SlugFromURL(u *url.URL) (string, bool)
	PostingIDFromURL(u *url.URL) (slug, id string, ok bool)
	CareerPage(ctx context.Context, slug string) (sources.CareerPage, error)
	Postings(ctx context.Context, slug string) ([]sources.Posting, error)
	Posting(ctx context.Context, slug, id string) (sources.Posting, error)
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
