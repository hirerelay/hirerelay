// SPDX-License-Identifier: AGPL-3.0-only

package repositories_test

import (
	"errors"
	"log/slog"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/hirerelay/hirerelay/internal/db"
	"github.com/hirerelay/hirerelay/internal/domain"
	"github.com/hirerelay/hirerelay/internal/repositories"
)

var postedAt = time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC)

func newRepository(t *testing.T) *repositories.JobRepository {
	t.Helper()

	return repositories.NewJobRepository(openDatabase(t))
}

func openDatabase(t *testing.T) *db.Database {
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

	return database
}

func posting(externalID, title string) domain.Job {
	return domain.Job{
		Source:      "greenhouse",
		ExternalID:  externalID,
		URL:         "https://careers.example.com/acme/jobs/" + externalID,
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

func TestJobRepository_Matching_criteria(t *testing.T) {
	t.Parallel()

	matchingCriteria := func(
		t *testing.T, repository *repositories.JobRepository, filter domain.JobFilter, criteria domain.JobCriteria,
	) []int64 {
		t.Helper()

		filter.Criteria = criteria

		found, err := repository.Matching(t.Context(), filter)
		if err != nil {
			t.Fatalf("jobs matching %+v: %v", criteria, err)
		}

		ids := make([]int64, len(found))
		for i, job := range found {
			ids[i] = job.ID
		}

		return ids
	}

	allJobs := domain.JobFilter{Statuses: domain.JobStatuses(), Limit: 100}

	t.Run("returns only the jobs that meet the criteria, newest first", func(t *testing.T) {
		t.Parallel()

		repository := newRepository(t)
		manager := upsert(t, repository, posting("1", "Product Manager"))
		upsert(t, repository, posting("2", "Data Engineer"))
		owner := upsert(t, repository, posting("3", "Product Owner"))
		upsert(t, repository, posting("4", "Product Intern"))

		criteria := domain.JobCriteria{Keywords: []string{"product"}, Exclusions: []string{"intern"}}
		got := matchingCriteria(t, repository, allJobs, criteria)
		if want := []int64{owner, manager}; !slices.Equal(got, want) {
			t.Fatalf("IDs = %v, want %v", got, want)
		}
	})

	t.Run("applies the limit and the offset to the jobs that meet the criteria", func(t *testing.T) {
		t.Parallel()

		repository := newRepository(t)
		var products []int64
		for i, title := range []string{"Product A", "Designer", "Product B", "Product C", "Designer", "Product D"} {
			id := upsert(t, repository, posting(strconv.Itoa(i), title))
			if strings.HasPrefix(title, "Product") {
				products = append(products, id)
			}
		}

		filter := domain.JobFilter{Statuses: domain.JobStatuses(), Limit: 2, Offset: 1}
		criteria := domain.JobCriteria{Keywords: []string{"product"}}
		got := matchingCriteria(t, repository, filter, criteria)
		if want := []int64{products[2], products[1]}; !slices.Equal(got, want) {
			t.Fatalf("IDs = %v, want %v", got, want)
		}

		filter.Criteria = criteria

		count, err := repository.CountMatching(t.Context(), filter)
		if err != nil || count != len(products) {
			t.Fatalf("CountMatching = %d, %v; want %d", count, err, len(products))
		}
	})

	t.Run("posted within counts from the posting date or, without one, from the first sight", func(t *testing.T) {
		t.Parallel()

		repository := newRepository(t)
		recent := posting("1", "Recent")
		recent.PostedAt = time.Now().AddDate(0, 0, -3)
		old := posting("2", "Old")
		old.PostedAt = time.Now().AddDate(0, 0, -30)
		undated := posting("3", "Undated")
		undated.PostedAt = time.Time{}
		recentID := upsert(t, repository, recent)
		upsert(t, repository, old)
		undatedID := upsert(t, repository, undated)

		got := matchingCriteria(t, repository, allJobs, domain.JobCriteria{PostedWithinDays: 14})
		if want := []int64{undatedID, recentID}; !slices.Equal(got, want) {
			t.Fatalf("IDs = %v, want %v", got, want)
		}
	})

	t.Run("criteria and a query apply together", func(t *testing.T) {
		t.Parallel()

		repository := newRepository(t)
		cyprus := upsert(t, repository, posting("1", "Go Developer"))
		berlin := posting("2", "Go Developer")
		berlin.Location = "Berlin, Germany"
		upsert(t, repository, berlin)
		upsert(t, repository, posting("3", "Rust Developer"))

		filter := domain.JobFilter{Statuses: domain.JobStatuses(), Query: "go", Limit: 100}
		got := matchingCriteria(t, repository, filter, domain.JobCriteria{Locations: []string{"Cyprus"}})
		if want := []int64{cyprus}; !slices.Equal(got, want) {
			t.Fatalf("IDs = %v, want %v", got, want)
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

func TestJobRepository_ByIDs(t *testing.T) {
	t.Parallel()

	repository := newRepository(t)
	first := upsert(t, repository, posting("1", "Backend engineer"))
	second := upsert(t, repository, posting("2", "Designer"))
	upsert(t, repository, posting("3", "Manager"))

	jobs, err := repository.ByIDs(t.Context(), []int64{first, second, 99})
	if err != nil {
		t.Fatalf("ByIDs: %v", err)
	}

	if len(jobs) != 2 || jobs[first].Title != "Backend engineer" || jobs[second].Title != "Designer" {
		t.Fatalf("ByIDs = %+v, want the two jobs that exist", jobs)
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

func fetchedJobs(jobs ...domain.Job) []domain.FetchedJob {
	fetched := make([]domain.FetchedJob, len(jobs))
	for i, job := range jobs {
		fetched[i] = domain.FetchedJob{Job: job, Payload: `{"id":` + job.ExternalID + `}`}
	}

	return fetched
}

func syncCareerPage(
	t *testing.T, repository *repositories.JobRepository, careerPageID int64, fetched []domain.FetchedJob,
) domain.CareerPageSync {
	t.Helper()

	sync, err := repository.SyncCareerPage(t.Context(), careerPageID, fetched)
	if err != nil {
		t.Fatalf("sync career page %d: %v", careerPageID, err)
	}

	return sync
}

func idOf(t *testing.T, repository *repositories.JobRepository, externalID string) int64 {
	t.Helper()

	for _, id := range matching(t, repository, domain.JobFilter{Statuses: domain.JobStatuses()}) {
		if byID(t, repository, id).ExternalID == externalID {
			return id
		}
	}

	t.Fatalf("no job with external ID %s", externalID)

	return 0
}

func TestJobRepository_UpsertAll(t *testing.T) {
	t.Parallel()

	t.Run("saves the jobs and counts the new ones", func(t *testing.T) {
		t.Parallel()

		repository := newRepository(t)
		upsert(t, repository, posting("1", "Go developer"))

		newJobs, err := repository.UpsertAll(
			t.Context(),
			fetchedJobs(posting("1", "Senior Go developer"), posting("2", "Designer")),
		)
		if err != nil || newJobs != 1 {
			t.Fatalf("new jobs = %d, err = %v; want 1", newJobs, err)
		}

		if got := byID(t, repository, idOf(t, repository, "1")); got.Title != "Senior Go developer" {
			t.Errorf("known job = %+v, want the new title", got)
		}
	})

	t.Run("a job of a career page stays a job of the career page", func(t *testing.T) {
		t.Parallel()

		database := openDatabase(t)
		jobs := repositories.NewJobRepository(database)
		careerPage := addCareerPage(t, repositories.NewCareerPageRepository(database), "acme", "Acme")
		syncCareerPage(t, jobs, careerPage.ID, fetchedJobs(posting("1", "Go developer"), posting("2", "Designer")))

		if _, err := jobs.UpsertAll(t.Context(), fetchedJobs(posting("1", "Go developer"))); err != nil {
			t.Fatalf("upsert all: %v", err)
		}

		if got := syncCareerPage(t, jobs, careerPage.ID, fetchedJobs(posting("2", "Designer"))); got.Closed != 1 {
			t.Fatalf("sync = %+v, want the job closed as a job of the career page", got)
		}
	})
}

func TestJobRepository_SyncCareerPage(t *testing.T) {
	t.Parallel()

	newRepositories := func(t *testing.T) (*repositories.JobRepository, *repositories.CareerPageRepository) {
		t.Helper()

		database := openDatabase(t)

		return repositories.NewJobRepository(database), repositories.NewCareerPageRepository(database)
	}

	t.Run("the first fetch saves every job as new", func(t *testing.T) {
		t.Parallel()

		jobs, careerPages := newRepositories(t)
		careerPage := addCareerPage(t, careerPages, "acme", "Acme")

		got := syncCareerPage(
			t,
			jobs,
			careerPage.ID,
			fetchedJobs(posting("1", "Go developer"), posting("2", "Designer")),
		)
		if want := (domain.CareerPageSync{Found: 2, New: 2}); got != want {
			t.Fatalf("sync = %+v, want %+v", got, want)
		}

		if job := byID(t, jobs, idOf(t, jobs, "1")); job.Title != "Go developer" || job.Closed() {
			t.Fatalf("job = %+v", job)
		}
	})

	t.Run("a job that the fetch has twice is new once", func(t *testing.T) {
		t.Parallel()

		jobs, careerPages := newRepositories(t)
		careerPage := addCareerPage(t, careerPages, "acme", "Acme")

		got := syncCareerPage(
			t,
			jobs,
			careerPage.ID,
			fetchedJobs(posting("1", "Go developer"), posting("1", "Go developer")),
		)
		if want := (domain.CareerPageSync{Found: 2, New: 1}); got != want {
			t.Fatalf("sync = %+v, want %+v", got, want)
		}
	})

	t.Run("a job that the database refuses is named in the error and the fetch saves nothing", func(t *testing.T) {
		t.Parallel()

		jobs, careerPages := newRepositories(t)
		careerPage := addCareerPage(t, careerPages, "acme", "Acme")

		refused := posting("2", "Designer")
		refused.Workplace = "elsewhere"

		_, err := jobs.SyncCareerPage(t.Context(), careerPage.ID, fetchedJobs(posting("1", "Go developer"), refused))
		if err == nil || !strings.Contains(err.Error(), "greenhouse/2") {
			t.Fatalf("err = %v, want an error that names greenhouse/2", err)
		}

		got := syncCareerPage(t, jobs, careerPage.ID, fetchedJobs(posting("1", "Go developer")))
		if want := (domain.CareerPageSync{Found: 1, New: 1}); got != want {
			t.Fatalf("sync after the failed fetch = %+v, want %+v", got, want)
		}
	})

	t.Run("a job missing from the next fetch is closed and a returning job opens again", func(t *testing.T) {
		t.Parallel()

		jobs, careerPages := newRepositories(t)
		careerPage := addCareerPage(t, careerPages, "acme", "Acme")
		syncCareerPage(t, jobs, careerPage.ID, fetchedJobs(posting("1", "Go developer"), posting("2", "Designer")))

		got := syncCareerPage(t, jobs, careerPage.ID, fetchedJobs(posting("2", "Designer"), posting("3", "Tester")))
		if want := (domain.CareerPageSync{Found: 2, New: 1, Closed: 1}); got != want {
			t.Fatalf("second sync = %+v, want %+v", got, want)
		}

		closed := byID(t, jobs, idOf(t, jobs, "1"))
		if !closed.Closed() {
			t.Fatalf("job 1 is open after it left the career page: %+v", closed)
		}

		checkRecent(t, "closed at", closed.ClosedAt)

		got = syncCareerPage(
			t,
			jobs,
			careerPage.ID,
			fetchedJobs(posting("1", "Go developer"), posting("2", "Designer")),
		)
		if want := (domain.CareerPageSync{Found: 2, Closed: 1}); got != want {
			t.Fatalf("third sync = %+v, want %+v", got, want)
		}

		if byID(t, jobs, idOf(t, jobs, "1")).Closed() {
			t.Fatal("job 1 is still closed after it came back")
		}
	})

	t.Run("an empty fetch closes every open job of the career page", func(t *testing.T) {
		t.Parallel()

		jobs, careerPages := newRepositories(t)
		careerPage := addCareerPage(t, careerPages, "acme", "Acme")
		syncCareerPage(t, jobs, careerPage.ID, fetchedJobs(posting("1", "Go developer"), posting("2", "Designer")))

		if got := syncCareerPage(t, jobs, careerPage.ID, nil); got != (domain.CareerPageSync{Closed: 2}) {
			t.Fatalf("sync = %+v, want two closed", got)
		}
	})

	t.Run("a fetch closes only the jobs of its own career page", func(t *testing.T) {
		t.Parallel()

		jobs, careerPages := newRepositories(t)
		acme := addCareerPage(t, careerPages, "acme", "Acme")
		zeta := addCareerPage(t, careerPages, "zeta", "Zeta")
		syncCareerPage(t, jobs, acme.ID, fetchedJobs(posting("1", "Go developer")))
		syncCareerPage(t, jobs, zeta.ID, fetchedJobs(posting("2", "Designer")))
		manual := upsert(t, jobs, posting("3", "Tester"))

		syncCareerPage(t, jobs, acme.ID, nil)

		if byID(t, jobs, idOf(t, jobs, "2")).Closed() || byID(t, jobs, manual).Closed() {
			t.Fatal("a fetch of one career page closed a job of another career page or a job without a career page")
		}
	})

	t.Run("a fetch keeps the status and the notes of a job", func(t *testing.T) {
		t.Parallel()

		jobs, careerPages := newRepositories(t)
		careerPage := addCareerPage(t, careerPages, "acme", "Acme")
		syncCareerPage(t, jobs, careerPage.ID, fetchedJobs(posting("1", "Go developer")))
		id := idOf(t, jobs, "1")
		update(t, jobs, id, domain.JobUpdate{Status: domain.StatusApplied, Note: "Sent CV"})

		syncCareerPage(t, jobs, careerPage.ID, fetchedJobs(posting("1", "Senior Go developer")))

		job := byID(t, jobs, id)
		if job.Status != domain.StatusApplied || job.Title != "Senior Go developer" {
			t.Fatalf("job = %+v", job)
		}
	})
}

func TestJobRepository_Add(t *testing.T) {
	t.Parallel()

	t.Run("saves a new job with status new", func(t *testing.T) {
		t.Parallel()

		repository := newRepository(t)

		id, created, err := repository.Add(t.Context(), posting("101", "Go Developer"), `{"id":101}`)
		if err != nil || !created {
			t.Fatalf("add: created = %v, err = %v", created, err)
		}

		if got := byID(t, repository, id); got.Title != "Go Developer" || got.Status != domain.StatusNew {
			t.Fatalf("job = %+v", got)
		}
	})

	t.Run("a job that is there already does not change", func(t *testing.T) {
		t.Parallel()

		repository := newRepository(t)
		first := upsert(t, repository, posting("101", "Go Developer"))

		if err := repository.Update(t.Context(), first, domain.JobUpdate{Status: domain.StatusApplied}); err != nil {
			t.Fatalf("update: %v", err)
		}

		id, created, err := repository.Add(t.Context(), posting("101", "Another Title"), "{}")
		if err != nil || created || id != first {
			t.Fatalf("add: id = %d, created = %v, err = %v; want %d, false", id, created, err, first)
		}

		if got := byID(t, repository, id); got.Title != "Go Developer" || got.Status != domain.StatusApplied {
			t.Fatalf("job = %+v, want the job as it was", got)
		}
	})
}
