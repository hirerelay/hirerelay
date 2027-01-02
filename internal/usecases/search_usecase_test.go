// SPDX-License-Identifier: AGPL-3.0-only

package usecases_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"slices"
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

func newSearchFixture(t *testing.T, aggregators ...*testsupport.FakeAggregator) searchFixture {
	t.Helper()

	return newSearchFixtureWithLogger(t, slog.New(slog.DiscardHandler), aggregators...)
}

func newSearchFixtureWithLogger(
	t *testing.T, logger *slog.Logger, aggregators ...*testsupport.FakeAggregator,
) searchFixture {
	t.Helper()

	database := testsupport.OpenDatabase(t)
	source := testsupport.NewFakeSource()
	jobRepository := repositories.NewJobRepository(database)
	jobService := services.NewJobService(jobRepository)
	watchlistService := services.NewWatchlistService(repositories.NewCareerPageRepository(database))
	aggregatorService := services.NewAggregatorService(repositories.NewAggregatorRepository(database))
	savedSearchService := services.NewSavedSearchService(repositories.NewSavedSearchRepository(database))

	sourceService := services.NewSourceService(source)
	for _, aggregator := range aggregators {
		sourceService = sourceService.WithAggregators(aggregator)
	}

	searchUseCase := usecases.NewSearchUseCase(
		watchlistService, aggregatorService, sourceService, jobService, savedSearchService, testFetchPolicy, logger,
	)

	return searchFixture{
		searchUseCase:      searchUseCase,
		watchlistService:   watchlistService,
		savedSearchService: savedSearchService,
		jobRepository:      jobRepository,
		source:             source,
	}
}

