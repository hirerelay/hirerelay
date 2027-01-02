// SPDX-License-Identifier: AGPL-3.0-only

package usecases_test

import (
	"errors"
	"log/slog"
	"strings"
	"testing"

	"github.com/hirerelay/hirerelay/internal/domain"
	"github.com/hirerelay/hirerelay/internal/repositories"
	"github.com/hirerelay/hirerelay/internal/services"
	"github.com/hirerelay/hirerelay/internal/testsupport"
	"github.com/hirerelay/hirerelay/internal/usecases"
)

type fixture struct {
	source             *testsupport.FakeSource
	jobService         *services.JobService
	savedSearchService *services.SavedSearchService
	jobRepository      *repositories.JobRepository
	profileService     *services.ProfileService
	applicationService *services.ApplicationService
	jobUseCase         *usecases.JobUseCase
	savedSearchUseCase *usecases.SavedSearchUseCase
	applicationUseCase *usecases.ApplicationUseCase
	exportFolder       string
}

func newFixture(t *testing.T) fixture {
	t.Helper()

	database := testsupport.OpenDatabase(t)
	jobRepository := repositories.NewJobRepository(database)
	jobService := services.NewJobService(jobRepository)
	savedSearchService := services.NewSavedSearchService(repositories.NewSavedSearchRepository(database))
	profileService := services.NewProfileService(repositories.NewProfileRepository(database))
	applicationService := services.NewApplicationService(repositories.NewApplicationRepository(database))
	source := testsupport.NewFakeSource()
	source.AddCareerPage("acme", "Acme", testsupport.FakePosting("7", "Go Developer"))
	sourceService := services.NewSourceService(source)
	exportFolder := t.TempDir()
	exportService := services.NewExportService(slog.New(slog.DiscardHandler), exportFolder)

	return fixture{
		source:             source,
		jobService:         jobService,
		savedSearchService: savedSearchService,
		jobRepository:      jobRepository,
		profileService:     profileService,
		applicationService: applicationService,
		jobUseCase:         usecases.NewJobUseCase(jobService, applicationService, savedSearchService, sourceService),
		savedSearchUseCase: usecases.NewSavedSearchUseCase(savedSearchService, jobService),
		applicationUseCase: usecases.NewApplicationUseCase(
			applicationService, jobService, profileService, exportService),
		exportFolder: exportFolder,
	}
}

func (f fixture) saveSearch(t *testing.T, name string, criteria domain.JobCriteria) {
	t.Helper()

	if _, _, err := f.savedSearchService.Save(t.Context(), name, criteria); err != nil {
		t.Fatalf("save search %q: %v", name, err)
	}
}

func (f fixture) addJob(t *testing.T, externalID, title, location string) int64 {
	t.Helper()

	job := domain.Job{
		Source:     "greenhouse",
		ExternalID: externalID,
		URL:        "https://careers.example.com/acme/jobs/" + externalID,
		Title:      title,
		Company:    "Acme",
		Location:   location,
		Workplace:  domain.WorkplaceHybrid,
	}

	id, err := f.jobRepository.Upsert(t.Context(), job, "{}")
	if err != nil {
		t.Fatalf("upsert %s: %v", externalID, err)
	}

	return id
}

func TestJobUseCase_Matching(t *testing.T) {
	t.Parallel()

	productInCyprus := domain.JobCriteria{Keywords: []string{"product"}, Locations: []string{"cyprus"}}

	t.Run("lists only the jobs that meet the conditions of the saved search", func(t *testing.T) {
		t.Parallel()

		f := newFixture(t)
		f.saveSearch(t, "product in Cyprus", productInCyprus)
		manager := f.addJob(t, "1", "Product Manager", "Limassol, Cyprus")
		f.addJob(t, "2", "Product Manager", "Berlin, Germany")
		f.addJob(t, "3", "Designer", "Limassol, Cyprus")

		page, err := f.jobUseCase.Matching(t.Context(), domain.JobFilter{}, "Product in Cyprus")
		if err != nil {
			t.Fatalf("Matching: %v", err)
		}

		if len(page.Jobs) != 1 || page.Jobs[0].ID != manager {
			t.Fatalf("jobs = %+v, want only job %d", page.Jobs, manager)
		}
	})

	t.Run("without a search name lists all jobs", func(t *testing.T) {
		t.Parallel()

		f := newFixture(t)
		f.saveSearch(t, "product in Cyprus", productInCyprus)
		f.addJob(t, "1", "Product Manager", "Limassol, Cyprus")
		f.addJob(t, "2", "Designer", "Berlin, Germany")

		page, err := f.jobUseCase.Matching(t.Context(), domain.JobFilter{}, " ")
		if err != nil || len(page.Jobs) != 2 {
			t.Fatalf("Matching = %+v, %v; want 2 jobs", page.Jobs, err)
		}
	})

	t.Run("an unknown search gives the names of the saved searches", func(t *testing.T) {
		t.Parallel()

		f := newFixture(t)
		f.saveSearch(t, "remote", domain.JobCriteria{Workplaces: []domain.Workplace{domain.WorkplaceRemote}})

		_, err := f.jobUseCase.Matching(t.Context(), domain.JobFilter{}, "product")
		wantNames := "the saved searches are: remote"
		if !errors.Is(err, repositories.ErrNotFound) || !strings.Contains(err.Error(), wantNames) {
			t.Fatalf("Matching: err = %v, want ErrNotFound with the names of the saved searches", err)
		}
	})
}
