// SPDX-License-Identifier: AGPL-3.0-only

package repositories_test

import (
	"errors"
	"log/slog"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/hirerelay/hirerelay/internal/db"
	"github.com/hirerelay/hirerelay/internal/domain"
	"github.com/hirerelay/hirerelay/internal/repositories"
)

var postedAt = time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC)

func newRepository(t *testing.T) *repositories.JobRepository {
	t.Helper()

	dbPath := filepath.Join(t.TempDir(), "hirerelay.db")

	database, err := db.Open(t.Context(), slog.New(slog.DiscardHandler), dbPath)
	if err != nil {
		t.Fatalf("open database: %v", err)
	}

	t.Cleanup(func() {
		if err := database.Close(); err != nil {
			t.Errorf("close database: %v", err)
		}
	})

	return repositories.NewJobRepository(database.Pool())
}

func posting(externalID, title string) domain.Job {
	return domain.Job{
		Source:      "greenhouse",
		ExternalID:  externalID,
		URL:         "https://boards.example.com/acme/jobs/" + externalID,
		Title:       title,
		Company:     "Acme",
		Location:    "Limassol, Cyprus",
		Workplace:   domain.WorkplaceHybrid,
		Description: "We build tools for shipping companies.",
		PostedAt:    postedAt,
	}
}

func upsert(t *testing.T, repository *repositories.JobRepository, job domain.Job) int64 {
	t.Helper()

	id, err := repository.Upsert(t.Context(), job, `{"id":"`+job.ExternalID+`"}`)
	if err != nil {
		t.Fatalf("upsert %s: %v", job.ExternalID, err)
	}

	return id
}

func byID(t *testing.T, repository *repositories.JobRepository, id int64) domain.Job {
	t.Helper()

	job, err := repository.ByID(t.Context(), id)
	if err != nil {
		t.Fatalf("job %d: %v", id, err)
	}

	return job
}

func matching(t *testing.T, repository *repositories.JobRepository, filter domain.JobFilter) []int64 {
	t.Helper()

	if filter.Limit == 0 {
		filter.Limit = 100
	}

	found, err := repository.Matching(t.Context(), filter)
	if err != nil {
		t.Fatalf("jobs matching %+v: %v", filter, err)
	}

	ids := make([]int64, len(found))
	for i, job := range found {
		ids[i] = job.ID
	}

	return ids
}

func update(t *testing.T, repository *repositories.JobRepository, id int64, jobUpdate domain.JobUpdate) {
	t.Helper()

	if err := repository.Update(t.Context(), id, jobUpdate); err != nil {
		t.Fatalf("update job %d with %+v: %v", id, jobUpdate, err)
	}
}

func checkRecent(t *testing.T, name string, got time.Time) {
	t.Helper()

	if age := time.Since(got); age < -time.Second || age > time.Minute {
		t.Errorf("%s = %v, want the current time", name, got)
	}
}

func TestJobRepository_Upsert(t *testing.T) {
	t.Parallel()

	t.Run("adds a new job with status new, keeps every field and records when", func(t *testing.T) {
		t.Parallel()

		repository := newRepository(t)
		job := posting("101", "Go Developer")

		got := byID(t, repository, upsert(t, repository, job))

		checkRecent(t, "first seen", got.FirstSeenAt)

		if !got.LastSeenAt.Equal(got.FirstSeenAt) || !got.StatusChangedAt.Equal(got.FirstSeenAt) {
			t.Errorf("last seen %v and status changed %v, want both at first seen %v",
				got.LastSeenAt, got.StatusChangedAt, got.FirstSeenAt)
		}

		want := job
		want.ID = got.ID
		want.Status = domain.StatusNew
		want.FirstSeenAt, want.LastSeenAt, want.StatusChangedAt = got.FirstSeenAt, got.LastSeenAt, got.StatusChangedAt

		if got != want {
			t.Fatalf("job =\n%+v\nwant\n%+v", got, want)
		}
	})

	t.Run("updates the posting of a known job and keeps its status and first sighting", func(t *testing.T) {
		t.Parallel()

		repository := newRepository(t)
		job := posting("101", "Go Developer")
		id := upsert(t, repository, job)
		update(t, repository, id, domain.JobUpdate{Status: domain.StatusApplied})
		before := byID(t, repository, id)

		time.Sleep(5 * time.Millisecond)

		job.Title = "Senior Go Developer"
		if again := upsert(t, repository, job); again != id {
			t.Fatalf("second upsert returned ID %d, want %d", again, id)
		}

		got := byID(t, repository, id)
		if got.Title != job.Title || got.Status != domain.StatusApplied || !got.FirstSeenAt.Equal(before.FirstSeenAt) {
			t.Errorf("job = %+v, want the new title, status applied and first seen %v", got, before.FirstSeenAt)
		}

		if !got.LastSeenAt.After(before.LastSeenAt) {
			t.Errorf("last seen = %v, want later than %v", got.LastSeenAt, before.LastSeenAt)
		}
	})

	t.Run("keeps jobs with the same external ID from different sources apart", func(t *testing.T) {
		t.Parallel()

		repository := newRepository(t)
		greenhouse := posting("101", "Go Developer")
		lever := greenhouse
		lever.Source = "lever"

		if upsert(t, repository, greenhouse) == upsert(t, repository, lever) {
			t.Fatal("two sources share one job")
		}
	})
}

