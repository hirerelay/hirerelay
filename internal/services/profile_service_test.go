// SPDX-License-Identifier: AGPL-3.0-only

package services_test

import (
	"errors"
	"testing"

	"github.com/hirerelay/hirerelay/internal/domain"
	"github.com/hirerelay/hirerelay/internal/repositories"
	"github.com/hirerelay/hirerelay/internal/services"
	"github.com/hirerelay/hirerelay/internal/testsupport"
)

func TestProfileService(t *testing.T) {
	t.Parallel()

	newProfileService := func(t *testing.T) *services.ProfileService {
		t.Helper()

		return services.NewProfileService(repositories.NewProfileRepository(testsupport.OpenDatabase(t)))
	}

	t.Run("gives version 0 with an empty profile before the first save", func(t *testing.T) {
		t.Parallel()

		current, err := newProfileService(t).Current(t.Context())
		if err != nil || current.Version != 0 || !current.Profile.IsEmpty() {
			t.Fatalf("Current = %+v, %v; want version 0 with an empty profile", current, err)
		}
	})

	t.Run("saves the cleaned profile and gives it as the current one", func(t *testing.T) {
		t.Parallel()

		profileService := newProfileService(t)

		profile := domain.Profile{Name: " Maria ", Skills: []string{"SQL"}}

		saved, changed, err := profileService.Save(t.Context(), profile)
		if err != nil || !changed || saved.Version == 0 || saved.Profile.Name != "Maria" {
			t.Fatalf("Save = %+v, %t, %v; want a new version for Maria", saved, changed, err)
		}

		current, err := profileService.Current(t.Context())
		if err != nil || current.Version != saved.Version || current.Profile.Name != "Maria" {
			t.Fatalf("Current = %+v, %v; want version %d", current, err, saved.Version)
		}
	})

	t.Run("refuses a wrong profile and keeps the current one", func(t *testing.T) {
		t.Parallel()

		profileService := newProfileService(t)

		if _, _, err := profileService.Save(t.Context(), domain.Profile{Name: "Maria"}); err != nil {
			t.Fatalf("first Save: %v", err)
		}

		wrong := domain.Profile{Name: "Maria", Languages: []domain.Language{{Name: "English", Level: "fluent"}}}
		if _, _, err := profileService.Save(t.Context(), wrong); !errors.Is(err, domain.ErrUnknownLanguageLevel) {
			t.Fatalf("Save with a wrong level: err = %v, want ErrUnknownLanguageLevel", err)
		}

		current, err := profileService.Current(t.Context())
		if err != nil || len(current.Profile.Languages) != 0 {
			t.Fatalf("Current = %+v, %v; want the first profile", current, err)
		}
	})
}
