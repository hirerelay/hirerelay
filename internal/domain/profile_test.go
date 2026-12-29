// SPDX-License-Identifier: AGPL-3.0-only

package domain_test

import (
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/hirerelay/hirerelay/internal/domain"
)

func TestNewProfile(t *testing.T) {
	t.Parallel()

	t.Run("removes the spaces, the empty items and the repeated items", func(t *testing.T) {
		t.Parallel()

		profile, err := domain.NewProfile(domain.Profile{
			Name:     "  Maria Ioannou ",
			Summary:  "  Ten years in product.\nB2B and fintech.  ",
			Contacts: domain.Contacts{Country: " cy ", Links: []domain.Link{{Label: " GitHub ", URL: " https://x.y "}}},
			Experience: []domain.Experience{{
				Company:      " Acme ",
				Title:        " Product Manager ",
				Start:        " 2021-03 ",
				Achievements: []string{" Grew revenue by 20% ", "", "grew   revenue by 20%"},
			}},
			Skills:    []string{"SQL", " sql ", "  ", "Jira"},
			Languages: []domain.Language{{Name: " Greek ", Level: " Native "}, {Name: "English", Level: "C1"}},
			WorkAuthorization: domain.WorkAuthorization{
				Citizenships: []string{"cy", "CY"},
				Permits:      []domain.Permit{{Country: "de", Kind: " Blue Card ", Until: "2027-05-31"}},
			},
			Preferences: domain.Preferences{RelocationCountries: []string{" nl ", "DE"}},
		})
		if err != nil {
			t.Fatalf("NewProfile: %v", err)
		}

		want := domain.Profile{
			Name:     "Maria Ioannou",
			Summary:  "Ten years in product.\nB2B and fintech.",
			Contacts: domain.Contacts{Country: "CY", Links: []domain.Link{{Label: "GitHub", URL: "https://x.y"}}},
			Experience: []domain.Experience{{
				Company:      "Acme",
				Title:        "Product Manager",
				Start:        "2021-03",
				Achievements: []string{"Grew revenue by 20%"},
			}},
			Skills: []string{"SQL", "Jira"},
			Languages: []domain.Language{
				{Name: "Greek", Level: domain.LevelNative},
				{Name: "English", Level: domain.LevelC1},
			},
			WorkAuthorization: domain.WorkAuthorization{
				Citizenships: []string{"CY"},
				Permits:      []domain.Permit{{Country: "DE", Kind: "Blue Card", Until: "2027-05-31"}},
			},
			Preferences: domain.Preferences{RelocationCountries: []string{"NL", "DE"}},
		}
		if !reflect.DeepEqual(profile, want) {
			t.Fatalf("NewProfile =\n%+v\nwant\n%+v", profile, want)
		}
	})

	t.Run("refuses a wrong field and names the place of the error", func(t *testing.T) {
		t.Parallel()

		job := domain.Experience{Company: "Acme", Title: "PM"}

		for _, tc := range []struct {
			name    string
			profile domain.Profile
			want    error
			place   string
		}{
			{"an empty profile", domain.Profile{Skills: []string{" "}}, domain.ErrEmptyProfile, ""},
			{
				"a job without a title",
				domain.Profile{Experience: []domain.Experience{job, {Company: "Beta"}}},
				domain.ErrNoExperienceRole, "experience 2",
			},
			{
				"a date in words",
				domain.Profile{Experience: []domain.Experience{{Company: "Acme", Title: "PM", Start: "March 2021"}}},
				domain.ErrInvalidProfileDate, "experience 1: start",
			},
			{
				"a month that does not exist",
				domain.Profile{Education: []domain.Education{{Institution: "UCY", End: "2018-13"}}},
				domain.ErrInvalidProfileDate, "education 1: end",
			},
			{
				"education without an institution",
				domain.Profile{Education: []domain.Education{{Degree: "BSc"}}},
				domain.ErrNoInstitution, "education 1",
			},
			{
				"a country name",
				domain.Profile{WorkAuthorization: domain.WorkAuthorization{Citizenships: []string{"Cyprus"}}},
				domain.ErrInvalidCountry, "work_authorization: citizenships",
			},
			{
				"a permit without a country",
				domain.Profile{WorkAuthorization: domain.WorkAuthorization{Permits: []domain.Permit{{Kind: "work"}}}},
				domain.ErrInvalidCountry, "work_authorization: permit 1",
			},
			{
				"a language level in words",
				domain.Profile{Languages: []domain.Language{{Name: "English", Level: "fluent"}}},
				domain.ErrUnknownLanguageLevel, "language 1",
			},
			{
				"a language without a name",
				domain.Profile{Languages: []domain.Language{{Level: "c1"}}},
				domain.ErrNoLanguageName, "language 1",
			},
			{
				"a link without an address",
				domain.Profile{Contacts: domain.Contacts{Links: []domain.Link{{Label: "GitHub"}}}},
				domain.ErrNoLinkURL, "contacts: link 1",
			},
			{
				"another section without a title",
				domain.Profile{Sections: []domain.Section{{Items: []string{"AWS Certified"}}}},
				domain.ErrNoSectionTitle, "section 1",
			},
		} {
			_, err := domain.NewProfile(tc.profile)
			if !errors.Is(err, tc.want) || !strings.HasPrefix(err.Error(), tc.place) {
				t.Errorf("%s: err = %v, want %v after %q", tc.name, err, tc.want, tc.place)
			}
		}
	})

	t.Run("an unknown language level names the valid levels", func(t *testing.T) {
		t.Parallel()

		_, err := domain.NewProfile(domain.Profile{Languages: []domain.Language{{Name: "English", Level: "fluent"}}})
		if err == nil || !strings.Contains(err.Error(), "native, c2, c1, b2, b1, a2, a1") {
			t.Fatalf("err = %v, want the valid levels", err)
		}
	})
}

func TestProfile_MissingSections(t *testing.T) {
	t.Parallel()

	empty := domain.Profile{}
	if got := empty.MissingSections(); len(got) != 10 || got[0] != "name" {
		t.Errorf("missing sections of an empty profile = %v, want the 10 sections", got)
	}

	profile := domain.Profile{
		Name:       "Maria",
		Contacts:   domain.Contacts{Email: "maria@example.com"},
		Experience: []domain.Experience{{Company: "Acme", Title: "PM"}},
		Skills:     []string{"SQL"},
	}

	want := []string{"headline", "summary", "education", "languages", "work_authorization", "preferences"}
	if got := profile.MissingSections(); !slices.Equal(got, want) {
		t.Errorf("MissingSections = %v, want %v", got, want)
	}
}

func TestParseLanguageLevel(t *testing.T) {
	t.Parallel()

	for _, level := range domain.LanguageLevels() {
		parsed, err := domain.ParseLanguageLevel(strings.ToUpper(string(level)))
		if err != nil || parsed != level {
			t.Errorf("ParseLanguageLevel(%q) = %q, %v", strings.ToUpper(string(level)), parsed, err)
		}
	}
}
