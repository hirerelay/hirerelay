// SPDX-License-Identifier: AGPL-3.0-only

package domain_test

import (
	"testing"

	"github.com/hirerelay/hirerelay/internal/domain"
)

func TestJob_WithCareerPage(t *testing.T) {
	t.Parallel()

	careerPage := domain.CareerPage{Source: "greenhouse", Slug: "acme", Company: "Acme"}

	t.Run("a job without a company gets the source and the company of the career page", func(t *testing.T) {
		t.Parallel()

		job := domain.Job{ExternalID: "1", Title: "Go developer"}.WithCareerPage(careerPage)
		if job.Source != "greenhouse" || job.Company != "Acme" || job.Title != "Go developer" {
			t.Fatalf("job = %+v", job)
		}
	})

	t.Run("a job with its own company keeps it", func(t *testing.T) {
		t.Parallel()

		job := domain.Job{ExternalID: "1", Company: "Acme Labs"}.WithCareerPage(careerPage)
		if job.Company != "Acme Labs" {
			t.Fatalf("company = %q, want Acme Labs", job.Company)
		}
	})
}

func TestCareerPage_String(t *testing.T) {
	t.Parallel()

	if got := (domain.CareerPage{Source: "greenhouse", Slug: "acme"}).String(); got != "greenhouse:acme" {
		t.Fatalf("String() = %q", got)
	}
}

func TestNewCareerPage(t *testing.T) {
	t.Parallel()

	t.Run("keeps the company name of the source", func(t *testing.T) {
		t.Parallel()

		careerPage := domain.NewCareerPage("greenhouse", "acme", "Acme")
		if careerPage != (domain.CareerPage{Source: "greenhouse", Slug: "acme", Company: "Acme"}) {
			t.Fatalf("career page = %+v", careerPage)
		}
	})

	t.Run("a career page without a company name is named after its slug", func(t *testing.T) {
		t.Parallel()

		if careerPage := domain.NewCareerPage("greenhouse", "acme", ""); careerPage.Company != "acme" {
			t.Fatalf("company = %q, want acme", careerPage.Company)
		}
	})
}