func TestJobRepository_Matching(t *testing.T) {
	t.Parallel()

	t.Run("returns the newest jobs first", func(t *testing.T) {
		t.Parallel()

		repository := newRepository(t)
		older := upsert(t, repository, posting("1", "Backend Developer"))
		newer := upsert(t, repository, posting("2", "Data Engineer"))

		got := matching(t, repository, domain.JobFilter{Statuses: domain.JobStatuses()})
		if want := []int64{newer, older}; !slices.Equal(got, want) {
			t.Fatalf("IDs = %v, want %v", got, want)
		}
	})

	t.Run("returns only the asked statuses", func(t *testing.T) {
		t.Parallel()

		repository := newRepository(t)
		upsert(t, repository, posting("1", "Backend Developer"))
		applied := upsert(t, repository, posting("2", "Data Engineer"))
		update(t, repository, applied, domain.JobUpdate{Status: domain.StatusApplied})

		filter := domain.JobFilter{Statuses: []domain.JobStatus{domain.StatusApplied, domain.StatusOffer}}
		got := matching(t, repository, filter)
		if want := []int64{applied}; !slices.Equal(got, want) {
			t.Fatalf("IDs = %v, want %v", got, want)
		}
	})

	t.Run("applies the limit and the offset", func(t *testing.T) {
		t.Parallel()

		repository := newRepository(t)
		var ids []int64
		for _, title := range []string{"A", "B", "C", "D"} {
			ids = append(ids, upsert(t, repository, posting(title, title)))
		}

		got := matching(t, repository, domain.JobFilter{Statuses: domain.JobStatuses(), Limit: 2, Offset: 1})
		if want := []int64{ids[2], ids[1]}; !slices.Equal(got, want) {
			t.Fatalf("IDs = %v, want %v", got, want)
		}
	})

	t.Run("finds jobs by words in the title, company, location or description", func(t *testing.T) {
		t.Parallel()

		repository := newRepository(t)
		developer := posting("1", "Développeur Go")
		developer.Location = "Paris"
		engineer := posting("2", "Data Engineer")
		engineer.Company = "Globex"
		engineer.Description = "Kafka and Spark pipelines."
		developerID := upsert(t, repository, developer)
		engineerID := upsert(t, repository, engineer)

		for text, want := range map[string][]int64{
			"developpeur":  {developerID},
			"DÉVELOPPEUR":  {developerID},
			"globex":       {engineerID},
			"paris":        {developerID},
			"kafka":        {engineerID},
			"go paris":     {developerID},
			"go kafka":     {},
			"nothing like": {},
		} {
			got := matching(t, repository, domain.JobFilter{Statuses: domain.JobStatuses(), Query: text})
			if !slices.Equal(got, want) {
				t.Errorf("text %q: IDs = %v, want %v", text, got, want)
			}
		}
	})

	t.Run("search returns only the asked statuses", func(t *testing.T) {
		t.Parallel()

		repository := newRepository(t)
		upsert(t, repository, posting("1", "Go Developer"))
		dismissed := upsert(t, repository, posting("2", "Go Engineer"))
		update(t, repository, dismissed, domain.JobUpdate{Status: domain.StatusDismissed})

		filter := domain.JobFilter{Statuses: []domain.JobStatus{domain.StatusDismissed}, Query: "go"}
		got := matching(t, repository, filter)
		if want := []int64{dismissed}; !slices.Equal(got, want) {
			t.Fatalf("IDs = %v, want %v", got, want)
		}
	})

	t.Run("treats search syntax in the text as plain words", func(t *testing.T) {
		t.Parallel()

		repository := newRepository(t)
		id := upsert(t, repository, posting("1", "C++ Developer"))

		for _, text := range []string{`c++`, `"developer`, `NEAR(c`, `title:c`, `AND`, `*`, `c OR`, `-c`} {
			filter := domain.JobFilter{Statuses: domain.JobStatuses(), Query: text, Limit: 10}
			if _, err := repository.Matching(t.Context(), filter); err != nil {
				t.Errorf("text %q: %v", text, err)
			}
		}

		filter := domain.JobFilter{Statuses: domain.JobStatuses(), Query: `"developer`}
		if got := matching(t, repository, filter); !slices.Equal(got, []int64{id}) {
			t.Errorf(`text "developer: IDs = %v, want [%d]`, got, id)
		}
	})
}

