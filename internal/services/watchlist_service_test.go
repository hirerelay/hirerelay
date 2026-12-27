// SPDX-License-Identifier: AGPL-3.0-only

package services_test

import (
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/hirerelay/hirerelay/internal/domain"
	"github.com/hirerelay/hirerelay/internal/repositories"
	"github.com/hirerelay/hirerelay/internal/services"
	"github.com/hirerelay/hirerelay/internal/testsupport"
	"github.com/hirerelay/hirerelay/sources"
)

func newWatchlistService(t *testing.T) (*services.WatchlistService, *testsupport.FakeSource) {
	t.Helper()

	source := testsupport.NewFakeSource()
	source.AddCareerPage("acme", "Acme")

	return services.NewWatchlistService(
		repositories.NewCareerPageRepository(testsupport.OpenDatabase(t)),
		source,
	), source
}

func TestWatchlistService_Add(t *testing.T) {
	t.Parallel()

	for _, address := range []string{
		"fake:acme",
		" FAKE:acme ",
		"https://careers.example.com/acme",
		"https://careers.example.com/acme/jobs/42",
		"careers.example.com/acme",
	} {
		t.Run("adds the career page from "+address, func(t *testing.T) {
			t.Parallel()

			watchlistService, _ := newWatchlistService(t)

			careerPage, err := watchlistService.Add(t.Context(), address)
			if err != nil {
				t.Fatalf("add %q: %v", address, err)
			}

			if careerPage.ID == 0 || careerPage.String() != "fake:acme" || careerPage.Company != "Acme" {
				t.Fatalf("career page = %+v", careerPage)
			}
		})
	}

	t.Run("a career page without a company name gets its slug as the name", func(t *testing.T) {
		t.Parallel()

		watchlistService, source := newWatchlistService(t)
		source.AddCareerPage("nameless", "")

		careerPage, err := watchlistService.Add(t.Context(), "fake:nameless")
		if err != nil || careerPage.Company != "nameless" {
			t.Fatalf("career page = %+v, err = %v", careerPage, err)
		}
	})

	t.Run("an address of an unknown source names the supported forms", func(t *testing.T) {
		t.Parallel()

		watchlistService, _ := newWatchlistService(t)

		for _, address := range []string{"lever:acme", "https://acme.com/careers", "acme", ""} {
			_, err := watchlistService.Add(t.Context(), address)
			if !errors.Is(err, services.ErrUnknownCareerPage) {
				t.Errorf("add %q: err = %v, want ErrUnknownCareerPage", address, err)
				continue
			}

			if !strings.Contains(err.Error(), "fake:") {
				t.Errorf("add %q: the error does not show the form source:slug: %v", address, err)
			}
		}
	})

	t.Run("a career page that the source does not have is not added", func(t *testing.T) {
		t.Parallel()

		watchlistService, _ := newWatchlistService(t)

		if _, err := watchlistService.Add(t.Context(), "fake:nobody"); !errors.Is(err, sources.ErrNotFound) {
			t.Fatalf("err = %v, want sources.ErrNotFound", err)
		}

		careerPages, err := watchlistService.CareerPages(t.Context())
		if err != nil || len(careerPages) != 0 {
			t.Fatalf("watchlist = %+v, err = %v; want empty", careerPages, err)
		}
	})
}

func TestWatchlistService_Remove(t *testing.T) {
	t.Parallel()

	watchlistService, _ := newWatchlistService(t)

	careerPage, err := watchlistService.Add(t.Context(), "fake:acme")
	if err != nil {
		t.Fatalf("add: %v", err)
	}

	if err := watchlistService.Remove(t.Context(), careerPage.ID); err != nil {
		t.Fatalf("remove: %v", err)
	}

	if err := watchlistService.Remove(t.Context(), careerPage.ID); !errors.Is(err, repositories.ErrNotFound) {
		t.Fatalf("second remove: err = %v, want ErrNotFound", err)
	}
}

func TestWatchlistService_Fetch(t *testing.T) {
	t.Parallel()

	t.Run("gives the postings as jobs of the career page", func(t *testing.T) {
		t.Parallel()

		watchlistService, source := newWatchlistService(t)
		withCompany := testsupport.FakePosting("2", "Designer")
		withCompany.Company = "Acme Labs"
		source.AddCareerPage("acme", "Acme", testsupport.FakePosting("1", "Go Developer"), withCompany)

		careerPage, err := watchlistService.Add(t.Context(), "fake:acme")
		if err != nil {
			t.Fatalf("add: %v", err)
		}

		fetched, err := watchlistService.Fetch(t.Context(), careerPage)
		if err != nil || len(fetched) != 2 {
			t.Fatalf("Fetch = %+v, %v; want 2 jobs", fetched, err)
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

		watchlistService, source := newWatchlistService(t)

		careerPage, err := watchlistService.Add(t.Context(), "fake:acme")
		if err != nil {
			t.Fatalf("add: %v", err)
		}

		unavailable := &sources.StatusError{Status: http.StatusServiceUnavailable}
		source.FailFor("acme", unavailable, 1)

		var statusErr *sources.StatusError
		if _, err := watchlistService.Fetch(t.Context(), careerPage); !errors.As(err, &statusErr) {
			t.Fatalf("Fetch: err = %v, want the status error of the source", err)
		}

		if calls := source.PostingCalls("acme"); calls != 1 {
			t.Fatalf("calls = %d, want 1", calls)
		}
	})

	t.Run("a career page of an unknown source gives an error", func(t *testing.T) {
		t.Parallel()

		watchlistService, _ := newWatchlistService(t)
		careerPage := domain.CareerPage{Source: "workday", Slug: "acme"}

		if _, err := watchlistService.Fetch(
			t.Context(),
			careerPage,
		); err == nil ||
			!strings.Contains(err.Error(), "workday") {
			t.Fatalf("Fetch: err = %v, want an error that names the source", err)
		}
	})
}
