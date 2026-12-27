// SPDX-License-Identifier: AGPL-3.0-only

package repositories_test

import (
	"errors"
	"slices"
	"testing"

	"github.com/hirerelay/hirerelay/internal/domain"
	"github.com/hirerelay/hirerelay/internal/repositories"
)

func addCareerPage(
	t *testing.T,
	repository *repositories.CareerPageRepository,
	slug, company string,
) domain.CareerPage {
	t.Helper()

	careerPage, err := repository.Add(
		t.Context(),
		domain.CareerPage{Source: "greenhouse", Slug: slug, Company: company},
	)
	if err != nil {
		t.Fatalf("add career page %s: %v", slug, err)
	}

	return careerPage
}

func allCareerPages(t *testing.T, repository *repositories.CareerPageRepository) []domain.CareerPage {
	t.Helper()

	careerPages, err := repository.All(t.Context())
	if err != nil {
		t.Fatalf("all career pages: %v", err)
	}

	return careerPages
}

func TestCareerPageRepository_Add(t *testing.T) {
	t.Parallel()

	t.Run("stores the career page with an ID and the time it was added", func(t *testing.T) {
		t.Parallel()

		repository := repositories.NewCareerPageRepository(openDatabase(t))
		careerPage := addCareerPage(t, repository, "acme", "Acme")

		if careerPage.ID == 0 || careerPage.String() != "greenhouse:acme" || careerPage.Company != "Acme" {
			t.Fatalf("career page = %+v", careerPage)
		}

		checkRecent(t, "added at", careerPage.AddedAt)

		if !careerPage.FetchedAt.IsZero() || careerPage.FetchError != "" {
			t.Fatalf("a new career page has fetch data: %+v", careerPage)
		}
	})

	t.Run("adding the same career page again keeps it and updates the company name", func(t *testing.T) {
		t.Parallel()

		repository := repositories.NewCareerPageRepository(openDatabase(t))
		first := addCareerPage(t, repository, "acme", "acme")
		again := addCareerPage(t, repository, "acme", "Acme Corp")

		if again.ID != first.ID || again.Company != "Acme Corp" || !again.AddedAt.Equal(first.AddedAt) {
			t.Fatalf("again = %+v, first = %+v", again, first)
		}

		if careerPages := allCareerPages(t, repository); len(careerPages) != 1 {
			t.Fatalf("watchlist has %d career pages, want 1", len(careerPages))
		}
	})
}

func TestCareerPageRepository_All(t *testing.T) {
	t.Parallel()

	repository := repositories.NewCareerPageRepository(openDatabase(t))
	addCareerPage(t, repository, "zeta", "Zeta")
	addCareerPage(t, repository, "acme", "acme")
	addCareerPage(t, repository, "beta", "Beta")

	var companies []string
	for _, careerPage := range allCareerPages(t, repository) {
		companies = append(companies, careerPage.Company)
	}

	if want := []string{"acme", "Beta", "Zeta"}; !slices.Equal(companies, want) {
		t.Fatalf("companies = %v, want %v (ordered by name, case ignored)", companies, want)
	}
}

func TestCareerPageRepository_DeleteByID(t *testing.T) {
	t.Parallel()

	t.Run("removes the career page from the watchlist", func(t *testing.T) {
		t.Parallel()

		repository := repositories.NewCareerPageRepository(openDatabase(t))
		careerPage := addCareerPage(t, repository, "acme", "Acme")

		if err := repository.DeleteByID(t.Context(), careerPage.ID); err != nil {
			t.Fatalf("delete: %v", err)
		}

		if careerPages := allCareerPages(t, repository); len(careerPages) != 0 {
			t.Fatalf("watchlist = %+v, want empty", careerPages)
		}
	})

	t.Run("a missing career page is ErrNotFound", func(t *testing.T) {
		t.Parallel()

		repository := repositories.NewCareerPageRepository(openDatabase(t))
		if err := repository.DeleteByID(t.Context(), 42); !errors.Is(err, repositories.ErrNotFound) {
			t.Fatalf("err = %v, want ErrNotFound", err)
		}
	})
}

func TestCareerPageRepository_MarkFetched(t *testing.T) {
	t.Parallel()

	t.Run("a successful fetch sets the time and clears the last error", func(t *testing.T) {
		t.Parallel()

		repository := repositories.NewCareerPageRepository(openDatabase(t))
		careerPage := addCareerPage(t, repository, "acme", "Acme")

		if err := repository.MarkFailed(t.Context(), careerPage.ID, "timeout"); err != nil {
			t.Fatalf("mark failed: %v", err)
		}

		if err := repository.MarkFetched(t.Context(), careerPage.ID); err != nil {
			t.Fatalf("mark fetched: %v", err)
		}

		fetched := allCareerPages(t, repository)[0]
		checkRecent(t, "fetched at", fetched.FetchedAt)

		if fetched.FetchError != "" {
			t.Fatalf("fetch error = %q, want empty", fetched.FetchError)
		}
	})

	t.Run("a failed fetch keeps the time of the last successful one", func(t *testing.T) {
		t.Parallel()

		repository := repositories.NewCareerPageRepository(openDatabase(t))
		careerPage := addCareerPage(t, repository, "acme", "Acme")

		if err := repository.MarkFetched(t.Context(), careerPage.ID); err != nil {
			t.Fatalf("mark fetched: %v", err)
		}

		fetchedAt := allCareerPages(t, repository)[0].FetchedAt

		if err := repository.MarkFailed(t.Context(), careerPage.ID, "the server answered 502 Bad Gateway"); err != nil {
			t.Fatalf("mark failed: %v", err)
		}

		failed := allCareerPages(t, repository)[0]
		if !failed.FetchedAt.Equal(fetchedAt) || failed.FetchError != "the server answered 502 Bad Gateway" {
			t.Fatalf("career page = %+v, want fetched at %v and the error", failed, fetchedAt)
		}
	})
}