func TestJobRepository_ByID(t *testing.T) {
	t.Parallel()

	_, err := newRepository(t).ByID(t.Context(), 42)
	if !errors.Is(err, repositories.ErrNotFound) {
		t.Fatalf("err = %v, want ErrNotFound", err)
	}
}

func TestJobRepository_Update(t *testing.T) {
	t.Parallel()

	t.Run("changes the status and records the change at the same time", func(t *testing.T) {
		t.Parallel()

		repository := newRepository(t)
		id := upsert(t, repository, posting("1", "Go Developer"))

		update(t, repository, id, domain.JobUpdate{Status: domain.StatusShortlisted})

		job := byID(t, repository, id)
		if job.Status != domain.StatusShortlisted {
			t.Fatalf("status = %s, want shortlisted", job.Status)
		}

		checkRecent(t, "status changed", job.StatusChangedAt)

		history, err := repository.StatusChanges(t.Context(), id)
		if err != nil {
			t.Fatalf("status changes: %v", err)
		}

		want := []domain.StatusChange{
			{From: domain.StatusNew, To: domain.StatusShortlisted, ChangedAt: job.StatusChangedAt},
		}
		if !slices.Equal(history, want) {
			t.Fatalf("history = %+v, want %+v", history, want)
		}
	})

	t.Run("ignores a change to the same status", func(t *testing.T) {
		t.Parallel()

		repository := newRepository(t)
		id := upsert(t, repository, posting("1", "Go Developer"))
		before := byID(t, repository, id)

		update(t, repository, id, domain.JobUpdate{Status: domain.StatusNew})

		if job := byID(t, repository, id); !job.StatusChangedAt.Equal(before.StatusChangedAt) {
			t.Errorf("status changed at %v, want %v", job.StatusChangedAt, before.StatusChangedAt)
		}

		if history, err := repository.StatusChanges(t.Context(), id); err != nil || len(history) != 0 {
			t.Fatalf("history = %+v, %v; want no changes", history, err)
		}
	})

	t.Run("adds notes in the order they were written", func(t *testing.T) {
		t.Parallel()

		repository := newRepository(t)
		id := upsert(t, repository, posting("1", "Go Developer"))

		update(t, repository, id, domain.JobUpdate{Note: "Recruiter: Anna"})
		update(t, repository, id, domain.JobUpdate{Note: "Call on Monday"})

		notes, err := repository.Notes(t.Context(), id)
		if err != nil {
			t.Fatalf("notes: %v", err)
		}

		if len(notes) != 2 || notes[0].ID == 0 ||
			notes[0].Body != "Recruiter: Anna" || notes[1].Body != "Call on Monday" {
			t.Fatalf("notes = %+v", notes)
		}

		checkRecent(t, "note created", notes[0].CreatedAt)
	})

	t.Run("reports a missing job and writes nothing", func(t *testing.T) {
		t.Parallel()

		repository := newRepository(t)

		err := repository.Update(t.Context(), 42, domain.JobUpdate{Status: domain.StatusApplied, Note: "x"})
		if !errors.Is(err, repositories.ErrNotFound) {
			t.Fatalf("err = %v, want ErrNotFound", err)
		}

		if notes, err := repository.Notes(t.Context(), 42); err != nil || len(notes) != 0 {
			t.Fatalf("notes = %+v, %v; want none", notes, err)
		}
	})
}
