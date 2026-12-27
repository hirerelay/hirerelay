// SPDX-License-Identifier: AGPL-3.0-only

package usecases_test

import (
	"fmt"
	"slices"
	"testing"

	"github.com/hirerelay/hirerelay/internal/domain"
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
