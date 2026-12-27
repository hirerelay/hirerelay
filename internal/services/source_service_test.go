// SPDX-License-Identifier: AGPL-3.0-only

package services_test

import (
	"errors"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/hirerelay/hirerelay/internal/domain"
	"github.com/hirerelay/hirerelay/internal/services"
	"github.com/hirerelay/hirerelay/internal/testsupport"
	"github.com/hirerelay/hirerelay/sources"
)

func newSourceService(t *testing.T) (*services.SourceService, *testsupport.FakeSource) {
	t.Helper()

	source := testsupport.NewFakeSource()
	source.AddCareerPage("acme", "Acme", testsupport.FakePosting("7", "Go Developer"))

	return services.NewSourceService(source), source
}

func TestSourceService_CareerPage(t *testing.T) {
	t.Parallel()

	for _, address := range []string{
		"fake:acme",
		" FAKE:acme ",
		"https://careers.example.com/acme",
		"https://careers.example.com/acme/jobs/42",
		"careers.example.com/acme",
	} {
		t.Run("finds the career page of "+address, func(t *testing.T) {
			t.Parallel()

			sourceService, _ := newSourceService(t)

			careerPage, err := sourceService.CareerPage(t.Context(), address)
			if err != nil || careerPage.String() != "fake:acme" || careerPage.Company != "Acme" {
				t.Fatalf("CareerPage(%q) = %+v, %v; want fake:acme of Acme", address, careerPage, err)
			}
		})
	}

	t.Run("a career page without a company name gets its slug as the name", func(t *testing.T) {
		t.Parallel()

		sourceService, source := newSourceService(t)
		source.AddCareerPage("nameless", "")

		careerPage, err := sourceService.CareerPage(t.Context(), "fake:nameless")
		if err != nil || careerPage.Company != "nameless" {
			t.Fatalf("career page = %+v, err = %v", careerPage, err)
		}
	})

	t.Run("an address of an unknown source names the supported forms", func(t *testing.T) {
		t.Parallel()

		sourceService, _ := newSourceService(t)

		for _, address := range []string{"lever:acme", "https://acme.com/careers", "acme", ""} {
			_, err := sourceService.CareerPage(t.Context(), address)
			if !errors.Is(err, services.ErrUnknownCareerPage) {
				t.Errorf("%q: err = %v, want ErrUnknownCareerPage", address, err)
				continue
			}

			if !strings.Contains(err.Error(), "fake:<slug>") {
				t.Errorf("%q: the error does not show the form source:slug: %v", address, err)
			}
		}
	})

	t.Run("a career page that the source does not have gives the error of the source", func(t *testing.T) {
		t.Parallel()

		sourceService, _ := newSourceService(t)

		if _, err := sourceService.CareerPage(t.Context(), "fake:nobody"); !errors.Is(err, sources.ErrNotFound) {
			t.Fatalf("err = %v, want sources.ErrNotFound", err)
		}
	})
}

func TestSourceService_Postings(t *testing.T) {
	t.Parallel()

	acme := domain.NewCareerPage("fake", "acme", "Acme")

	t.Run("gives the postings as jobs of the career page", func(t *testing.T) {
		t.Parallel()

		sourceService, source := newSourceService(t)
		withCompany := testsupport.FakePosting("2", "Designer")
		withCompany.Company = "Acme Labs"
		source.AddCareerPage("acme", "Acme", testsupport.FakePosting("1", "Go Developer"), withCompany)

		fetched, err := sourceService.Postings(t.Context(), acme)
		if err != nil || len(fetched) != 2 {
			t.Fatalf("Postings = %+v, %v; want 2 jobs", fetched, err)
		}

		first, second := fetched[0].Job, fetched[1].Job
		isOfCareerPage := first.Source == "fake" && first.Company == "Acme" &&
			first.Workplace == domain.WorkplaceRemote &&
			second.Company == "Acme Labs" &&
			fetched[0].Payload == `{"id":1}`
		if !isOfCareerPage {
			t.Fatalf("fetched = %+v, want the jobs of career page fake:acme", fetched)
		}
	})

	t.Run("makes one attempt and gives the error of the source as it is", func(t *testing.T) {
		t.Parallel()

		sourceService, source := newSourceService(t)
		unavailable := &sources.StatusError{Status: http.StatusServiceUnavailable}
		source.FailFor("acme", unavailable, 1)

		var statusErr *sources.StatusError
		if _, err := sourceService.Postings(t.Context(), acme); !errors.As(err, &statusErr) {
			t.Fatalf("Postings: err = %v, want the status error of the source", err)
		}

		if calls := source.PostingCalls("acme"); calls != 1 {
			t.Fatalf("calls = %d, want 1", calls)
		}
	})

	t.Run("a career page of an unknown source gives an error that names the source", func(t *testing.T) {
		t.Parallel()

		sourceService, _ := newSourceService(t)
		workday := domain.CareerPage{Source: "workday", Slug: "acme"}

		if _, err := sourceService.Postings(
			t.Context(),
			workday,
		); err == nil ||
			!strings.Contains(err.Error(), "workday") {
			t.Fatalf("Postings: err = %v, want an error that names the source", err)
		}
	})
}

