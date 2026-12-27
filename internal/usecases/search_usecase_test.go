// SPDX-License-Identifier: AGPL-3.0-only

package usecases_test

import (
	"errors"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/hirerelay/hirerelay/internal/domain"
	"github.com/hirerelay/hirerelay/internal/repositories"
	"github.com/hirerelay/hirerelay/internal/services"
	"github.com/hirerelay/hirerelay/internal/testsupport"
	"github.com/hirerelay/hirerelay/internal/usecases"
	"github.com/hirerelay/hirerelay/sources"
)

var testFetchPolicy = usecases.FetchPolicy{
	Workers:      2,
	Attempts:     3,
	FirstDelay:   time.Millisecond,
	Multiplier:   2,
	MaxRetryTime: time.Second,
}

type searchFixture struct {
	searchUseCase      *usecases.SearchUseCase
	watchlistService   *services.WatchlistService
	savedSearchService *services.SavedSearchService
	jobRepository      *repositories.JobRepository
	source             *testsupport.FakeSource
}

func newSearchFixture(t *testing.T) searchFixture {
	t.Helper()

	database := testsupport.OpenDatabase(t)
	source := testsupport.NewFakeSource()
	jobRepository := repositories.NewJobRepository(database)
	jobService := services.NewJobService(jobRepository)
	watchlistService := services.NewWatchlistService(repositories.NewCareerPageRepository(database))
	sourceService := services.NewSourceService(source)
	savedSearchService := services.NewSavedSearchService(repositories.NewSavedSearchRepository(database))
	logger := slog.New(slog.DiscardHandler)

	return searchFixture{
		searchUseCase: usecases.NewSearchUseCase(
			watchlistService, sourceService, jobService, savedSearchService, testFetchPolicy, logger),
		watchlistService:   watchlistService,
		savedSearchService: savedSearchService,
		jobRepository:      jobRepository,
		source:             source,
	}
}

func (f searchFixture) watch(t *testing.T, slug, company string, postings ...sources.Posting) domain.CareerPage {
	t.Helper()

	f.source.AddCareerPage(slug, company, postings...)

	careerPage, err := f.watchlistService.Add(t.Context(), domain.NewCareerPage("fake", slug, company))
	if err != nil {
		t.Fatalf("watch %s: %v", slug, err)
	}

	return careerPage
}

func (f searchFixture) run(t *testing.T) usecases.SearchReport {
	t.Helper()

	report, err := f.searchUseCase.Run(t.Context())
	if err != nil {
		t.Fatalf("search: %v", err)
	}

	return report
}

func (f searchFixture) jobs(t *testing.T) []domain.Job {
	t.Helper()

	allJobs := domain.JobFilter{Statuses: domain.JobStatuses(), Limit: 100}

	jobs, err := f.jobRepository.Matching(t.Context(), allJobs)
	if err != nil {
		t.Fatalf("jobs: %v", err)
	}

	return jobs
}

