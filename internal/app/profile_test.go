// SPDX-License-Identifier: AGPL-3.0-only

package app_test

import (
	"log/slog"
	"strings"
	"testing"

	"github.com/hirerelay/hirerelay/internal/db"
	"github.com/hirerelay/hirerelay/internal/domain"
	"github.com/hirerelay/hirerelay/internal/repositories"
)

func saveProfile(t *testing.T, path string, profile domain.Profile) {
	t.Helper()

	database, err := db.Open(t.Context(), slog.New(slog.DiscardHandler), path)
	if err != nil {
		t.Fatalf("open database: %v", err)
	}

	defer func() {
		if err := database.Close(); err != nil {
			t.Errorf("close database: %v", err)
		}
	}()

	if _, _, err := repositories.NewProfileRepository(database).Save(t.Context(), profile); err != nil {
		t.Fatalf("save profile: %v", err)
	}
}

func TestProfileCommand(t *testing.T) {
	t.Parallel()

	t.Run("without a profile tells how to make one", func(t *testing.T) {
		t.Parallel()

		output, err := run(t, "--db", dbPath(t), "profile")
		if err != nil || !strings.Contains(output, "There is no profile yet.") {
			t.Fatalf("profile: err = %v, output:\n%s", err, output)
		}
	})

	t.Run("shows each section of the profile and removes escape codes", func(t *testing.T) {
		t.Parallel()

		path := dbPath(t)
		saveProfile(t, path, domain.Profile{
			Name:     "Maria Ioannou",
			Headline: "Senior Product Manager",
			Summary:  "Ten years in product.\nB2B and fintech.",
			Contacts: domain.Contacts{
				Email: "maria@example.com", City: "Limassol", Country: "CY",
				Links: []domain.Link{{Label: "GitHub", URL: "https://github.com/maria"}},
			},
			Experience: []domain.Experience{{
				Company: "Acme", Title: "Product Manager", Location: "Limassol", Start: "2021-03",
				Achievements: []string{"Grew revenue by 20%"}, Skills: []string{"SQL"},
			}},
			Education: []domain.Education{{
				Institution: "University of Cyprus",
				Degree:      "BSc",
				Field:       "Computer Science",
				Start:       "2010",
				End:         "2014",
			}},
			Skills:    []string{"SQL", "Jira\x1b[2J"},
			Languages: []domain.Language{{Name: "Greek", Level: domain.LevelNative}, {Name: "English", Level: "c1"}},
			WorkAuthorization: domain.WorkAuthorization{
				Citizenships: []string{"CY"},
				Permits:      []domain.Permit{{Country: "DE", Kind: "Blue Card", Until: "2027-05-31"}},
			},
			Preferences: domain.Preferences{RelocationCountries: []string{"NL", "DE"}, Salary: "from 70k EUR"},
			Sections:    []domain.Section{{Title: "Certifications", Items: []string{"PSPO I"}}},
		})

		output, err := run(t, "--db", path, "profile")
		if err != nil {
			t.Fatalf("profile: %v", err)
		}

		for _, want := range []string{
			"Maria Ioannou\nSenior Product Manager\nLimassol, CY · maria@example.com\nGitHub: https://github.com/maria",
			"  Ten years in product.\n  B2B and fintech.",
			"  Product Manager, Acme, Limassol, 2021-03 – now\n    - Grew revenue by 20%\n    Skills: SQL",
			"  BSc, Computer Science, University of Cyprus, 2010 – 2014",
			"Skills: SQL, Jira",
			"Languages: Greek (native), English (C1)",
			"Right to work: citizen of CY; Blue Card in DE until 2027-05-31",
			"Relocation: NL, DE",
			"Salary: from 70k EUR",
			"Certifications:\n  - PSPO I",
			"Version 1, saved ",
			"Empty sections: none",
		} {
			if !strings.Contains(output, want) {
				t.Errorf("profile output does not contain %q:\n%s", want, output)
			}
		}

		if strings.Contains(output, "\x1b") {
			t.Errorf("profile output has an escape code:\n%q", output)
		}
	})
}
