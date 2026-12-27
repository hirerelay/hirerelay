// SPDX-License-Identifier: AGPL-3.0-only

package services_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/hirerelay/hirerelay/internal/domain"
	"github.com/hirerelay/hirerelay/internal/repositories"
	"github.com/hirerelay/hirerelay/internal/services"
	"github.com/hirerelay/hirerelay/internal/testsupport"
)

func newSavedSearchService(t *testing.T) *services.SavedSearchService {
	t.Helper()

	return services.NewSavedSearchService(repositories.NewSavedSearchRepository(testsupport.OpenDatabase(t)))
}

func saveSearch(t *testing.T, searchService *services.SavedSearchService, name string, criteria domain.JobCriteria) {
	t.Helper()

	if _, _, err := searchService.Save(t.Context(), name, criteria); err != nil {
		t.Fatalf("save search %q: %v", name, err)
	}
}

func TestSavedSearchService(t *testing.T) {
	t.Parallel()

	productInCyprus := domain.JobCriteria{Keywords: []string{"product"}, Locations: []string{"Cyprus"}}
	remote := domain.JobCriteria{Workplaces: []domain.Workplace{domain.WorkplaceRemote}}

	t.Run("saves a search and replaces it under the same name", func(t *testing.T) {
		t.Parallel()

		searchService := newSavedSearchService(t)

		first, created, err := searchService.Save(t.Context(), " Product ", productInCyprus)
		if err != nil || !created || first.Name != "Product" {
			t.Fatalf("first Save = %+v, %t, %v; want a new search named Product", first, created, err)
		}

		replaced, created, err := searchService.Save(t.Context(), "product", domain.JobCriteria{Relocation: true})
		if err != nil || created || replaced.ID != first.ID || !replaced.Criteria.Relocation {
			t.Fatalf("second Save = %+v, %t, %v; want search %d replaced", replaced, created, err, first.ID)
		}
	})

	t.Run("refuses a search without conditions and saves nothing", func(t *testing.T) {
		t.Parallel()

		searchService := newSavedSearchService(t)

		_, _, err := searchService.Save(t.Context(), "empty", domain.JobCriteria{})
		if !errors.Is(err, domain.ErrNoConditions) {
			t.Fatalf("Save: err = %v, want ErrNoConditions", err)
		}

		searches, err := searchService.All(t.Context())
		if err != nil || len(searches) != 0 {
			t.Fatalf("All = %+v, %v; want none", searches, err)
		}
	})

	t.Run("finds a search by its name in other case", func(t *testing.T) {
		t.Parallel()

		searchService := newSavedSearchService(t)
		saveSearch(t, searchService, "product in Cyprus", productInCyprus)

		search, err := searchService.ByName(t.Context(), " PRODUCT IN CYPRUS ")
		if err != nil || search.Name != "product in Cyprus" {
			t.Fatalf("ByName = %+v, %v; want the search product in Cyprus", search, err)
		}

		if _, err := searchService.ByName(t.Context(), " "); !errors.Is(err, domain.ErrNoSearchName) {
			t.Fatalf("ByName without a name: err = %v, want ErrNoSearchName", err)
		}
	})

	t.Run("an unknown name gives the names of the saved searches", func(t *testing.T) {
		t.Parallel()

		searchService := newSavedSearchService(t)

		_, err := searchService.ByName(t.Context(), "product")
		if !errors.Is(err, repositories.ErrNotFound) || !strings.Contains(err.Error(), "there are no saved searches") {
			t.Fatalf("ByName without saved searches: err = %v", err)
		}

		saveSearch(t, searchService, "remote", remote)

		_, err = searchService.ByName(t.Context(), "product")
		wantNames := "the saved searches are: remote"
		if !errors.Is(err, repositories.ErrNotFound) || !strings.Contains(err.Error(), wantNames) {
			t.Fatalf("ByName with a saved search: err = %v", err)
		}
	})

	t.Run("removes a search and names the saved searches if the name is wrong", func(t *testing.T) {
		t.Parallel()

		searchService := newSavedSearchService(t)
		saveSearch(t, searchService, "product in Cyprus", productInCyprus)
		saveSearch(t, searchService, "remote", remote)

		if err := searchService.Remove(t.Context(), "REMOTE"); err != nil {
			t.Fatalf("Remove: %v", err)
		}

		err := searchService.Remove(t.Context(), "remote")
		if !errors.Is(err, repositories.ErrNotFound) || !strings.Contains(err.Error(), "product in Cyprus") {
			t.Fatalf("second Remove: err = %v, want ErrNotFound with the names of the saved searches", err)
		}
	})
}
