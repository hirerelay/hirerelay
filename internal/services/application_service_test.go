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

func TestApplicationService(t *testing.T) {
	t.Parallel()

	type fixture struct {
		applicationService *services.ApplicationService
		jobs               []int64
	}

	newFixture := func(t *testing.T) fixture {
		t.Helper()

		database := testsupport.OpenDatabase(t)
		jobService := services.NewJobService(repositories.NewJobRepository(database))

		jobs := make([]int64, 2)
		for i, externalID := range []string{"1", "2"} {
			added, err := jobService.Add(t.Context(), domain.FetchedJob{Job: domain.Job{
				Source:     "manual",
				ExternalID: externalID,
				Title:      "Engineer " + externalID,
				Company:    "Acme",
				Workplace:  domain.WorkplaceUnknown,
			}})
			if err != nil {
				t.Fatalf("add job %s: %v", externalID, err)
			}

			jobs[i] = added.Job.ID
		}

		applicationService := services.NewApplicationService(repositories.NewApplicationRepository(database))

		return fixture{applicationService: applicationService, jobs: jobs}
	}

	t.Run("adds a cleaned draft, then replaces it", func(t *testing.T) {
		t.Parallel()

		f := newFixture(t)

		draft, err := f.applicationService.Save(t.Context(), domain.Application{
			JobID: f.jobs[0], Channel: " Email ", CV: " # Maria ",
		})
		if err != nil || draft.ID == 0 || draft.Channel != domain.ChannelEmail || draft.CV != "# Maria" {
			t.Fatalf("first Save = %+v, %v; want a new cleaned draft", draft, err)
		}

		changed, err := f.applicationService.Save(t.Context(), domain.Application{
			ID: draft.ID, JobID: f.jobs[0], Channel: domain.ChannelCareerPage,
		})
		if err != nil || changed.ID != draft.ID || changed.Channel != domain.ChannelCareerPage || changed.CV != "" {
			t.Fatalf("second Save = %+v, %v; want the draft with the new fields only", changed, err)
		}
	})

	t.Run("refuses a wrong application before it saves it", func(t *testing.T) {
		t.Parallel()

		f := newFixture(t)

		_, err := f.applicationService.Save(t.Context(), domain.Application{JobID: f.jobs[0], Channel: "fax"})
		if !errors.Is(err, domain.ErrUnknownChannel) {
			t.Fatalf("err = %v, want ErrUnknownChannel", err)
		}
	})

	t.Run("does not change a sent application or move a draft to a different job", func(t *testing.T) {
		t.Parallel()

		f := newFixture(t)
		sent := saveApplication(t, f.applicationService, domain.Application{JobID: f.jobs[0], Channel: "email"})
		draft := saveApplication(t, f.applicationService, domain.Application{JobID: f.jobs[0], Channel: "email"})

		if _, err := f.applicationService.MarkSent(t.Context(), sent.ID); err != nil {
			t.Fatalf("MarkSent: %v", err)
		}

		sent.CV = "new text"
		if _, err := f.applicationService.Save(t.Context(), sent); !errors.Is(err, services.ErrApplicationSent) {
			t.Fatalf("Save of a sent application: err = %v, want ErrApplicationSent", err)
		}

		draft.JobID = f.jobs[1]
		if _, err := f.applicationService.Save(t.Context(), draft); !errors.Is(err, services.ErrApplicationJobDiff) {
			t.Fatalf("Save with a different job: err = %v, want ErrApplicationJobDiff", err)
		}

		missing := domain.Application{ID: 99, JobID: f.jobs[0], Channel: "email"}
		if _, err := f.applicationService.Save(t.Context(), missing); !errors.Is(err, repositories.ErrNotFound) {
			t.Fatalf("Save of a missing application: err = %v, want ErrNotFound", err)
		}
	})

	t.Run("lists by state and refuses an unknown state", func(t *testing.T) {
		t.Parallel()

		f := newFixture(t)
		draft := saveApplication(t, f.applicationService, domain.Application{JobID: f.jobs[0], Channel: "email"})

		drafts, err := f.applicationService.Matching(t.Context(), domain.ApplicationFilter{State: " Draft "})
		if err != nil || len(drafts) != 1 || drafts[0].ID != draft.ID {
			t.Fatalf("Matching(draft) = %+v, %v; want the draft", drafts, err)
		}

		_, err = f.applicationService.Matching(t.Context(), domain.ApplicationFilter{State: "archived"})
		if !errors.Is(err, domain.ErrUnknownApplicationState) {
			t.Fatalf("err = %v, want ErrUnknownApplicationState", err)
		}
	})
}

func saveApplication(
	t *testing.T, applicationService *services.ApplicationService, application domain.Application,
) domain.Application {
	t.Helper()

	saved, err := applicationService.Save(t.Context(), application)
	if err != nil {
		t.Fatalf("save %+v: %v", application, err)
	}

	return saved
}
