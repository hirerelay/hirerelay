// SPDX-License-Identifier: AGPL-3.0-only

package services_test

import (
	"errors"
	"fmt"
	"testing"

	"github.com/hirerelay/hirerelay/internal/domain"
	"github.com/hirerelay/hirerelay/internal/repositories"
	"github.com/hirerelay/hirerelay/internal/services"
	"github.com/hirerelay/hirerelay/internal/testsupport"
)

func newService(t *testing.T) (*services.JobService, *repositories.JobRepository) {
	t.Helper()

	database := testsupport.OpenDatabase(t)
	repository := repositories.NewJobRepository(database)

	return services.NewJobService(repository), repository
}

func addJobs(t *testing.T, repository *repositories.JobRepository, count int) []int64 {
	t.Helper()

	ids := make([]int64, count)
	for i := range ids {
		job := domain.Job{
			Source:     "greenhouse",
			ExternalID: fmt.Sprint(i),
			URL:        fmt.Sprintf("https://careers.example.com/acme/jobs/%d", i),
			Title:      fmt.Sprintf("Go Developer %d", i),
			Company:    "Acme",
			Workplace:  domain.WorkplaceRemote,
		}

		id, err := repository.Upsert(t.Context(), job, "{}")
		if err != nil {
			t.Fatalf("upsert: %v", err)
		}

		ids[i] = id
	}

	return ids
}

func TestJobs_List(t *testing.T) {
	t.Parallel()

	t.Run("hides dismissed jobs unless they are asked for", func(t *testing.T) {
		t.Parallel()

		jobService, repository := newService(t)
		ids := addJobs(t, repository, 2)
		dismissed := ids[1]

		_, err := jobService.Update(t.Context(), dismissed, domain.JobUpdate{Status: domain.StatusDismissed})
		if err != nil {
			t.Fatalf("dismiss: %v", err)
		}

		page, err := jobService.Matching(t.Context(), domain.JobFilter{})
		if err != nil {
			t.Fatalf("list: %v", err)
		}

		if len(page.Jobs) != 1 || page.Jobs[0].ID != ids[0] {
			t.Fatalf("default list = %+v, want only job %d", page.Jobs, ids[0])
		}

		onlyDismissed := domain.JobFilter{Statuses: []domain.JobStatus{domain.StatusDismissed}}
		page, err = jobService.Matching(t.Context(), onlyDismissed)
		if err != nil {
			t.Fatalf("list dismissed: %v", err)
		}

		if len(page.Jobs) != 1 || page.Jobs[0].ID != dismissed {
			t.Fatalf("dismissed list = %+v, want only job %d", page.Jobs, dismissed)
		}
	})

	t.Run("tells where the next page starts", func(t *testing.T) {
		t.Parallel()

		jobService, repository := newService(t)
		addJobs(t, repository, 3)

		first, err := jobService.Matching(t.Context(), domain.JobFilter{Limit: 2})
		if err != nil {
			t.Fatalf("first page: %v", err)
		}

		if len(first.Jobs) != 2 || !first.HasMore || first.NextOffset != 2 {
			t.Fatalf("first page: %d jobs, has more %t, next offset %d; want 2, true, 2",
				len(first.Jobs), first.HasMore, first.NextOffset)
		}

		last, err := jobService.Matching(t.Context(), domain.JobFilter{Limit: 2, Offset: first.NextOffset})
		if err != nil {
			t.Fatalf("last page: %v", err)
		}

		if len(last.Jobs) != 1 || last.HasMore || last.NextOffset != 0 {
			t.Fatalf("last page: %d jobs, has more %t, next offset %d; want 1, false, 0",
				len(last.Jobs), last.HasMore, last.NextOffset)
		}
	})

	t.Run("gives 20 jobs by default and never more than 100", func(t *testing.T) {
		t.Parallel()

		jobService, repository := newService(t)
		addJobs(t, repository, services.MaxJobPageSize+1)

		for limit, want := range map[int]int{0: services.DefaultJobPageSize, 1000: services.MaxJobPageSize} {
			page, err := jobService.Matching(t.Context(), domain.JobFilter{Limit: limit})
			if err != nil {
				t.Fatalf("list with limit %d: %v", limit, err)
			}

			if len(page.Jobs) != want || !page.HasMore {
				t.Errorf("limit %d: %d jobs, has more %t; want %d, true", limit, len(page.Jobs), page.HasMore, want)
			}
		}
	})

	t.Run("lists and counts on all pages only the active jobs that meet the criteria", func(t *testing.T) {
		t.Parallel()

		jobService, repository := newService(t)
		ids := addJobs(t, repository, 4)

		_, err := jobService.Update(t.Context(), ids[1], domain.JobUpdate{Status: domain.StatusDismissed})
		if err != nil {
			t.Fatalf("dismiss: %v", err)
		}

		filter := domain.JobFilter{Criteria: domain.JobCriteria{Exclusions: []string{"3"}}, Limit: 1}

		page, err := jobService.Matching(t.Context(), filter)
		if err != nil || len(page.Jobs) != 1 || page.Jobs[0].ID != ids[2] || !page.HasMore {
			t.Fatalf("Matching = %+v, %v; want job %d and more", page, err, ids[2])
		}

		count, err := jobService.Count(t.Context(), filter)
		if err != nil || count != 2 {
			t.Fatalf("Count = %d, %v; want 2", count, err)
		}
	})
}

