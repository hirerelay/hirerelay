// SPDX-License-Identifier: Apache-2.0

package lever_test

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
	"github.com/hirerelay/hirerelay/sources/lever"
)

const testUserAgent = "hirerelay-test/1 (+https://example.com)"

type failingTransport struct{ t *testing.T }

func (f failingTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	f.t.Errorf("unexpected request: %s", r.URL)
	return nil, errors.New("no requests in this test")
}

func newSource(t *testing.T) *lever.Source {
	t.Helper()

	postings, err := os.ReadFile("testdata/postings.json")
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}

	posting, err := os.ReadFile("testdata/posting.json")
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /acme", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("mode") != "json" || r.UserAgent() != testUserAgent {
			t.Errorf("request %s with User-Agent %q", r.URL, r.UserAgent())
		}

		_, _ = w.Write(postings)
	})
	mux.HandleFunc("GET /acme/5a1c9e2e-1111-4c4a-9d6e-000000000001", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("mode") != "json" {
			t.Errorf("posting request without mode=json: %s", r.URL)
		}

		_, _ = w.Write(posting)
	})
	mux.HandleFunc("GET /empty", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`[]`))
	})
	mux.HandleFunc("GET /null", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`null`))
	})
	mux.HandleFunc("GET /", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{"ok":false,"error":"Document not found"}`))
	})

	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)

	instance := lever.Global
	instance.APIURL = server.URL

	return lever.New(server.Client(), instance, testUserAgent)
}

func TestSource_Info(t *testing.T) {
	t.Parallel()

	global := lever.New(http.DefaultClient, lever.Global, testUserAgent).Info()
	eu := lever.New(http.DefaultClient, lever.EU, testUserAgent).Info()

	if global.Name != "lever" || eu.Name != "lever-eu" || global.Kind != sources.KindCareerPage {
		t.Fatalf("infos = %+v and %+v", global, eu)
	}
}

func TestSource_CareerPage(t *testing.T) {
	t.Parallel()

	t.Run("an existing site gives a career page without a company", func(t *testing.T) {
		t.Parallel()

		careerPage, err := newSource(t).CareerPage(t.Context(), "acme")
		if err != nil || careerPage != (sources.CareerPage{Slug: "acme"}) {
			t.Fatalf("career page = %+v, err = %v", careerPage, err)
		}
	})

	t.Run("a missing site is ErrNotFound and the error names the career page", func(t *testing.T) {
		t.Parallel()

		_, err := newSource(t).CareerPage(t.Context(), "nobody")
		if !errors.Is(err, sources.ErrNotFound) || !strings.Contains(err.Error(), `lever career page "nobody"`) {
			t.Fatalf("err = %v, want ErrNotFound for the career page", err)
		}
	})

	t.Run("a slug with other characters is rejected without a request", func(t *testing.T) {
		t.Parallel()

		source := lever.New(&http.Client{Transport: failingTransport{t}}, lever.Global, testUserAgent)
		for _, slug := range []string{"", "acme corp", "../acme", "acme?x=1", ".acme"} {
			if _, err := source.CareerPage(t.Context(), slug); err == nil {
				t.Errorf("slug %q was accepted", slug)
			}
		}
	})
}

func TestSource_Postings(t *testing.T) {
	t.Parallel()

	t.Run("reads the posting with its lists, closing text and dates", func(t *testing.T) {
		t.Parallel()

		postings, err := newSource(t).Postings(t.Context(), "acme")
		if err != nil || len(postings) != 4 {
			t.Fatalf("got %d postings, err = %v; want 4", len(postings), err)
		}

		first := postings[0]
		if first.ExternalID != "5a1c9e2e-1111-4c4a-9d6e-000000000001" || first.Title != "Senior Go Developer" ||
			first.URL != "https://jobs.lever.co/acme/5a1c9e2e-1111-4c4a-9d6e-000000000001" ||
			first.Location != "Berlin; Munich" || first.Company != "" || len(first.Payload) == 0 {
			t.Fatalf("posting = %+v", first)
		}

		if want := time.UnixMilli(1788199939703).UTC(); !first.PostedAt.Equal(want) {
			t.Errorf("posted at = %v, want %v", first.PostedAt, want)
		}

		for _, want := range []string{"Build Go services.", "Requirements & skills", "- PostgreSQL & SQLite",
			"We sponsor visas."} {
			if !strings.Contains(first.Description, want) {
				t.Errorf("description has no %q:\n%s", want, first.Description)
			}
		}
	})

	t.Run("the workplace comes from the posting and else from the location", func(t *testing.T) {
		t.Parallel()

		postings, err := newSource(t).Postings(t.Context(), "acme")
		if err != nil {
			t.Fatalf("postings: %v", err)
		}

		want := []sources.Workplace{
			sources.WorkplaceOnsite, sources.WorkplaceRemote, sources.WorkplaceOnsite, sources.WorkplaceHybrid,
		}
		for i, posting := range postings {
			if posting.Workplace != want[i] {
				t.Errorf("%s: workplace = %q, want %q", posting.Title, posting.Workplace, want[i])
			}
		}

		if !postings[1].PostedAt.IsZero() {
			t.Errorf("a posting without createdAt has the date %v", postings[1].PostedAt)
		}
	})

	t.Run("a site without postings gives no postings and no error", func(t *testing.T) {
		t.Parallel()

		postings, err := newSource(t).Postings(t.Context(), "empty")
		if err != nil || len(postings) != 0 {
			t.Fatalf("postings = %v, err = %v", postings, err)
		}
	})

	t.Run("a response without the postings list is an error, not an empty site", func(t *testing.T) {
		t.Parallel()

		if _, err := newSource(t).Postings(t.Context(), "null"); err == nil {
			t.Fatal("a response without postings was accepted")
		}
	})
}

func TestSource_SlugFromURL(t *testing.T) {
	t.Parallel()

	global := lever.New(http.DefaultClient, lever.Global, testUserAgent)
	eu := lever.New(http.DefaultClient, lever.EU, testUserAgent)

	tests := []struct {
		source *lever.Source
		url    string
		want   string
		wantOK bool
	}{
		{global, "https://jobs.lever.co/acme", "acme", true},
		{global, "https://jobs.lever.co/acme/5a1c9e2e-1111-4c4a-9d6e-000000000001/apply", "acme", true},
		{global, "https://JOBS.lever.co/acme/", "acme", true},
		{global, "https://jobs.eu.lever.co/acme", "", false},
		{global, "https://jobs.lever.co/", "", false},
		{global, "https://example.com/acme", "", false},
		{eu, "https://jobs.eu.lever.co/acme/5a1c9e2e-1111-4c4a-9d6e-000000000001", "acme", true},
		{eu, "https://jobs.lever.co/acme", "", false},
	}

	for _, tt := range tests {
		u, err := url.Parse(tt.url)
		if err != nil {
			t.Fatalf("parse %s: %v", tt.url, err)
		}

		got, ok := tt.source.SlugFromURL(u)
		if ok != tt.wantOK || (ok && got != tt.want) {
			t.Errorf("%s: SlugFromURL(%s) = %q, %v; want %q, %v", tt.source.Info().Name, tt.url, got, ok, tt.want,
				tt.wantOK)
		}
	}
}

func TestSource_Posting(t *testing.T) {
	t.Parallel()

	t.Run("gives one posting of the site", func(t *testing.T) {
		t.Parallel()

		posting, err := newSource(t).Posting(t.Context(), "acme", "5a1c9e2e-1111-4c4a-9d6e-000000000001")
		if err != nil || posting.Title != "Senior Go Developer" || posting.Location != "Berlin; Munich" {
			t.Fatalf("posting = %+v, err = %v", posting, err)
		}
	})

	t.Run("a posting that the site does not have is ErrNotFound", func(t *testing.T) {
		t.Parallel()

		_, err := newSource(t).Posting(t.Context(), "acme", "5a1c9e2e-1111-4c4a-9d6e-00000000ffff")
		if !errors.Is(err, sources.ErrNotFound) || !strings.Contains(err.Error(), "posting 5a1c9e2e") {
			t.Fatalf("err = %v, want ErrNotFound that names the posting", err)
		}
	})

	t.Run("an ID with other characters is rejected without a request", func(t *testing.T) {
		t.Parallel()

		source := lever.New(&http.Client{Transport: failingTransport{t}}, lever.Global, testUserAgent)
		if _, err := source.Posting(t.Context(), "acme", "../apply"); err == nil {
			t.Fatal("the ID was accepted")
		}
	})
}

func TestSource_PostingIDFromURL(t *testing.T) {
	t.Parallel()

	global := lever.New(http.DefaultClient, lever.Global, testUserAgent)
	eu := lever.New(http.DefaultClient, lever.EU, testUserAgent)
	id := "5a1c9e2e-1111-4c4a-9d6e-000000000001"

	tests := []struct {
		source *lever.Source
		url    string
		wantOK bool
	}{
		{global, "https://jobs.lever.co/acme/" + id, true},
		{global, "https://jobs.lever.co/acme/" + id + "/apply?lever-source=LinkedIn", true},
		{eu, "https://jobs.eu.lever.co/acme/" + id, true},
		{global, "https://jobs.eu.lever.co/acme/" + id, false},
		{global, "https://jobs.lever.co/acme", false},
		{global, "https://jobs.lever.co/acme/apply", false},
	}

	for _, tt := range tests {
		u, err := url.Parse(tt.url)
		if err != nil {
			t.Fatalf("parse %s: %v", tt.url, err)
		}

		slug, gotID, ok := tt.source.PostingIDFromURL(u)
		if ok != tt.wantOK || (ok && (slug != "acme" || gotID != id)) {
			t.Errorf("%s: PostingIDFromURL(%s) = %q, %q, %v; want ok %v", tt.source.Info().Name, tt.url, slug, gotID,
				ok, tt.wantOK)
		}
	}
}
