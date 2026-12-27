// SPDX-License-Identifier: Apache-2.0

package ashby_test

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/hirerelay/hirerelay/sources"
	"github.com/hirerelay/hirerelay/sources/ashby"
)

const testUserAgent = "hirerelay-test/1 (+https://example.com)"

type failingTransport struct{ t *testing.T }

func (f failingTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	f.t.Errorf("unexpected request: %s", r.URL)
	return nil, errors.New("no requests in this test")
}

func newSource(t *testing.T) *ashby.Source {
	t.Helper()

	careerPage, err := os.ReadFile("testdata/board.json")
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /acme", func(w http.ResponseWriter, r *http.Request) {
		if r.UserAgent() != testUserAgent {
			t.Errorf("User-Agent = %q, want %q", r.UserAgent(), testUserAgent)
		}

		_, _ = w.Write(careerPage)
	})
	mux.HandleFunc("GET /empty", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"apiVersion": "1", "jobs": []}`))
	})
	mux.HandleFunc("GET /nojobs", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"apiVersion": "1"}`))
	})
	mux.HandleFunc("GET /", func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "Not Found", http.StatusNotFound)
	})

	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)

	return ashby.New(server.Client(), server.URL, testUserAgent)
}

func TestSource_Info(t *testing.T) {
	t.Parallel()

	info := ashby.New(http.DefaultClient, ashby.BaseURL, testUserAgent).Info()
	if info.Name != "ashby" || info.Kind != sources.KindCareerPage {
		t.Fatalf("info = %+v", info)
	}
}

func TestSource_CareerPage(t *testing.T) {
	t.Parallel()

	t.Run("an existing career page gives a career page without a company", func(t *testing.T) {
		t.Parallel()

		careerPage, err := newSource(t).CareerPage(t.Context(), "acme")
		if err != nil || careerPage != (sources.CareerPage{Slug: "acme"}) {
			t.Fatalf("career page = %+v, err = %v", careerPage, err)
		}
	})

	t.Run("a missing career page is ErrNotFound and the error names the career page", func(t *testing.T) {
		t.Parallel()

		_, err := newSource(t).CareerPage(t.Context(), "nobody")
		if !errors.Is(err, sources.ErrNotFound) || !strings.Contains(err.Error(), `ashby career page "nobody"`) {
			t.Fatalf("err = %v, want ErrNotFound for the career page", err)
		}
	})

	t.Run("a slug with other characters is rejected without a request", func(t *testing.T) {
		t.Parallel()

		source := ashby.New(&http.Client{Transport: failingTransport{t}}, ashby.BaseURL, testUserAgent)
		for _, slug := range []string{"", "acme corp", "../acme", "acme?x=1", ".acme"} {
			if _, err := source.CareerPage(t.Context(), slug); err == nil {
				t.Errorf("slug %q was accepted", slug)
			}
		}
	})
}

