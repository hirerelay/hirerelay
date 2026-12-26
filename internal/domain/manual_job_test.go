// SPDX-License-Identifier: AGPL-3.0-only

package domain_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/hirerelay/hirerelay/internal/domain"
)

func TestCanonicalURL(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		address string
		want    string
	}{
		{"a LinkedIn job loses its tracking parameters", "https://www.linkedin.com/jobs/view/4012345678/?refId=abc" +
			"&trackingId=xyz%3D%3D&trk=public_jobs", "https://www.linkedin.com/jobs/view/4012345678"},
		{"a LinkedIn job with a title in the path", "https://de.linkedin.com/jobs/view/senior-go-developer-at-acme-" +
			"4012345678", "https://www.linkedin.com/jobs/view/4012345678"},
		{"a LinkedIn search page with the open job", "https://www.linkedin.com/jobs/collections/recommended/" +
			"?currentJobId=4012345678&origin=JOBS_HOME", "https://www.linkedin.com/jobs/view/4012345678"},
		{"utm parameters, a fragment and the slash at the end go", "https://Careers.Acme.com/jobs/42/?utm_source=x" +
			"&lang=en#apply", "https://careers.acme.com/jobs/42?lang=en"},
		{"other parameters stay in a fixed order", "https://boards.greenhouse.io/embed/job_app?token=4001&for=acme",
			"https://boards.greenhouse.io/embed/job_app?for=acme&token=4001"},
		{"a URL without a scheme gets https", "jobs.lever.co/acme/5a1c", "https://jobs.lever.co/acme/5a1c"},
		{"a Telegram post stays as it is", "https://t.me/remote_jobs_eu/1234", "https://t.me/remote_jobs_eu/1234"},
	}

	for _, tt := range tests {
		got, err := domain.CanonicalURL(tt.address)
		if err != nil || got.String() != tt.want {
			t.Errorf("%s: CanonicalURL(%q) = %v, %v; want %q", tt.name, tt.address, got, err, tt.want)
		}
	}

	refused := []string{
		"", "ftp://example.com/job", "javascript:alert(1)", "https://", "mailto:jobs@acme.com",
		"https://linkedin.com@evil.example/jobs/view/4012345678",
	}
	for _, address := range refused {
		if _, err := domain.CanonicalURL(address); !errors.Is(err, domain.ErrInvalidURL) {
			t.Errorf("CanonicalURL(%q): err = %v, want ErrInvalidURL", address, err)
		}
	}
}

func TestManualJob_Job(t *testing.T) {
	t.Parallel()

	t.Run("a job with a URL has the canonical URL as its external ID", func(t *testing.T) {
		t.Parallel()

		job, err := domain.ManualJob{
			URL:   "https://www.linkedin.com/jobs/view/4012345678/?trk=x",
			Title: " Go Developer ", Company: " Acme ", Description: " Build Go services. ",
		}.Job()
		if err != nil {
			t.Fatalf("job: %v", err)
		}

		want := domain.Job{
			Source: domain.ManualSource, ExternalID: "https://www.linkedin.com/jobs/view/4012345678",
			URL: "https://www.linkedin.com/jobs/view/4012345678", Title: "Go Developer", Company: "Acme",
			Workplace: domain.WorkplaceUnknown, Description: "Build Go services.",
		}
		if job != want {
			t.Fatalf("job = %+v\nwant  %+v", job, want)
		}
	})

	t.Run("the same text with other spaces gives the same external ID", func(t *testing.T) {
		t.Parallel()

		first, err := domain.ManualJob{Title: "Go Developer", Description: "We hire.\n\nApply   now."}.Job()
		if err != nil {
			t.Fatalf("first: %v", err)
		}

		second, err := domain.ManualJob{Title: "Go dev", Description: "We hire. Apply now.\n"}.Job()
		if err != nil {
			t.Fatalf("second: %v", err)
		}

		if first.ExternalID != second.ExternalID || !strings.HasPrefix(first.ExternalID, "text:") || first.URL != "" {
			t.Fatalf("external IDs = %q and %q, URL %q", first.ExternalID, second.ExternalID, first.URL)
		}
	})

	t.Run("a job needs a title and a URL or a text", func(t *testing.T) {
		t.Parallel()

		tests := []struct {
			job  domain.ManualJob
			want error
		}{
			{domain.ManualJob{URL: "https://t.me/jobs/1"}, domain.ErrNoJobTitle},
			{domain.ManualJob{Title: "Go Developer", Description: "  "}, domain.ErrNoJobText},
			{domain.ManualJob{Title: "Go Developer", URL: "ftp://example.com"}, domain.ErrInvalidURL},
		}

		for _, tt := range tests {
			if _, err := tt.job.Job(); !errors.Is(err, tt.want) {
				t.Errorf("%+v: err = %v, want %v", tt.job, err, tt.want)
			}
		}
	})
}
