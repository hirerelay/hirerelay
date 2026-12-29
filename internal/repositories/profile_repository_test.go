// SPDX-License-Identifier: AGPL-3.0-only

package repositories_test

import (
	"errors"
	"reflect"
	"testing"

	"github.com/hirerelay/hirerelay/internal/domain"
	"github.com/hirerelay/hirerelay/internal/repositories"
)

func TestProfileRepository(t *testing.T) {
	t.Parallel()

	profile := domain.Profile{
		Name:       "Maria Ioannou",
		Contacts:   domain.Contacts{Email: "maria@example.com", Links: []domain.Link{{URL: "https://x.y"}}},
		Experience: []domain.Experience{{Company: "Acme", Title: "PM", Start: "2021-03", Achievements: []string{"A"}}},
		Languages:  []domain.Language{{Name: "Greek", Level: domain.LevelNative}},
		WorkAuthorization: domain.WorkAuthorization{
			Citizenships: []string{"CY"},
			Permits:      []domain.Permit{{Country: "DE", Kind: "Blue Card"}},
		},
		Sections: []domain.Section{{Title: "Certifications", Items: []string{"PSPO I"}}},
	}

	t.Run("has no profile before the first save", func(t *testing.T) {
		t.Parallel()

		repository := repositories.NewProfileRepository(openDatabase(t))

		if _, err := repository.Latest(t.Context()); !errors.Is(err, repositories.ErrNotFound) {
			t.Fatalf("Latest: err = %v, want ErrNotFound", err)
		}
	})

	t.Run("adds a version for each change and keeps every field", func(t *testing.T) {
		t.Parallel()

		repository := repositories.NewProfileRepository(openDatabase(t))

		first, changed, err := repository.Save(t.Context(), profile)
		if err != nil || !changed || first.Version == 0 || first.SavedAt.IsZero() {
			t.Fatalf("first Save = %+v, %t, %v; want a new version", first, changed, err)
		}

		edited := profile
		edited.Headline = "Senior Product Manager"

		second, changed, err := repository.Save(t.Context(), edited)
		if err != nil || !changed || second.Version <= first.Version {
			t.Fatalf("second Save = %+v, %t, %v; want a version after %d", second, changed, err, first.Version)
		}

		latest, err := repository.Latest(t.Context())
		if err != nil || latest.Version != second.Version || !reflect.DeepEqual(latest.Profile, edited) {
			t.Fatalf("Latest = %+v, %v; want version %d with\n%+v", latest, err, second.Version, edited)
		}
	})

	t.Run("adds no version if the profile did not change", func(t *testing.T) {
		t.Parallel()

		repository := repositories.NewProfileRepository(openDatabase(t))

		first, _, err := repository.Save(t.Context(), profile)
		if err != nil {
			t.Fatalf("first Save: %v", err)
		}

		again, changed, err := repository.Save(t.Context(), profile)
		if err != nil || changed || again.Version != first.Version || !again.SavedAt.Equal(first.SavedAt) {
			t.Fatalf("second Save = %+v, %t, %v; want version %d unchanged", again, changed, err, first.Version)
		}
	})
}