func TestSourceService_Posting(t *testing.T) {
	t.Parallel()

	postingURL := "https://careers.example.com/acme/jobs/7"

	t.Run("a posting without a company gets the company of the caller or else the slug", func(t *testing.T) {
		t.Parallel()

		sourceService, _ := newSourceService(t)

		named, found, err := sourceService.Posting(t.Context(), postingURL, " Acme GmbH ")
		if err != nil || !found || named.Job.Company != "Acme GmbH" || named.Job.Source != "fake" {
			t.Fatalf("Posting = %+v, %t, %v; want the job of Acme GmbH", named, found, err)
		}

		nameless, _, err := sourceService.Posting(t.Context(), postingURL, "")
		if err != nil || nameless.Job.Company != "acme" {
			t.Fatalf("Posting = %+v, %v; want the slug as the company", nameless, err)
		}
	})

	t.Run("a URL that no source reads gives false", func(t *testing.T) {
		t.Parallel()

		sourceService, _ := newSourceService(t)

		_, found, err := sourceService.Posting(t.Context(), "https://www.linkedin.com/jobs/view/4012345678", "")
		if err != nil || found {
			t.Fatalf("Posting: found = %t, err = %v; want false and no error", found, err)
		}
	})
}

func TestSourceService_Aggregators(t *testing.T) {
	t.Parallel()

	sourceService := services.NewSourceService(testsupport.NewFakeSource()).WithAggregators(
		testsupport.NewFakeAggregator("feed", 6*time.Hour),
		testsupport.NewFakeAggregator("search", time.Hour),
	)

	want := []domain.Aggregator{{Name: "feed", MinInterval: 6 * time.Hour}, {Name: "search", MinInterval: time.Hour}}
	if got := sourceService.Aggregators(); !slices.Equal(got, want) {
		t.Fatalf("aggregators = %+v, want %+v", got, want)
	}

	if got := services.NewSourceService().Aggregators(); len(got) != 0 {
		t.Errorf("a service without aggregators gives %+v", got)
	}
}

func TestSourceService_AggregatorPostings(t *testing.T) {
	t.Parallel()

	t.Run("gives the postings as jobs of the aggregator and passes the queries", func(t *testing.T) {
		t.Parallel()

		aggregator := testsupport.NewFakeAggregator(
			"feed", time.Hour, testsupport.FakeAggregatorPosting("a1", "Go Developer", "Initech"),
		)
		sourceService := services.NewSourceService().WithAggregators(aggregator)

		fetched, err := sourceService.AggregatorPostings(t.Context(), "feed", []string{"go developer"})
		if err != nil || len(fetched) != 1 {
			t.Fatalf("fetched = %+v, err = %v", fetched, err)
		}

		job := fetched[0].Job
		if job.Source != "feed" || job.ExternalID != "a1" || job.Company != "Initech" ||
			job.Workplace != domain.WorkplaceRemote || fetched[0].Payload != `{"id":"a1"}` {
			t.Errorf("job = %+v, payload = %s", job, fetched[0].Payload)
		}

		if reads := aggregator.Reads(); len(reads) != 1 || !slices.Equal(reads[0], []string{"go developer"}) {
			t.Errorf("reads = %q, want one read with the query", reads)
		}
	})

	t.Run("an error of the aggregator comes back as it is", func(t *testing.T) {
		t.Parallel()

		aggregator := testsupport.NewFakeAggregator("feed", time.Hour)
		aggregator.FailFor(&sources.StatusError{Status: http.StatusServiceUnavailable}, 1)

		_, err := services.NewSourceService().WithAggregators(aggregator).AggregatorPostings(t.Context(), "feed", nil)
		if statusErr, ok := errors.AsType[*sources.StatusError](err); !ok || statusErr.Status != 503 {
			t.Fatalf("err = %v, want the StatusError of the aggregator", err)
		}
	})

	t.Run("an unknown aggregator is an error", func(t *testing.T) {
		t.Parallel()

		_, err := services.NewSourceService().AggregatorPostings(t.Context(), "feed", nil)
		if err == nil || !strings.Contains(err.Error(), "aggregator feed") {
			t.Fatalf("err = %v, want an error that names the aggregator", err)
		}
	})
}
