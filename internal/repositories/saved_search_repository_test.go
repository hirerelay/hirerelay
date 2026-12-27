// SPDX-License-Identifier: AGPL-3.0-only

package repositories_test

import (
	"errors"
	"reflect"
	"testing"

	"github.com/hirerelay/hirerelay/internal/domain"
	"github.com/hirerelay/hirerelay/internal/repositories"
)

func newSavedSearch(t *testing.T, name string, criteria domain.JobCriteria) domain.SavedSearch {
	t.Helper()

	search, err := domain.NewSavedSearch(name, criteria)
	if err != nil {
		t.Fatalf("new search %q: %v", name, err)
	}

	return search
}

func saveSearch(
	t *testing.T, repository *repositories.SavedSearchRepository, search domain.SavedSearch,
) (domain.SavedSearch, bool) {
	t.Helper()

	saved, created, err := repository.Save(t.Context(), search)
	if err != nil {
		t.Fatalf("save search %q: %v", search.Name, err)
	}

	return saved, created
}

func TestSavedSearchRepository(t *testing.T) {
	t.Parallel()

	productCriteria := domain.JobCriteria{
		Titles:           []string{"product manager", "product lead"},
		Keywords:         []string{"product manager", "product owner"},
		Match:            domain.MatchAll,
		Exclusions:       []string{"intern"},
		Locations:        []string{"Cyprus", "Europe"},
		Workplaces:       []domain.Workplace{domain.WorkplaceRemote, domain.WorkplaceHybrid},
		Seniority:        []string{"senior"},
		Relocation:       true,
		PostedWithinDays: 14,
	}

	t.Run("saves a new search with every condition and records when", func(t *testing.T) {
		t.Parallel()

		repository := repositories.NewSavedSearchRepository(openDatabase(t))
		search := newSavedSearch(t, "Product", productCriteria)

		saved, created := saveSearch(t, repository, search)
		if !created || saved.ID == 0 || saved.Name != "Product" {
			t.Fatalf("saved = %+v, created = %t; want a new search with an ID", saved, created)
		}

		if !reflect.DeepEqual(saved.Criteria, search.Criteria) {
			t.Fatalf("criteria = %+v, want %+v", saved.Criteria, search.Criteria)
		}

		checkRecent(t, "CreatedAt", saved.CreatedAt)
		checkRecent(t, "UpdatedAt", saved.UpdatedAt)

		found, err := repository.ByName(t.Context(), "PRODUCT")
		if err != nil || !reflect.DeepEqual(found, saved) {
			t.Fatalf("ByName = %+v, %v; want %+v", found, err, saved)
		}
	})

	t.Run("saving the same name in other case replaces the search", func(t *testing.T) {
		t.Parallel()

		repository := repositories.NewSavedSearchRepository(openDatabase(t))
		first, _ := saveSearch(t, repository, newSavedSearch(t, "product", productCriteria))

		replacement := newSavedSearch(t, "Product", domain.JobCriteria{Keywords: []string{"designer"}})
		saved, created := saveSearch(t, repository, replacement)

		if created || saved.ID != first.ID || saved.Name != "Product" {
			t.Fatalf("saved = %+v, created = %t; want search %d replaced", saved, created, first.ID)
		}

		if !reflect.DeepEqual(saved.Criteria, replacement.Criteria) {
			t.Fatalf("criteria = %+v, want %+v", saved.Criteria, replacement.Criteria)
		}

		if !saved.CreatedAt.Equal(first.CreatedAt) || saved.UpdatedAt.Before(first.UpdatedAt) {
			t.Fatalf("created at %v, updated at %v; want the first creation time and a later update",
				saved.CreatedAt, saved.UpdatedAt)
		}
	})

	t.Run("a search with nil lists stores empty lists", func(t *testing.T) {
		t.Parallel()

		repository := repositories.NewSavedSearchRepository(openDatabase(t))
		criteria := domain.JobCriteria{Match: domain.MatchAny, Relocation: true}
		search := domain.SavedSearch{Name: "remote", Criteria: criteria}

		saved, _ := saveSearch(t, repository, search)
		if saved.Criteria.Keywords == nil || len(saved.Criteria.Keywords) != 0 {
			t.Fatalf("keywords = %#v, want an empty list", saved.Criteria.Keywords)
		}
	})

	t.Run("lists the searches by name", func(t *testing.T) {
		t.Parallel()

		repository := repositories.NewSavedSearchRepository(openDatabase(t))
		for _, name := range []string{"remote", "Cyprus", "berlin"} {
			saveSearch(t, repository, newSavedSearch(t, name, productCriteria))
		}

		searches, err := repository.All(t.Context())
		if err != nil {
			t.Fatalf("All: %v", err)
		}

		names := make([]string, len(searches))
		for i, search := range searches {
			names[i] = search.Name
		}

		if want := []string{"berlin", "Cyprus", "remote"}; !reflect.DeepEqual(names, want) {
			t.Fatalf("names = %v, want %v", names, want)
		}
	})

	t.Run("deletes a search by name and reports a missing one", func(t *testing.T) {
		t.Parallel()

		repository := repositories.NewSavedSearchRepository(openDatabase(t))
		saveSearch(t, repository, newSavedSearch(t, "Product", productCriteria))

		if err := repository.DeleteByName(t.Context(), "product"); err != nil {
			t.Fatalf("DeleteByName: %v", err)
		}

		if err := repository.DeleteByName(t.Context(), "product"); !errors.Is(err, repositories.ErrNotFound) {
			t.Fatalf("second DeleteByName: err = %v, want ErrNotFound", err)
		}

		if _, err := repository.ByName(t.Context(), "product"); !errors.Is(err, repositories.ErrNotFound) {
			t.Fatalf("ByName after the delete: err = %v, want ErrNotFound", err)
		}
	})
}
