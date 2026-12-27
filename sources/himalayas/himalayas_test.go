// SPDX-License-Identifier: Apache-2.0

package himalayas_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/hirerelay/hirerelay/sources"
	"github.com/hirerelay/hirerelay/sources/himalayas"
)

const testUserAgent = "hirerelay-test/1 (+https://example.com)"

type fakeHimalayas struct {
	mu       sync.Mutex
	requests []string
	pages    func(query string, page int) []byte
}

func (f *fakeHimalayas) handle(t *testing.T) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.UserAgent() != testUserAgent {
			t.Errorf("request %s with User-Agent %q", r.URL, r.UserAgent())
		}

		f.mu.Lock()
		f.requests = append(f.requests, r.URL.RequestURI())
		f.mu.Unlock()

		parameters := r.URL.Query()
		page, _ := strconv.Atoi(parameters.Get("page"))
		_, _ = w.Write(f.pages(parameters.Get("q"), page))
	}
}

func (f *fakeHimalayas) sent() []string {
	f.mu.Lock()
	defer f.mu.Unlock()

	return slices.Clone(f.requests)
}

func newSource(t *testing.T, pages func(query string, page int) []byte) (*himalayas.Source, *fakeHimalayas) {
	t.Helper()

	fake := &fakeHimalayas{pages: pages}

	server := httptest.NewServer(fake.handle(t))
	t.Cleanup(server.Close)

	return himalayas.New(server.Client(), server.URL, testUserAgent), fake
}

func readFixture(t *testing.T) []byte {
	t.Helper()

	body, err := os.ReadFile("testdata/search.json")
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}

	return body
}

func pageOf(t *testing.T, prefix string, size int) []byte {
	t.Helper()

	jobs := make([]map[string]any, size)
	for i := range jobs {
		jobs[i] = map[string]any{"guid": fmt.Sprintf("https://himalayas.app/%s/%d", prefix, i), "title": "Job"}
	}

	body, err := json.Marshal(map[string]any{"jobs": jobs})
	if err != nil {
		t.Fatalf("marshal page: %v", err)
	}

	return body
}

func TestSource_Info(t *testing.T) {
	t.Parallel()

	info := himalayas.New(http.DefaultClient, himalayas.BaseURL, testUserAgent).Info()
	if info.Name != "himalayas" || info.Kind != sources.KindAggregator || info.MinInterval != time.Hour {
		t.Fatalf("info = %+v, want an aggregator read at most once an hour", info)
	}
}

func TestSource_Postings(t *testing.T) {
	t.Parallel()

	t.Run("searches the newest jobs for the query and reads their fields", func(t *testing.T) {
		t.Parallel()

		fixture := readFixture(t)
		source, fake := newSource(t, func(string, int) []byte { return fixture })

		postings, err := source.Postings(t.Context(), []string{"go developer"})
		if err != nil || len(postings) != 2 {
			t.Fatalf("got %d postings, err = %v; want 2", len(postings), err)
		}

		if sent := fake.sent(); !slices.Equal(sent, []string{"/search?page=1&q=go+developer&sort=recent"}) {
			t.Errorf("requests = %q, want one page because the page is not full", sent)
		}

		first := postings[0]
		if first.ExternalID != "https://himalayas.app/companies/acme/jobs/senior-go-developer" ||
			first.URL != first.ExternalID || first.Title != "Senior Go Developer" || first.Company != "Acme & Sons" ||
			first.Location != "Germany; Cyprus" || first.Workplace != sources.WorkplaceRemote ||
			first.Description != "Build Go services." || len(first.Payload) == 0 {
			t.Fatalf("posting = %+v", first)
		}

		if want := time.Unix(1798388243, 0); !first.PostedAt.Equal(want) {
			t.Errorf("posted at = %v, want %v", first.PostedAt, want)
		}

		if second := postings[1]; second.Location != "Worldwide" || !second.PostedAt.IsZero() {
			t.Errorf("a job without location restrictions and date = %+v", second)
		}
	})

	t.Run("reads at most three pages of each query and stops at a page that is not full", func(t *testing.T) {
		t.Parallel()

		pages := func(query string, page int) []byte {
			if query == "designer" && page == 2 {
				return pageOf(t, query+strconv.Itoa(page), 5)
			}

			return pageOf(t, query+strconv.Itoa(page), 20)
		}
		source, fake := newSource(t, pages)

		postings, err := source.Postings(t.Context(), []string{"developer", " ", "designer"})
		if err != nil || len(postings) != 85 {
			t.Fatalf("got %d postings, err = %v; want 60 + 25", len(postings), err)
		}

		var queries []string
		for _, request := range fake.sent() {
			queries = append(queries, request[strings.Index(request, "page="):])
		}

		want := []string{
			"page=1&q=developer&sort=recent", "page=2&q=developer&sort=recent", "page=3&q=developer&sort=recent",
			"page=1&q=designer&sort=recent", "page=2&q=designer&sort=recent",
		}
		if !slices.Equal(queries, want) {
			t.Errorf("requests = %q, want %q", queries, want)
		}
	})

	t.Run("a job that two queries find comes once", func(t *testing.T) {
		t.Parallel()

		fixture := readFixture(t)
		source, _ := newSource(t, func(string, int) []byte { return fixture })

		postings, err := source.Postings(t.Context(), []string{"go developer", "product manager"})
		if err != nil || len(postings) != 2 {
			t.Fatalf("got %d postings, err = %v; want 2 without repeats", len(postings), err)
		}
	})

	t.Run("without queries reads the newest page of all jobs", func(t *testing.T) {
		t.Parallel()

		fixture := readFixture(t)
		source, fake := newSource(t, func(string, int) []byte { return fixture })

		if _, err := source.Postings(t.Context(), nil); err != nil {
			t.Fatalf("postings: %v", err)
		}

		if sent := fake.sent(); !slices.Equal(sent, []string{"/?limit=20"}) {
			t.Errorf("requests = %q, want the newest page of the feed", sent)
		}
	})

	t.Run("a response without the jobs list is an error, not an empty search", func(t *testing.T) {
		t.Parallel()

		source, _ := newSource(t, func(string, int) []byte { return []byte(`{"totalCount":0}`) })
		if _, err := source.Postings(t.Context(), []string{"go"}); err == nil {
			t.Fatal("a response without jobs was accepted")
		}
	})

	t.Run("a status that is not 200 names the source", func(t *testing.T) {
		t.Parallel()

		handle := func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusTooManyRequests) }
		server := httptest.NewServer(http.HandlerFunc(handle))
		t.Cleanup(server.Close)

		_, err := himalayas.New(server.Client(), server.URL, testUserAgent).Postings(t.Context(), []string{"go"})
		if err == nil || !strings.HasPrefix(err.Error(), "himalayas: ") {
			t.Fatalf("err = %v, want an error of himalayas", err)
		}
	})
}
