// SPDX-License-Identifier: AGPL-3.0-only

package domain_test

import (
	"slices"
	"testing"

	"github.com/hirerelay/hirerelay/internal/domain"
)

func TestSearchQueries(t *testing.T) {
	t.Parallel()

	searches := []domain.SavedSearch{
		{Name: "go", Criteria: domain.JobCriteria{Titles: []string{"Go Developer", "Backend Engineer"}}},
		{Name: "data", Criteria: domain.JobCriteria{Keywords: []string{"PostgreSQL"}}},
		{Name: "again", Criteria: domain.JobCriteria{Titles: []string{"go  developer"}, Keywords: []string{"Kafka"}}},
		{Name: "anywhere", Criteria: domain.JobCriteria{Locations: []string{"Cyprus"}}},
	}

	want := []string{"Go Developer", "Backend Engineer", "PostgreSQL"}
	if got := domain.SearchQueries(searches); !slices.Equal(got, want) {
		t.Fatalf("queries = %q, want %q: the titles, the keywords of a search without titles, no repeats", got, want)
	}

	if got := domain.SearchQueries(nil); got == nil || len(got) != 0 {
		t.Errorf("queries without searches = %#v, want an empty list", got)
	}
}

func TestMatchingAny(t *testing.T) {
	t.Parallel()

	searches := []domain.SavedSearch{
		{Name: "go", Criteria: domain.JobCriteria{Titles: []string{"go developer"}}},
		{Name: "cyprus", Criteria: domain.JobCriteria{Locations: []string{"Cyprus"}}},
	}

	fetched := []domain.FetchedJob{
		{Job: domain.Job{ExternalID: "1", Title: "Senior Go Developer", Location: "USA"}},
		{Job: domain.Job{ExternalID: "2", Title: "Designer", Location: "USA"}},
		{Job: domain.Job{ExternalID: "3", Title: "Designer", Location: "Limassol, Cyprus"}},
		{Job: domain.Job{ExternalID: "4", Title: "Go Developer", Location: "Cyprus"}},
	}

	var ids []string
	for _, matching := range domain.MatchingAny(searches, fetched) {
		ids = append(ids, matching.Job.ExternalID)
	}

	if want := []string{"1", "3", "4"}; !slices.Equal(ids, want) {
		t.Fatalf("matching jobs = %q, want %q, each once", ids, want)
	}

	if got := domain.MatchingAny(nil, fetched); len(got) != 0 {
		t.Errorf("without searches %d jobs match, want none", len(got))
	}
}