func TestSource_Postings(t *testing.T) {
	t.Parallel()

	t.Run("reads the listed jobs and skips a job that has only a direct link", func(t *testing.T) {
		t.Parallel()

		postings, err := newSource(t).Postings(t.Context(), "acme")
		if err != nil || len(postings) != 4 {
			t.Fatalf("got %d postings, err = %v; want 4", len(postings), err)
		}

		for _, posting := range postings {
			if posting.Title == "Referral Only Role" {
				t.Fatal("the job that is not listed is in the postings")
			}
		}

		first := postings[0]
		if first.ExternalID != "0f4c2b8e-2222-4b5d-8e1f-000000000001" || first.Title != "Platform Engineer" ||
			first.URL != "https://jobs.ashbyhq.com/acme/0f4c2b8e-2222-4b5d-8e1f-000000000001" ||
			first.Location != "Berlin; Amsterdam" || first.Company != "" || len(first.Payload) == 0 {
			t.Fatalf("posting = %+v", first)
		}

		if want := time.Date(2026, 11, 5, 2, 20, 2, 702_000_000, time.UTC); !first.PostedAt.Equal(want) {
			t.Errorf("posted at = %v, want %v", first.PostedAt, want)
		}

		for _, want := range []string{"Run Kubernetes clusters.", "- Go", "- Terraform & Helm"} {
			if !strings.Contains(first.Description, want) {
				t.Errorf("description has no %q:\n%s", want, first.Description)
			}
		}
	})

	t.Run("the workplace comes from the job and else from the location", func(t *testing.T) {
		t.Parallel()

		postings, err := newSource(t).Postings(t.Context(), "acme")
		if err != nil {
			t.Fatalf("postings: %v", err)
		}

		want := []sources.Workplace{
			sources.WorkplaceHybrid, sources.WorkplaceRemote, sources.WorkplaceOnsite, sources.WorkplaceRemote,
		}
		for i, posting := range postings {
			if posting.Workplace != want[i] {
				t.Errorf("%s: workplace = %q, want %q", posting.Title, posting.Workplace, want[i])
			}
		}

		if !postings[1].PostedAt.IsZero() {
			t.Errorf("a job without publishedAt has the date %v", postings[1].PostedAt)
		}
	})

	t.Run("a career page without jobs gives no postings and no error", func(t *testing.T) {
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
}

func TestSource_SlugFromURL(t *testing.T) {
	t.Parallel()

	tests := []struct {
		url    string
		want   string
		wantOK bool
	}{
		{"https://jobs.ashbyhq.com/acme", "acme", true},
		{"https://jobs.ashbyhq.com/Acme/0f4c2b8e-2222-4b5d-8e1f-000000000001/application", "Acme", true},
		{"https://JOBS.ashbyhq.com/acme/", "acme", true},
		{"https://jobs.ashbyhq.com/", "", false},
		{"https://api.ashbyhq.com/posting-api/job-board/acme", "", false},
		{"https://example.com/acme", "", false},
	}

	source := ashby.New(http.DefaultClient, ashby.BaseURL, testUserAgent)

	for _, tt := range tests {
		u, err := url.Parse(tt.url)
		if err != nil {
			t.Fatalf("parse %s: %v", tt.url, err)
		}

		got, ok := source.SlugFromURL(u)
		if ok != tt.wantOK || (ok && got != tt.want) {
			t.Errorf("SlugFromURL(%s) = %q, %v; want %q, %v", tt.url, got, ok, tt.want, tt.wantOK)
		}
	}
}

func TestSource_Posting(t *testing.T) {
	t.Parallel()

	t.Run("finds a job that the career page does not list, because the user has its link", func(t *testing.T) {
		t.Parallel()

		posting, err := newSource(t).Posting(t.Context(), "acme", "0F4C2B8E-2222-4B5D-8E1F-000000000002")
		if err != nil || posting.Title != "Referral Only Role" || posting.Workplace != sources.WorkplaceOnsite {
			t.Fatalf("posting = %+v, err = %v", posting, err)
		}
	})

	t.Run("a job that the career page does not have is ErrNotFound", func(t *testing.T) {
		t.Parallel()

		_, err := newSource(t).Posting(t.Context(), "acme", "0f4c2b8e-2222-4b5d-8e1f-00000000ffff")
		if !errors.Is(err, sources.ErrNotFound) {
			t.Fatalf("err = %v, want ErrNotFound", err)
		}
	})
}

func TestSource_PostingIDFromURL(t *testing.T) {
	t.Parallel()

	id := "0f4c2b8e-2222-4b5d-8e1f-000000000001"
	tests := []struct {
		url    string
		wantOK bool
	}{
		{"https://jobs.ashbyhq.com/acme/" + id, true},
		{"https://jobs.ashbyhq.com/acme/" + id + "/application?utm_source=x", true},
		{"https://jobs.ashbyhq.com/acme", false},
		{"https://jobs.ashbyhq.com/acme/embed", false},
		{"https://example.com/acme/" + id, false},
	}

	source := ashby.New(http.DefaultClient, ashby.BaseURL, testUserAgent)

	for _, tt := range tests {
		u, err := url.Parse(tt.url)
		if err != nil {
			t.Fatalf("parse %s: %v", tt.url, err)
		}

		slug, gotID, ok := source.PostingIDFromURL(u)
		if ok != tt.wantOK || (ok && (slug != "acme" || gotID != id)) {
			t.Errorf("PostingIDFromURL(%s) = %q, %q, %v; want ok %v", tt.url, slug, gotID, ok, tt.wantOK)
		}
	}
}
