// SPDX-License-Identifier: AGPL-3.0-only

package domain_test

import (
	"errors"
	"reflect"
	"testing"

	"github.com/hirerelay/hirerelay/internal/domain"
)

func TestJobCriteria_Matches(t *testing.T) {
	t.Parallel()

	job := domain.Job{
		Title:       "Senior Product Manager (Payments)",
		Company:     "Acme Gaming",
		Location:    "Limassol, Cyprus",
		Workplace:   domain.WorkplaceHybrid,
		Description: "You own the roadmap of our C++ engine. We help with relocation to Zürich.",
	}

	tests := []struct {
		name     string
		criteria domain.JobCriteria
		want     bool
	}{
		{"no conditions match every job", domain.JobCriteria{}, true},
		{"one of the titles in the title", domain.JobCriteria{Titles: []string{"designer", "product manager"}}, true},
		{"a title only in the description does not match", domain.JobCriteria{Titles: []string{"roadmap"}}, false},
		{"a title matches only whole words", domain.JobCriteria{Titles: []string{"product man"}}, false},
		{"titles and keywords must both match", domain.JobCriteria{
			Titles: []string{"product manager"}, Keywords: []string{"designer"},
		}, false},
		{"a title and a keyword in the description", domain.JobCriteria{
			Titles: []string{"product manager"}, Keywords: []string{"c++"},
		}, true},
		{"a keyword in the title", domain.JobCriteria{Keywords: []string{"product manager"}}, true},
		{"a keyword in the description", domain.JobCriteria{Keywords: []string{"roadmap"}}, true},
		{"a keyword in other case", domain.JobCriteria{Keywords: []string{"PRODUCT"}}, true},
		{"a keyword matches only whole words", domain.JobCriteria{Keywords: []string{"pay"}}, false},
		{"a phrase needs its words in order", domain.JobCriteria{Keywords: []string{"manager product"}}, false},
		{"a keyword with symbols", domain.JobCriteria{Keywords: []string{"c++"}}, true},
		{"a keyword without accents finds a word with accents", domain.JobCriteria{Keywords: []string{"zurich"}}, true},
		{"any keyword is enough", domain.JobCriteria{Keywords: []string{"designer", "roadmap"}}, true},
		{"all keywords are necessary with match all", domain.JobCriteria{
			Keywords: []string{"designer", "roadmap"}, Match: domain.MatchAll,
		}, false},
		{"match all finds every keyword", domain.JobCriteria{
			Keywords: []string{"product", "roadmap"}, Match: domain.MatchAll,
		}, true},
		{"an exclusion in the title", domain.JobCriteria{Exclusions: []string{"senior"}}, false},
		{"an exclusion in the company", domain.JobCriteria{Exclusions: []string{"gaming"}}, false},
		{"an exclusion only in the description does not exclude", domain.JobCriteria{
			Exclusions: []string{"engine"},
		}, true},
		{"one of the locations", domain.JobCriteria{Locations: []string{"Berlin", "cyprus"}}, true},
		{"a location matches only whole words", domain.JobCriteria{Locations: []string{"cyp"}}, false},
		{"another location", domain.JobCriteria{Locations: []string{"Berlin"}}, false},
		{"one of the workplaces", domain.JobCriteria{
			Workplaces: []domain.Workplace{domain.WorkplaceRemote, domain.WorkplaceHybrid},
		}, true},
		{"another workplace", domain.JobCriteria{Workplaces: []domain.Workplace{domain.WorkplaceRemote}}, false},
		{"a seniority in the title", domain.JobCriteria{Seniority: []string{"lead", "senior"}}, true},
		{"a seniority only in the description does not match", domain.JobCriteria{Seniority: []string{"owner"}}, false},
		{"relocation in the description", domain.JobCriteria{Relocation: true}, true},
		{"every condition must match", domain.JobCriteria{
			Keywords: []string{"product manager"}, Locations: []string{"Berlin"},
		}, false},
		{"posted within is not checked here", domain.JobCriteria{PostedWithinDays: 1}, true},
	}

	for _, tt := range tests {
		if got := tt.criteria.Matches(job); got != tt.want {
			t.Errorf("%s: Matches = %t, want %t", tt.name, got, tt.want)
		}
	}

	t.Run("a job with an unknown workplace passes the workplace condition", func(t *testing.T) {
		t.Parallel()

		unknown := job
		unknown.Workplace = domain.WorkplaceUnknown
		criteria := domain.JobCriteria{Workplaces: []domain.Workplace{domain.WorkplaceRemote}}

		if !criteria.Matches(unknown) {
			t.Fatal("a job with an unknown workplace did not match")
		}
	})

	t.Run("relocation is necessary when it is asked", func(t *testing.T) {
		t.Parallel()

		local := job
		local.Description = "You own the roadmap."

		if (domain.JobCriteria{Relocation: true}).Matches(local) {
			t.Fatal("a job without relocation matched")
		}
	})
}

