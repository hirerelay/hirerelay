// SPDX-License-Identifier: Apache-2.0

package greenhouse_test

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/hirerelay/hirerelay/sources"
	"github.com/hirerelay/hirerelay/sources/greenhouse"
)

const testUserAgent = "hirerelay-test/1 (+https://example.com)"

func newSource(t *testing.T) *greenhouse.Source {
	t.Helper()

	serveFile := func(name string) http.HandlerFunc {
		return func(w http.ResponseWriter, _ *http.Request) {
			data, err := os.ReadFile("testdata/" + name)
			if err != nil {
				t.Errorf("read fixture: %v", err)
			}

			_, _ = w.Write(data)
		}
	}

	requireContent := func(next http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Query().Get("content") != "true" {
				t.Errorf("postings request without content=true: %s", r.URL)
			}

			next(w, r)
		}
	}

	requireUserAgent := func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.UserAgent() != testUserAgent {
				t.Errorf("User-Agent = %q, want %q", r.UserAgent(), testUserAgent)
			}

			next.ServeHTTP(w, r)
		})
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /acme", serveFile("board.json"))
	mux.HandleFunc("GET /acme/jobs", requireContent(serveFile("jobs.json")))
	mux.HandleFunc("GET /acme/jobs/4001", serveFile("job.json"))
	mux.HandleFunc("GET /empty/jobs", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"jobs":[],"meta":{"total":0}}`))
	})
	mux.HandleFunc("GET /nojobs/jobs", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"meta":{"total":0}}`))
	})
	mux.HandleFunc("GET /broken/jobs", func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "upstream failure", http.StatusBadGateway)
	})
	mux.HandleFunc("GET /busy/jobs", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Retry-After", "7")
		http.Error(w, "slow down", http.StatusTooManyRequests)
	})
	mux.HandleFunc("GET /", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{"status":404,"error":"Job not found"}`))
	})

	server := httptest.NewServer(requireUserAgent(mux))
	t.Cleanup(server.Close)

	return greenhouse.New(server.Client(), server.URL, testUserAgent)
}

func TestSource_Info(t *testing.T) {
	t.Parallel()

	info := greenhouse.New(http.DefaultClient, greenhouse.BaseURL, testUserAgent).Info()
	if info.Name != "greenhouse" || info.Kind != sources.KindCareerPage {
		t.Fatalf("info = %+v", info)
	}
}

func TestSource_CareerPage(t *testing.T) {
	t.Parallel()

	t.Run("gives the company name of the career page", func(t *testing.T) {
		t.Parallel()

		careerPage, err := newSource(t).CareerPage(t.Context(), "acme")
		if err != nil {
			t.Fatalf("career page: %v", err)
		}

		if careerPage != (sources.CareerPage{Slug: "acme", Company: "Acme"}) {
			t.Fatalf("career page = %+v", careerPage)
		}
	})

	t.Run("a missing career page is ErrNotFound", func(t *testing.T) {
		t.Parallel()

		_, err := newSource(t).CareerPage(t.Context(), "nobody")
		if !errors.Is(err, sources.ErrNotFound) {
			t.Fatalf("err = %v, want ErrNotFound", err)
		}

		if !strings.Contains(err.Error(), `greenhouse career page "nobody"`) {
			t.Fatalf("error does not name the career page: %v", err)
		}
	})

	t.Run("a slug with other characters is rejected without a request", func(t *testing.T) {
		t.Parallel()

		source := greenhouse.New(&http.Client{Transport: failingTransport{t}}, greenhouse.BaseURL, testUserAgent)
		for _, slug := range []string{"", "acme corp", "../acme", "acme?x=1"} {
			if _, err := source.CareerPage(t.Context(), slug); err == nil {
				t.Errorf("slug %q was accepted", slug)
			}
		}
	})
}

func TestSource_Postings(t *testing.T) {
	t.Parallel()

	t.Run("parses every posting of the career page", func(t *testing.T) {
		t.Parallel()

		postings, err := newSource(t).Postings(t.Context(), "acme")
		if err != nil {
			t.Fatalf("postings: %v", err)
		}

		if len(postings) != 3 {
			t.Fatalf("got %d postings, want 3", len(postings))
		}

		first := postings[0]
		want := sources.Posting{
			ExternalID:  "4001",
			URL:         "https://job-boards.greenhouse.io/acme/jobs/4001",
			Title:       "Senior Go Developer",
			Company:     "Acme",
			Location:    "Berlin or Remote",
			Workplace:   sources.WorkplaceRemote,
			Description: "About the role\n\nBuild Go services.\n\n- Go\n- PostgreSQL & SQLite",
			PostedAt:    time.Date(2026, 11, 6, 15, 32, 55, 0, time.UTC),
		}

		if !first.PostedAt.Equal(want.PostedAt) {
			t.Errorf("posted at = %v, want %v", first.PostedAt, want.PostedAt)
		}

		first.PostedAt, first.Payload = want.PostedAt, nil
		if !reflect.DeepEqual(first, want) {
			t.Errorf("posting:\n got: %+v\nwant: %+v", first, want)
		}
	})

	t.Run("keeps the payload of each posting", func(t *testing.T) {
		t.Parallel()

		postings, err := newSource(t).Postings(t.Context(), "acme")
		if err != nil {
			t.Fatalf("postings: %v", err)
		}

		var payload struct {
			ID            int64  `json:"id"`
			RequisitionID string `json:"requisition_id"`
		}
		if err := json.Unmarshal(postings[0].Payload, &payload); err != nil {
			t.Fatalf("payload is not JSON: %v", err)
		}

		if payload.ID != 4001 || payload.RequisitionID != "ENG-1" {
			t.Fatalf("payload = %+v", payload)
		}
	})

	t.Run("a posting without a company name or a publication date leaves them empty", func(t *testing.T) {
		t.Parallel()

		postings, err := newSource(t).Postings(t.Context(), "acme")
		if err != nil {
			t.Fatalf("postings: %v", err)
		}

		second := postings[1]
		if second.Company != "" || !second.PostedAt.IsZero() || second.Workplace != sources.WorkplaceUnknown {
			t.Fatalf("posting = %+v", second)
		}
	})

	t.Run("a posting with a date in another format is kept without the date", func(t *testing.T) {
		t.Parallel()

		postings, err := newSource(t).Postings(t.Context(), "acme")
		if err != nil {
			t.Fatalf("postings: %v", err)
		}

		third := postings[2]
		if third.ExternalID != "4003" || third.Title != "Support Engineer" || !third.PostedAt.IsZero() {
			t.Fatalf("posting = %+v", third)
		}
	})

	t.Run("a career page without open jobs gives no postings and no error", func(t *testing.T) {
		t.Parallel()

		postings, err := newSource(t).Postings(t.Context(), "empty")
		if err != nil || len(postings) != 0 {
			t.Fatalf("postings = %v, err = %v", postings, err)
		}
	})

	t.Run("a response without the jobs list is an error, not an empty career page", func(t *testing.T) {
		t.Parallel()

		if _, err := newSource(t).Postings(t.Context(), "nojobs"); err == nil {
			t.Fatal("a response without jobs was accepted")
		}
	})

	t.Run("a missing career page is ErrNotFound", func(t *testing.T) {
		t.Parallel()

		if _, err := newSource(t).Postings(t.Context(), "nobody"); !errors.Is(err, sources.ErrNotFound) {
			t.Fatalf("err = %v, want ErrNotFound", err)
		}
	})

	t.Run("another status is a StatusError with the delay that the server asked for", func(t *testing.T) {
		t.Parallel()

		tests := []struct {
			slug string
			want sources.StatusError
		}{
			{"broken", sources.StatusError{Status: http.StatusBadGateway}},
			{"busy", sources.StatusError{Status: http.StatusTooManyRequests, RetryAfter: 7 * time.Second}},
		}

		for _, tt := range tests {
			_, err := newSource(t).Postings(t.Context(), tt.slug)

			var statusErr *sources.StatusError
			if !errors.As(err, &statusErr) || *statusErr != tt.want {
				t.Errorf("%s: err = %v, want %+v", tt.slug, err, tt.want)
			}
		}
	})
}

func TestSource_SlugFromURL(t *testing.T) {
	t.Parallel()

	tests := []struct {
		url    string
		want   string
		wantOK bool
	}{
		{"https://job-boards.greenhouse.io/acme", "acme", true},
		{"https://job-boards.greenhouse.io/acme/jobs/4001", "acme", true},
		{"https://boards.greenhouse.io/acme", "acme", true},
		{"https://boards.greenhouse.io/embed/job_board?for=acme", "acme", true},
		{"https://boards-api.greenhouse.io/v1/boards/acme/jobs", "acme", true},
		{"https://BOARDS.greenhouse.io/acme/", "acme", true},
		{"https://job-boards.greenhouse.io/", "", false},
		{"https://acme.com/careers", "", false},
		{"https://jobs.lever.co/acme", "", false},
	}

	source := greenhouse.New(http.DefaultClient, greenhouse.BaseURL, testUserAgent)

	for _, tt := range tests {
		u, err := url.Parse(tt.url)
		if err != nil {
			t.Fatalf("parse %s: %v", tt.url, err)
		}

		got, ok := source.SlugFromURL(u)
		if got != tt.want || ok != tt.wantOK {
			t.Errorf("SlugFromURL(%s) = %q, %v; want %q, %v", tt.url, got, ok, tt.want, tt.wantOK)
		}
	}
}

type failingTransport struct {
	t *testing.T
}

func (f failingTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	f.t.Errorf("unexpected request to %s", request.URL)
	return nil, errors.New("no requests expected")
}

func TestSource_Posting(t *testing.T) {
	t.Parallel()

	t.Run("gives one posting of the career page", func(t *testing.T) {
		t.Parallel()

		posting, err := newSource(t).Posting(t.Context(), "acme", "4001")
		if err != nil || posting.ExternalID != "4001" || posting.Title != "Senior Go Developer" {
			t.Fatalf("posting = %+v, err = %v", posting, err)
		}
	})

	t.Run("a posting that the career page does not have is ErrNotFound", func(t *testing.T) {
		t.Parallel()

		_, err := newSource(t).Posting(t.Context(), "acme", "9999")
		if !errors.Is(err, sources.ErrNotFound) ||
			!strings.Contains(err.Error(), `greenhouse career page "acme": job 9999`) {
			t.Fatalf("err = %v, want ErrNotFound that names the job", err)
		}
	})

	t.Run("an ID with other characters is rejected without a request", func(t *testing.T) {
		t.Parallel()

		source := greenhouse.New(&http.Client{Transport: failingTransport{t}}, greenhouse.BaseURL, testUserAgent)
		if _, err := source.Posting(t.Context(), "acme", "../4001"); err == nil {
			t.Fatal("the ID was accepted")
		}
	})
}

func TestSource_PostingIDFromURL(t *testing.T) {
	t.Parallel()

	tests := []struct {
		url              string
		wantSlug, wantID string
		wantOK           bool
	}{
		{"https://job-boards.greenhouse.io/acme/jobs/4001", "acme", "4001", true},
		{"https://boards.greenhouse.io/acme/jobs/4001?gh_src=abc", "acme", "4001", true},
		{"https://boards.greenhouse.io/embed/job_app?for=acme&token=4001", "acme", "4001", true},
		{"https://boards-api.greenhouse.io/v1/boards/acme/jobs/4001", "acme", "4001", true},
		{"https://job-boards.greenhouse.io/acme", "", "", false},
		{"https://job-boards.greenhouse.io/acme/jobs/apply", "", "", false},
		{"https://acme.com/careers?gh_jid=4001", "", "", false},
	}

	source := greenhouse.New(http.DefaultClient, greenhouse.BaseURL, testUserAgent)

	for _, tt := range tests {
		u, err := url.Parse(tt.url)
		if err != nil {
			t.Fatalf("parse %s: %v", tt.url, err)
		}

		slug, id, ok := source.PostingIDFromURL(u)
		if ok != tt.wantOK || (ok && (slug != tt.wantSlug || id != tt.wantID)) {
			t.Errorf("PostingIDFromURL(%s) = %q, %q, %v; want %q, %q, %v", tt.url, slug, id, ok,
				tt.wantSlug, tt.wantID, tt.wantOK)
		}
	}
}
