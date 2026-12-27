// SPDX-License-Identifier: AGPL-3.0-only

package services_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/hirerelay/hirerelay/internal/domain"
	"github.com/hirerelay/hirerelay/internal/repositories"
	"github.com/hirerelay/hirerelay/internal/services"
	"github.com/hirerelay/hirerelay/internal/testsupport"
	"github.com/hirerelay/hirerelay/sources"
)

func newServiceWithSource(t *testing.T) (*services.JobService, *repositories.JobRepository, *testsupport.FakeSource) {
	t.Helper()

	database := testsupport.OpenDatabase(t)
	repository := repositories.NewJobRepository(database)
	source := testsupport.NewFakeSource()
	source.AddCareerPage("acme", "Acme", testsupport.FakePosting("7", "Go Developer"))

	return services.NewJobService(repository, source), repository, source
}

func addJob(t *testing.T, jobService *services.JobService, manual domain.ManualJob) services.AddedJob {
	t.Helper()

	added, err := jobService.Add(t.Context(), manual)
	if err != nil {
		t.Fatalf("add %+v: %v", manual, err)
	}

	return added
}

func TestJobService_Add(t *testing.T) {
	t.Parallel()

	postingURL := "https://careers.example.com/acme/jobs/7"

	t.Run("a link to a posting of a supported career page takes the posting from the career page", func(t *testing.T) {
		t.Parallel()

		jobService, _, _ := newServiceWithSource(t)

		added := addJob(t, jobService, domain.ManualJob{URL: postingURL + "?utm_source=linkedin", Title: "Other"})
		job := added.Job

		if !added.Created || job.Source != "fake" || job.ExternalID != "7" || job.Title != "Go Developer" ||
			job.Description != "Build Go services." || job.Company != "acme" {
			t.Fatalf("added = %+v", added)
		}
	})

	t.Run("a posting without a company takes the company that the user gives", func(t *testing.T) {
		t.Parallel()

		jobService, _, _ := newServiceWithSource(t)

		added := addJob(t, jobService, domain.ManualJob{URL: postingURL, Company: "Acme GmbH"})
		if added.Job.Company != "Acme GmbH" {
			t.Fatalf("company = %q, want Acme GmbH", added.Job.Company)
		}
	})

	t.Run("a link to another site saves the fields of the user", func(t *testing.T) {
		t.Parallel()

		jobService, _, _ := newServiceWithSource(t)

		added := addJob(t, jobService, domain.ManualJob{
			URL:   "https://www.linkedin.com/jobs/view/4012345678/?trk=public",
			Title: "Platform Engineer", Company: "Zeta", Workplace: "Hybrid", Description: "Run Kubernetes.",
		})
		job := added.Job

		if !added.Created || job.Source != domain.ManualSource || job.Workplace != domain.WorkplaceHybrid ||
			job.URL != "https://www.linkedin.com/jobs/view/4012345678" || job.Status != domain.StatusNew {
			t.Fatalf("added = %+v", added)
		}
	})

	t.Run("adding the same job again changes nothing", func(t *testing.T) {
		t.Parallel()

		jobService, _, _ := newServiceWithSource(t)
		manual := domain.ManualJob{URL: "https://t.me/jobs/12", Title: "Go Developer", Description: "We hire."}
		first := addJob(t, jobService, manual)

		if _, err := jobService.Update(t.Context(), first.Job.ID, domain.JobUpdate{Status: "applied"}); err != nil {
			t.Fatalf("update: %v", err)
		}

		manual.Title = "Senior Go Developer"
		second := addJob(t, jobService, manual)

		if second.Created || second.Job.ID != first.Job.ID || second.Job.Title != "Go Developer" ||
			second.Job.Status != domain.StatusApplied {
			t.Fatalf("second = %+v, want the first job as it was", second)
		}
	})

	t.Run("a job that a search found is the same job when the user adds its link", func(t *testing.T) {
		t.Parallel()

		jobService, repository, _ := newServiceWithSource(t)
		found := domain.Job{
			Source: "fake", ExternalID: "7", URL: postingURL, Title: "Go Developer", Company: "Acme",
			Workplace: domain.WorkplaceRemote,
		}

		id, err := repository.Upsert(t.Context(), found, "{}")
		if err != nil {
			t.Fatalf("upsert: %v", err)
		}

		if added := addJob(t, jobService, domain.ManualJob{URL: postingURL}); added.Created || added.Job.ID != id {
			t.Fatalf("added = %+v, want job %d", added, id)
		}
	})

	t.Run(
		"a posting that the career page no longer has is saved by hand if the user gives a title",
		func(t *testing.T) {
			t.Parallel()

			jobService, _, _ := newServiceWithSource(t)
			gone := "https://careers.example.com/acme/jobs/8"

			added := addJob(t, jobService, domain.ManualJob{URL: gone, Title: "Go Developer"})
			if added.Job.Source != domain.ManualSource || added.Job.URL != gone {
				t.Fatalf("added = %+v", added)
			}

			_, err := jobService.Add(t.Context(), domain.ManualJob{URL: gone})
			if !errors.Is(err, sources.ErrNotFound) || !strings.Contains(err.Error(), "give its title") {
				t.Fatalf("err = %v, want ErrNotFound with a hint to give the title", err)
			}
		},
	)

	t.Run("a network error is returned and nothing is saved", func(t *testing.T) {
		t.Parallel()

		jobService, _, source := newServiceWithSource(t)
		source.Fail("acme", errors.New("connection reset"))

		_, err := jobService.Add(t.Context(), domain.ManualJob{URL: postingURL, Title: "Go Developer"})
		if err == nil || !strings.Contains(err.Error(), "connection reset") {
			t.Fatalf("err = %v, want the network error", err)
		}

		page, err := jobService.Matching(t.Context(), domain.JobFilter{})
		if err != nil || len(page.Jobs) != 0 {
			t.Fatalf("jobs = %+v, err = %v; want no jobs", page.Jobs, err)
		}
	})

	t.Run("wrong input names what is missing or the valid values", func(t *testing.T) {
		t.Parallel()

		jobService, _, _ := newServiceWithSource(t)

		tests := []struct {
			manual domain.ManualJob
			want   error
		}{
			{domain.ManualJob{Title: "Go Developer", Description: "We hire.", Workplace: "office"},
				domain.ErrUnknownWorkplace},
			{domain.ManualJob{Description: "We hire."}, domain.ErrNoJobTitle},
			{domain.ManualJob{Title: "Go Developer"}, domain.ErrNoJobText},
			{domain.ManualJob{Title: "Go Developer", URL: "mailto:jobs@acme.com"}, domain.ErrInvalidURL},
		}

		for _, tt := range tests {
			if _, err := jobService.Add(t.Context(), tt.manual); !errors.Is(err, tt.want) {
				t.Errorf("%+v: err = %v, want %v", tt.manual, err, tt.want)
			}
		}
	})
}
