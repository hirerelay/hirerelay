// SPDX-License-Identifier: AGPL-3.0-only

package usecases_test

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/hirerelay/hirerelay/internal/domain"
	"github.com/hirerelay/hirerelay/internal/repositories"
)

func TestSavedSearchUseCase_Summaries(t *testing.T) {
	t.Parallel()

	t.Run("counts for each search only the new jobs that meet its conditions", func(t *testing.T) {
		t.Parallel()

		f := newFixture(t)
		f.saveSearch(t, "product in Cyprus", domain.JobCriteria{
			Keywords: []string{"product"}, Locations: []string{"Cyprus"},
		})
		f.saveSearch(t, "anything in Berlin", domain.JobCriteria{Locations: []string{"Berlin"}})

		f.addJob(t, "1", "Product Manager", "Limassol, Cyprus")
		f.addJob(t, "2", "Product Owner", "Nicosia, Cyprus")
		applied := f.addJob(t, "3", "Product Lead", "Larnaca, Cyprus")
		f.addJob(t, "4", "Designer", "Limassol, Cyprus")

		toApplied := domain.JobUpdate{Status: domain.StatusApplied}
		if _, err := f.jobService.Update(t.Context(), applied, toApplied); err != nil {
			t.Fatalf("update: %v", err)
		}

		summaries, err := f.savedSearchUseCase.Summaries(t.Context())
		if err != nil {
			t.Fatalf("Summaries: %v", err)
		}

		got := make([]string, len(summaries))
		for i, summary := range summaries {
			got[i] = fmt.Sprintf("%s=%d", summary.Search.Name, summary.New)
		}

		if want := []string{"anything in Berlin=0", "product in Cyprus=2"}; !slices.Equal(got, want) {
			t.Fatalf("summaries = %v, want %v", got, want)
		}
	})

	t.Run("without saved searches gives no summaries", func(t *testing.T) {
		t.Parallel()

		summaries, err := newFixture(t).savedSearchUseCase.Summaries(t.Context())
		if err != nil || len(summaries) != 0 {
			t.Fatalf("Summaries = %+v, %v; want none", summaries, err)
		}
	})
}

func TestSavedSearchUseCase_Remove(t *testing.T) {
	t.Parallel()

	t.Run("removes the search and gives the summaries of the searches that stay", func(t *testing.T) {
		t.Parallel()

		f := newFixture(t)
		f.saveSearch(t, "remote", domain.JobCriteria{Workplaces: []domain.Workplace{domain.WorkplaceRemote}})
		f.saveSearch(t, "cyprus", domain.JobCriteria{Locations: []string{"Cyprus"}})
		f.addJob(t, "1", "Designer", "Limassol, Cyprus")

		summaries, err := f.savedSearchUseCase.Remove(t.Context(), "REMOTE")
		if err != nil || len(summaries) != 1 || summaries[0].Search.Name != "cyprus" || summaries[0].New != 1 {
			t.Fatalf("Remove = %+v, %v; want only cyprus with 1 new job", summaries, err)
		}
	})

	t.Run("an unknown name gives the names of the saved searches", func(t *testing.T) {
		t.Parallel()

		f := newFixture(t)
		f.saveSearch(t, "cyprus", domain.JobCriteria{Locations: []string{"Cyprus"}})

		_, err := f.savedSearchUseCase.Remove(t.Context(), "remote")
		if !errors.Is(err, repositories.ErrNotFound) || !strings.Contains(err.Error(), "cyprus") {
			t.Fatalf("Remove: err = %v, want ErrNotFound with the names of the saved searches", err)
		}
	})
}