func (f searchFixture) saveSearch(t *testing.T, name string, criteria domain.JobCriteria) {
	t.Helper()

	if _, _, err := f.savedSearchService.Save(t.Context(), name, criteria); err != nil {
		t.Fatalf("save search %s: %v", name, err)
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

		f.saveSearch(t, "go", domain.JobCriteria{Titles: []string{"go developer"}})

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

func TestSearchUseCase_Run_aggregators(t *testing.T) {
	t.Parallel()

	goSearch := domain.JobCriteria{Titles: []string{"go developer"}}

	newAggregator := func(name string, minInterval time.Duration) *testsupport.FakeAggregator {
		return testsupport.NewFakeAggregator(name, minInterval,
			testsupport.FakeAggregatorPosting(name+"-1", "Senior Go Developer", "Initech"),
			testsupport.FakeAggregatorPosting(name+"-2", "Sales Manager", "Initech"),
		)
	}

	t.Run("saves only the postings that meet a saved search and sends the queries of the searches", func(t *testing.T) {
		t.Parallel()

		aggregator := newAggregator("feed", time.Hour)
		f := newSearchFixture(t, aggregator)
		f.saveSearch(t, "go", goSearch)
		f.saveSearch(t, "data", domain.JobCriteria{Keywords: []string{"PostgreSQL"}})

		report := f.run(t)

		want := usecases.AggregatorResult{
			Aggregator: domain.Aggregator{Name: "feed", MinInterval: time.Hour}, Found: 2, Kept: 1, New: 1,
		}
		if len(report.Aggregators) != 1 || report.Aggregators[0] != want {
			t.Fatalf("aggregators = %+v, want %+v", report.Aggregators, want)
		}

		if total := report.Total(); total != (domain.CareerPageSync{Found: 1, New: 1}) || report.Failed() != 0 {
			t.Errorf("total = %+v, failed = %d", total, report.Failed())
		}

		jobs := f.jobs(t)
		if len(jobs) != 1 || jobs[0].Source != "feed" || jobs[0].Title != "Senior Go Developer" {
			t.Fatalf("jobs = %+v, want the Go job of the aggregator", jobs)
		}

		wantQueries := []string{"PostgreSQL", "go developer"}
		if reads := aggregator.Reads(); len(reads) != 1 || !slices.Equal(reads[0], wantQueries) {
			t.Errorf("reads = %q, want one read with %q: the searches come by name", reads, wantQueries)
		}

		if summary := report.Searches[1]; summary.Search.Name != "go" || summary.New != 1 {
			t.Errorf("searches = %+v, want go with the new job of the aggregator", report.Searches)
		}
	})

	t.Run("without saved searches no aggregator is read", func(t *testing.T) {
		t.Parallel()

		aggregator := newAggregator("feed", time.Hour)
		report := newSearchFixture(t, aggregator).run(t)

		if len(report.Aggregators) != 1 || report.Aggregators[0].Skip != usecases.SkipNoSavedSearch {
			t.Fatalf("aggregators = %+v, want feed skipped for no saved search", report.Aggregators)
		}

		if reads := aggregator.Reads(); len(reads) != 0 {
			t.Errorf("the aggregator was read %d times", len(reads))
		}
	})

	t.Run("an aggregator read within its minimum interval is not read again", func(t *testing.T) {
		t.Parallel()

		slow, fast := newAggregator("slow", time.Hour), newAggregator("fast", 0)
		f := newSearchFixture(t, slow, fast)
		f.saveSearch(t, "go", goSearch)
		f.run(t)

		report := f.run(t)

		skipped := report.Aggregators[0]
		if skipped.Skip != usecases.SkipRecentFetch || skipped.FetchedAt.IsZero() || skipped.Found != 0 {
			t.Errorf("slow = %+v, want it skipped with the time of the last read", skipped)
		}

		if read := report.Aggregators[1]; read.Skip != usecases.NotSkipped || read.Found != 2 || read.New != 0 {
			t.Errorf("fast = %+v, want it read again without new jobs", read)
		}

		if reads := len(slow.Reads()); reads != 1 {
			t.Errorf("slow was read %d times, want 1", reads)
		}
	})

	t.Run("a failed aggregator does not stop the others and is read again by the next search", func(t *testing.T) {
		t.Parallel()

		broken, working := newAggregator("broken", time.Hour), newAggregator("working", time.Hour)
		broken.FailFor(&sources.StatusError{Status: http.StatusForbidden}, 1)

		f := newSearchFixture(t, broken, working)
		f.saveSearch(t, "go", goSearch)
		f.watch(t, "acme", "Acme", testsupport.FakePosting("1", "Go developer"))

		report := f.run(t)
		if report.Aggregators[0].Err == nil || report.Aggregators[1].Err != nil || report.Failed() != 1 {
			t.Fatalf("aggregators = %+v, want the error on broken only", report.Aggregators)
		}

		if total := report.Total(); total.New != 2 {
			t.Errorf("total = %+v, want the jobs of the career page and of working", total)
		}

		if again := f.run(t).Aggregators[0]; again.Err != nil || again.Skip != usecases.NotSkipped || again.New != 1 {
			t.Errorf("broken in the next search = %+v, want it read", again)
		}
	})

	t.Run("a server error of an aggregator is retried", func(t *testing.T) {
		t.Parallel()

		aggregator := newAggregator("feed", time.Hour)
		aggregator.FailFor(&sources.StatusError{Status: http.StatusServiceUnavailable}, 1)

		f := newSearchFixture(t, aggregator)
		f.saveSearch(t, "go", goSearch)

		if result := f.run(t).Aggregators[0]; result.Err != nil || result.New != 1 || len(aggregator.Reads()) != 2 {
			t.Fatalf("result = %+v after %d reads, want the jobs after a second read", result, len(aggregator.Reads()))
		}
	})
}

func TestSearchUseCase_log(t *testing.T) {
	t.Parallel()

	var log bytes.Buffer

	f := newSearchFixtureWithLogger(t, slog.New(slog.NewJSONHandler(&log, nil)))
	f.watch(t, "acme", "Acme", testsupport.FakePosting("1", "Go developer"), testsupport.FakePosting("2", "QA"))
	f.watch(t, "gone", "Gone")
	f.source.FailFor("acme", &sources.StatusError{Status: http.StatusServiceUnavailable}, 1)
	f.source.FailFor("gone", sources.ErrNotFound, -1)

	f.run(t)

	type fetchLine struct {
		Msg      string  `json:"msg"`
		Target   string  `json:"target"`
		Attempts int     `json:"attempts"`
		Jobs     *int    `json:"jobs"`
		Duration *int64  `json:"duration_ms"`
		Delay    *int64  `json:"delay_ms"`
		Error    *string `json:"error"`
	}

	lines := make(map[string]fetchLine)

	for text := range strings.Lines(log.String()) {
		var line fetchLine
		if err := json.Unmarshal([]byte(text), &line); err != nil {
			t.Fatalf("log line %q: %v", text, err)
		}

		lines[line.Msg+" "+line.Target] = line
	}

	if retry, ok := lines["retrying a fetch fake:acme"]; !ok || retry.Error == nil || retry.Delay == nil {
		t.Errorf("retry line = %+v, want the error and the delay", retry)
	}

	acme := lines["fetch fake:acme"]
	if acme.Attempts != 2 || acme.Jobs == nil || *acme.Jobs != 2 || acme.Duration == nil || acme.Error != nil {
		t.Errorf("fetch line of acme = %+v, want 2 attempts, 2 jobs, a duration and no error", acme)
	}

	gone := lines["fetch fake:gone"]
	if gone.Attempts != 1 || gone.Error == nil || gone.Jobs != nil {
		t.Errorf("fetch line of gone = %+v, want 1 attempt and the error", gone)
	}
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