func TestSearchUseCase_Run(t *testing.T) {
	t.Parallel()

	t.Run("an empty watchlist gives an empty report", func(t *testing.T) {
		t.Parallel()

		if report := newSearchFixture(t).run(t); len(report.CareerPages) != 0 {
			t.Fatalf("report = %+v", report)
		}
	})

	t.Run("saves the postings of every career page as jobs", func(t *testing.T) {
		t.Parallel()

		f := newSearchFixture(t)
		f.watch(
			t,
			"acme",
			"Acme",
			testsupport.FakePosting("1", "Go developer"),
			testsupport.FakePosting("2", "Designer"),
		)
		f.watch(t, "zeta", "Zeta", testsupport.FakePosting("3", "Tester"))

		report := f.run(t)
		if got, want := report.Total(), (domain.CareerPageSync{Found: 3, New: 3}); got != want || report.Failed() != 0 {
			t.Fatalf("total = %+v, failed = %d; want %+v and none failed", got, report.Failed(), want)
		}

		jobs := f.jobs(t)
		if len(jobs) != 3 {
			t.Fatalf("saved %d jobs, want 3", len(jobs))
		}

		for _, job := range jobs {
			isConverted := job.Source == "fake" && job.Workplace == domain.WorkplaceRemote &&
				job.Description == "Build Go services."
			if !isConverted {
				t.Errorf("job = %+v", job)
			}
		}
	})

	t.Run("a posting without a company gets the company of the career page", func(t *testing.T) {
		t.Parallel()

		f := newSearchFixture(t)
		withCompany := testsupport.FakePosting("2", "Designer")
		withCompany.Company = "Acme Labs"
		f.watch(t, "acme", "Acme", testsupport.FakePosting("1", "Go developer"), withCompany)
		f.run(t)

		companies := map[string]string{}
		for _, job := range f.jobs(t) {
			companies[job.ExternalID] = job.Company
		}

		if companies["1"] != "Acme" || companies["2"] != "Acme Labs" {
			t.Fatalf("companies = %v", companies)
		}
	})

	t.Run("a failed career page does not stop the others and closes none of its jobs", func(t *testing.T) {
		t.Parallel()

		f := newSearchFixture(t)
		f.watch(t, "acme", "Acme", testsupport.FakePosting("1", "Go developer"))
		f.watch(t, "zeta", "Zeta", testsupport.FakePosting("2", "Tester"))
		f.run(t)

		f.source.Fail("acme", errors.New("connection reset"))
		f.source.AddCareerPage(
			"zeta",
			"Zeta",
			testsupport.FakePosting("2", "Tester"),
			testsupport.FakePosting("3", "Designer"),
		)

		report := f.run(t)
		if report.Failed() != 1 || report.Total() != (domain.CareerPageSync{Found: 2, New: 1}) {
			t.Fatalf("report = %+v", report)
		}

		for _, result := range report.CareerPages {
			hasFetchError := result.Err != nil && strings.Contains(result.Err.Error(), "connection reset")
			if result.CareerPage.Slug == "acme" && !hasFetchError {
				t.Errorf("acme result = %+v, want the fetch error", result)
			}
		}

		for _, job := range f.jobs(t) {
			if job.Closed() {
				t.Errorf("job %s was closed by a failed fetch", job.ExternalID)
			}
		}

		careerPages, err := f.watchlistService.CareerPages(t.Context())
		if err != nil {
			t.Fatalf("career pages: %v", err)
		}

		if careerPages[0].FetchError != "connection reset" || careerPages[1].FetchError != "" ||
			careerPages[1].FetchedAt.IsZero() {
			t.Fatalf("career pages = %+v, want the error on acme only", careerPages)
		}
	})

	t.Run("the report counts the new jobs of each saved search after the career pages", func(t *testing.T) {
		t.Parallel()

		f := newSearchFixture(t)
		f.watch(
			t,
			"acme",
			"Acme",
			testsupport.FakePosting("1", "Go Developer"),
			testsupport.FakePosting("2", "Designer"),
		)

		_, _, err := f.savedSearchService.Save(t.Context(), "go", domain.JobCriteria{Titles: []string{"go developer"}})
		if err != nil {
			t.Fatalf("save search: %v", err)
		}

		report := f.run(t)
		if len(report.Searches) != 1 || report.Searches[0].Search.Name != "go" || report.Searches[0].New != 1 {
			t.Fatalf("searches = %+v, want go with 1 new job", report.Searches)
		}
	})

	t.Run("a job that left its career page is closed", func(t *testing.T) {
		t.Parallel()

		f := newSearchFixture(t)
		f.watch(
			t,
			"acme",
			"Acme",
			testsupport.FakePosting("1", "Go developer"),
			testsupport.FakePosting("2", "Designer"),
		)
		f.run(t)

		f.source.AddCareerPage("acme", "Acme", testsupport.FakePosting("2", "Designer"))

		if total := f.run(t).Total(); total != (domain.CareerPageSync{Found: 1, Closed: 1}) {
			t.Fatalf("total = %+v", total)
		}
	})
}

func TestSearchUseCase_Retries(t *testing.T) {
	t.Parallel()

	resetErr := &net.OpError{Op: "read", Net: "tcp", Err: errors.New("connection reset by peer")}

	tests := []struct {
		name      string
		err       error
		failures  int
		wantCalls int
		wantOK    bool
	}{
		{
			name:      "a server error is retried until the career page answers",
			err:       &sources.StatusError{Status: http.StatusServiceUnavailable},
			failures:  1,
			wantCalls: 2,
			wantOK:    true,
		},
		{
			name:      "a network error is retried",
			err:       resetErr,
			failures:  2,
			wantCalls: 3,
			wantOK:    true,
		},
		{
			name:      "a delay that the server asks for is kept",
			err:       &sources.StatusError{Status: http.StatusTooManyRequests, RetryAfter: 5 * time.Millisecond},
			failures:  1,
			wantCalls: 2,
			wantOK:    true,
		},
		{
			name:      "a career page that keeps failing stops after the last attempt",
			err:       &sources.StatusError{Status: http.StatusBadGateway},
			failures:  -1,
			wantCalls: 3,
		},
		{
			name:      "a delay longer than the retry time is not waited for",
			err:       &sources.StatusError{Status: http.StatusTooManyRequests, RetryAfter: time.Hour},
			failures:  -1,
			wantCalls: 1,
		},
		{
			name:      "a missing career page is not retried",
			err:       sources.ErrNotFound,
			failures:  -1,
			wantCalls: 1,
		},
		{
			name:      "a client error is not retried",
			err:       &sources.StatusError{Status: http.StatusForbidden},
			failures:  -1,
			wantCalls: 1,
		},
		{
			name:      "an error that the source cannot read is not retried",
			err:       errors.New("read the response: unexpected end of JSON input"),
			failures:  -1,
			wantCalls: 1,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			f := newSearchFixture(t)
			f.watch(t, "acme", "Acme", testsupport.FakePosting("1", "Go developer"))
			f.source.FailFor("acme", tt.err, tt.failures)

			report := f.run(t)

			if calls := f.source.PostingCalls("acme"); calls != tt.wantCalls {
				t.Errorf("calls = %d, want %d", calls, tt.wantCalls)
			}

			if ok := report.Failed() == 0; ok != tt.wantOK {
				t.Errorf("career page ok = %t, want %t; report = %+v", ok, tt.wantOK, report)
			}

			if !tt.wantOK && !errors.Is(report.CareerPages[0].Err, tt.err) {
				t.Errorf("career page error = %v, want the error of the source %v", report.CareerPages[0].Err, tt.err)
			}
		})
	}
}