func TestJobs_Update(t *testing.T) {
	t.Parallel()

	t.Run("returns the job with the new status, the history and the trimmed note", func(t *testing.T) {
		t.Parallel()

		jobService, repository := newService(t)
		id := addJobs(t, repository, 1)[0]

		update := domain.JobUpdate{Status: domain.StatusApplied, Note: " Sent CV "}
		details, err := jobService.Update(t.Context(), id, update)
		if err != nil {
			t.Fatalf("update: %v", err)
		}

		if details.Job.Status != domain.StatusApplied {
			t.Errorf("status = %s, want applied", details.Job.Status)
		}

		if len(details.History) != 1 || details.History[0].To != domain.StatusApplied ||
			!details.History[0].ChangedAt.Equal(details.Job.StatusChangedAt) {
			t.Errorf("history = %+v, want one change to applied at %v", details.History, details.Job.StatusChangedAt)
		}

		if len(details.Notes) != 1 || details.Notes[0].Body != "Sent CV" {
			t.Errorf("notes = %+v, want one trimmed note", details.Notes)
		}
	})

	t.Run("refuses an update that changes nothing", func(t *testing.T) {
		t.Parallel()

		jobService, repository := newService(t)
		id := addJobs(t, repository, 1)[0]

		for _, update := range []domain.JobUpdate{{}, {Note: "  \n "}} {
			if _, err := jobService.Update(t.Context(), id, update); !errors.Is(err, services.ErrNothingToUpdate) {
				t.Errorf("update %+v: err = %v, want ErrNothingToUpdate", update, err)
			}
		}
	})

	t.Run("refuses a status that does not exist", func(t *testing.T) {
		t.Parallel()

		jobService, repository := newService(t)
		id := addJobs(t, repository, 1)[0]

		_, err := jobService.Update(t.Context(), id, domain.JobUpdate{Status: "closed"})
		if !errors.Is(err, domain.ErrUnknownStatus) {
			t.Fatalf("err = %v, want ErrUnknownStatus", err)
		}
	})

	t.Run("reports a missing job", func(t *testing.T) {
		t.Parallel()

		jobService, _ := newService(t)

		_, err := jobService.Update(t.Context(), 42, domain.JobUpdate{Note: "x"})
		if !errors.Is(err, repositories.ErrNotFound) {
			t.Fatalf("err = %v, want ErrNotFound", err)
		}
	})
}

func TestJobs_SearchSummaries(t *testing.T) {
	t.Parallel()

	t.Run("counts only the new jobs of each search, in the order of the searches", func(t *testing.T) {
		t.Parallel()

		jobService, repository := newService(t)
		ids := addJobs(t, repository, 3)

		_, err := jobService.Update(t.Context(), ids[0], domain.JobUpdate{Status: domain.StatusApplied})
		if err != nil {
			t.Fatalf("apply: %v", err)
		}

		searches := []domain.SavedSearch{
			{Name: "without 2", Criteria: domain.JobCriteria{Exclusions: []string{"2"}}},
			{Name: "go", Criteria: domain.JobCriteria{Titles: []string{"go developer"}}},
		}

		summaries, err := jobService.SearchSummaries(t.Context(), searches)
		if err != nil || len(summaries) != 2 {
			t.Fatalf("SearchSummaries = %+v, %v; want 2 summaries", summaries, err)
		}

		if summaries[0].Search.Name != "without 2" || summaries[0].New != 1 ||
			summaries[1].Search.Name != "go" || summaries[1].New != 2 {
			t.Errorf("SearchSummaries = %+v; want without 2 with 1 new, then go with 2 new", summaries)
		}
	})
}

func TestJobs_Add(t *testing.T) {
	t.Parallel()

	t.Run("saves the job, and the same job again changes nothing", func(t *testing.T) {
		t.Parallel()

		jobService, _ := newService(t)
		job := domain.Job{
			Source: "greenhouse", ExternalID: "7", URL: "https://careers.example.com/acme/jobs/7",
			Title: "Go Developer", Company: "Acme", Workplace: domain.WorkplaceRemote,
		}

		first, err := jobService.Add(t.Context(), domain.FetchedJob{Job: job, Payload: "{}"})
		if err != nil || !first.Created || first.Job.ID == 0 || first.Job.Status != domain.StatusNew {
			t.Fatalf("first Add = %+v, %v; want a new job", first, err)
		}

		job.Title = "Senior Go Developer"

		second, err := jobService.Add(t.Context(), domain.FetchedJob{Job: job, Payload: "{}"})
		if err != nil || second.Created || second.Job.ID != first.Job.ID || second.Job.Title != "Go Developer" {
			t.Fatalf("second Add = %+v, %v; want the first job as it was", second, err)
		}
	})
}

func TestJobs_SaveFound(t *testing.T) {
	t.Parallel()

	jobService, _ := newService(t)
	found := func(title string) []domain.FetchedJob {
		job := domain.Job{
			Source: "remotive", ExternalID: "9", URL: "https://remotive.example.com/jobs/9",
			Title: title, Company: "Initech", Workplace: domain.WorkplaceRemote,
		}

		return []domain.FetchedJob{{Job: job, Payload: "{}"}}
	}

	if newJobs, err := jobService.SaveFound(t.Context(), found("Go Developer")); err != nil || newJobs != 1 {
		t.Fatalf("first save: new jobs = %d, err = %v; want 1", newJobs, err)
	}

	if newJobs, err := jobService.SaveFound(t.Context(), found("Senior Go Developer")); err != nil || newJobs != 0 {
		t.Fatalf("second save: new jobs = %d, err = %v; want 0", newJobs, err)
	}

	page, err := jobService.Matching(t.Context(), domain.JobFilter{})
	if err != nil || len(page.Jobs) != 1 || page.Jobs[0].Title != "Senior Go Developer" {
		t.Fatalf("jobs = %+v, err = %v; want one job with the new title", page.Jobs, err)
	}
}
