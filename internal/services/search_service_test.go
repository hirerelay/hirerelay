// SPDX-License-Identifier: AGPL-3.0-only

package services_test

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
	"github.com/hirerelay/hirerelay/sources"
)

var testFetchPolicy = services.FetchPolicy{
	Workers:      2,
	Attempts:     3,
	FirstDelay:   time.Millisecond,
	Multiplier:   2,
	MaxRetryTime: time.Second,
}

type searchFixture struct {
	searchService    *services.SearchService
	watchlistService *services.WatchlistService
	jobRepository    *repositories.JobRepository
	source           *fakeSource
}

func newSearchFixture(t *testing.T) searchFixture {
	t.Helper()

	database := openDatabase(t)
	source := newFakeSource()
	boardRepository := repositories.NewBoardRepository(database)
	jobRepository := repositories.NewJobRepository(database)

	return searchFixture{
		searchService: services.NewSearchService(
			boardRepository, jobRepository, testFetchPolicy, slog.New(slog.DiscardHandler), source),
		watchlistService: services.NewWatchlistService(boardRepository, source),
		jobRepository:    jobRepository,
		source:           source,
	}
}

func (f searchFixture) watch(t *testing.T, slug, company string, postings ...sources.Posting) domain.Board {
	t.Helper()

	f.source.addBoard(slug, company, postings...)

	board, err := f.watchlistService.Add(t.Context(), "fake:"+slug)
	if err != nil {
		t.Fatalf("watch %s: %v", slug, err)
	}

	return board
}

func (f searchFixture) run(t *testing.T) services.SearchReport {
	t.Helper()

	report, err := f.searchService.Run(t.Context())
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

func TestSearchService_Run(t *testing.T) {
	t.Parallel()

	t.Run("an empty watchlist gives an empty report", func(t *testing.T) {
		t.Parallel()

		if report := newSearchFixture(t).run(t); len(report.Boards) != 0 {
			t.Fatalf("report = %+v", report)
		}
	})

	t.Run("saves the postings of every board as jobs", func(t *testing.T) {
		t.Parallel()

		f := newSearchFixture(t)
		f.watch(t, "acme", "Acme", fakePosting("1", "Go developer"), fakePosting("2", "Designer"))
		f.watch(t, "zeta", "Zeta", fakePosting("3", "Tester"))

		report := f.run(t)
		if got, want := report.Total(), (domain.BoardSync{Found: 3, New: 3}); got != want || report.Failed() != 0 {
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

	t.Run("a posting without a company gets the company of the board", func(t *testing.T) {
		t.Parallel()

		f := newSearchFixture(t)
		withCompany := fakePosting("2", "Designer")
		withCompany.Company = "Acme Labs"
		f.watch(t, "acme", "Acme", fakePosting("1", "Go developer"), withCompany)
		f.run(t)

		companies := map[string]string{}
		for _, job := range f.jobs(t) {
			companies[job.ExternalID] = job.Company
		}

		if companies["1"] != "Acme" || companies["2"] != "Acme Labs" {
			t.Fatalf("companies = %v", companies)
		}
	})

	t.Run("a failed board does not stop the others and closes none of its jobs", func(t *testing.T) {
		t.Parallel()

		f := newSearchFixture(t)
		f.watch(t, "acme", "Acme", fakePosting("1", "Go developer"))
		f.watch(t, "zeta", "Zeta", fakePosting("2", "Tester"))
		f.run(t)

		f.source.fail("acme", errors.New("connection reset"))
		f.source.addBoard("zeta", "Zeta", fakePosting("2", "Tester"), fakePosting("3", "Designer"))

		report := f.run(t)
		if report.Failed() != 1 || report.Total() != (domain.BoardSync{Found: 2, New: 1}) {
			t.Fatalf("report = %+v", report)
		}

		for _, result := range report.Boards {
			hasFetchError := result.Err != nil && strings.Contains(result.Err.Error(), "connection reset")
			if result.Board.Slug == "acme" && !hasFetchError {
				t.Errorf("acme result = %+v, want the fetch error", result)
			}
		}

		for _, job := range f.jobs(t) {
			if job.Closed() {
				t.Errorf("job %s was closed by a failed fetch", job.ExternalID)
			}
		}

		boards, err := f.watchlistService.Boards(t.Context())
		if err != nil {
			t.Fatalf("boards: %v", err)
		}

		if boards[0].FetchError != "connection reset" || boards[1].FetchError != "" || boards[1].FetchedAt.IsZero() {
			t.Fatalf("boards = %+v, want the error on acme only", boards)
		}
	})

	t.Run("a job that left its board is closed", func(t *testing.T) {
		t.Parallel()

		f := newSearchFixture(t)
		f.watch(t, "acme", "Acme", fakePosting("1", "Go developer"), fakePosting("2", "Designer"))
		f.run(t)

		f.source.addBoard("acme", "Acme", fakePosting("2", "Designer"))

		if total := f.run(t).Total(); total != (domain.BoardSync{Found: 1, Closed: 1}) {
			t.Fatalf("total = %+v", total)
		}
	})
}

func TestSearchService_Retries(t *testing.T) {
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
			name:      "a server error is retried until the board answers",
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
			name:      "a board that keeps failing stops after the last attempt",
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
			name:      "a missing board is not retried",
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
			f.watch(t, "acme", "Acme", fakePosting("1", "Go developer"))
			f.source.failFor("acme", tt.err, tt.failures)

			report := f.run(t)

			if calls := f.source.postingCalls("acme"); calls != tt.wantCalls {
				t.Errorf("calls = %d, want %d", calls, tt.wantCalls)
			}

			if ok := report.Failed() == 0; ok != tt.wantOK {
				t.Errorf("board ok = %t, want %t; report = %+v", ok, tt.wantOK, report)
			}

			if !tt.wantOK && !errors.Is(report.Boards[0].Err, tt.err) {
				t.Errorf("board error = %v, want the error of the source %v", report.Boards[0].Err, tt.err)
			}
		})
	}
}