func TestNewSavedSearch(t *testing.T) {
	t.Parallel()

	t.Run("cleans the name and the phrases and keeps the order of the workplaces", func(t *testing.T) {
		t.Parallel()

		search, err := domain.NewSavedSearch("  Product in Cyprus ", domain.JobCriteria{
			Titles:     []string{" Product  Owner", "product owner"},
			Keywords:   []string{" product   manager ", "Product Manager", "", "---", "product owner"},
			Exclusions: []string{"intern", " "},
			Locations:  []string{"Cyprus"},
			Workplaces: []domain.Workplace{"Remote", "onsite", "remote"},
		})
		if err != nil {
			t.Fatalf("NewSavedSearch: %v", err)
		}

		want := domain.SavedSearch{
			Name: "Product in Cyprus",
			Criteria: domain.JobCriteria{
				Titles:     []string{"Product Owner"},
				Keywords:   []string{"product manager", "product owner"},
				Match:      domain.MatchAny,
				Exclusions: []string{"intern"},
				Locations:  []string{"Cyprus"},
				Workplaces: []domain.Workplace{domain.WorkplaceRemote, domain.WorkplaceOnsite},
				Seniority:  []string{},
			},
		}
		if !reflect.DeepEqual(search, want) {
			t.Fatalf("search = %+v, want %+v", search, want)
		}
	})

	t.Run("accepts a search with only one condition of any kind", func(t *testing.T) {
		t.Parallel()

		for _, criteria := range []domain.JobCriteria{
			{Titles: []string{"product manager"}},
			{Relocation: true},
			{PostedWithinDays: 7},
			{Exclusions: []string{"intern"}},
			{Workplaces: []domain.Workplace{domain.WorkplaceRemote}},
		} {
			if _, err := domain.NewSavedSearch("one", criteria); err != nil {
				t.Errorf("criteria %+v: %v", criteria, err)
			}
		}
	})

	t.Run("refuses wrong input with an error that tells what to give", func(t *testing.T) {
		t.Parallel()

		keywords := []string{"go"}
		tests := []struct {
			name       string
			searchName string
			criteria   domain.JobCriteria
			want       error
		}{
			{"no name", " ", domain.JobCriteria{Keywords: keywords}, domain.ErrNoSearchName},
			{"no conditions", "empty", domain.JobCriteria{Match: domain.MatchAll}, domain.ErrNoConditions},
			{"only empty phrases", "empty", domain.JobCriteria{Keywords: []string{" ", "-"}}, domain.ErrNoConditions},
			{"an unknown match", "x", domain.JobCriteria{Keywords: keywords, Match: "most"},
				domain.ErrUnknownKeywordMatch},
			{"an unknown workplace", "x", domain.JobCriteria{Workplaces: []domain.Workplace{"office"}},
				domain.ErrUnknownWorkplace},
			{"the unknown workplace", "x", domain.JobCriteria{Workplaces: []domain.Workplace{"unknown"}},
				domain.ErrUnknownWorkplace},
			{"negative days", "x", domain.JobCriteria{PostedWithinDays: -1}, domain.ErrInvalidPostedWithin},
		}

		for _, tt := range tests {
			if _, err := domain.NewSavedSearch(tt.searchName, tt.criteria); !errors.Is(err, tt.want) {
				t.Errorf("%s: err = %v, want %v", tt.name, err, tt.want)
			}
		}
	})
}

func TestParsePostedWithin(t *testing.T) {
	t.Parallel()

	for text, want := range map[string]int{"": 0, "14": 14, "14d": 14, " 7D ": 7, "0": 0} {
		if got, err := domain.ParsePostedWithin(text); err != nil || got != want {
			t.Errorf("ParsePostedWithin(%q) = %d, %v; want %d", text, got, err, want)
		}
	}

	for _, text := range []string{"two weeks", "2w", "-3", "d", "1.5"} {
		if _, err := domain.ParsePostedWithin(text); !errors.Is(err, domain.ErrInvalidPostedWithin) {
			t.Errorf("ParsePostedWithin(%q): err = %v, want ErrInvalidPostedWithin", text, err)
		}
	}
}
