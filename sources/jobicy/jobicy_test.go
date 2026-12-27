// SPDX-License-Identifier: Apache-2.0

package jobicy_test

import (
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/hirerelay/hirerelay/sources"
	"github.com/hirerelay/hirerelay/sources/jobicy"
)

const testUserAgent = "hirerelay-test/1 (+https://example.com)"

type fakeJobicy struct {
	mu   sync.Mutex
	tags []string
}

func (f *fakeJobicy) requestedTags() []string {
	f.mu.Lock()
	defer f.mu.Unlock()

	return slices.Clone(f.tags)
}

func newSource(t *testing.T) (*jobicy.Source, *fakeJobicy) {
	t.Helper()

	pages := map[string][]byte{"": readFixture(t, "page1.json"), "next-1": readFixture(t, "page2.json")}
	fake := &fakeJobicy{}

	handle := func(w http.ResponseWriter, r *http.Request) {
		query := r.URL.Query()
		if r.UserAgent() != testUserAgent || query.Get("count") != "100" {
			t.Errorf("request %s with User-Agent %q", r.URL, r.UserAgent())
		}

		if query.Get("cursor") == "" {
			fake.mu.Lock()
			fake.tags = append(fake.tags, query.Get("tag"))
			fake.mu.Unlock()
		}

		_, _ = w.Write(pages[query.Get("cursor")])
	}

	server := httptest.NewServer(http.HandlerFunc(handle))
	t.Cleanup(server.Close)

	return jobicy.New(server.Client(), server.URL, testUserAgent), fake
}

func newSourceWithBody(t *testing.T, status int, body string) *jobicy.Source {
	t.Helper()

	handle := func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}

	server := httptest.NewServer(http.HandlerFunc(handle))
	t.Cleanup(server.Close)

	return jobicy.New(server.Client(), server.URL, testUserAgent)
}

func readFixture(t *testing.T, name string) []byte {
	t.Helper()

	body, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}

	return body
}

func TestSource_Info(t *testing.T) {
	t.Parallel()

	info := jobicy.New(http.DefaultClient, jobicy.BaseURL, testUserAgent).Info()
	if info.Name != "jobicy" || info.Kind != sources.KindAggregator || info.MinInterval != time.Hour {
		t.Fatalf("info = %+v, want an aggregator read at most once an hour", info)
	}
}

func TestSource_Postings(t *testing.T) {
	t.Parallel()

	t.Run("sends the queries as tags in one request and follows the cursor", func(t *testing.T) {
		t.Parallel()

		source, fake := newSource(t)

		postings, err := source.Postings(t.Context(), []string{"Go Developer", "Product Manager, Payments"})
		if err != nil || len(postings) != 3 {
			t.Fatalf("got %d postings, err = %v; want 3", len(postings), err)
		}

		if tags := fake.requestedTags(); !slices.Equal(tags, []string{"Go Developer,Product Manager Payments"}) {
			t.Errorf("tags = %q, want both queries in one request without the comma of a query", tags)
		}

		first := postings[0]
		if first.ExternalID != "3000001" || first.Title != "Senior Go Developer" || first.Company != "Acme" ||
			first.URL != "https://jobicy.com/jobs/3000001-senior-go-developer" || first.Location != "Europe" ||
			first.Workplace != sources.WorkplaceRemote || first.Description != "Build Go services." ||
			len(first.Payload) == 0 {
			t.Fatalf("posting = %+v", first)
		}

		if want := time.Date(2026, 12, 27, 14, 36, 40, 0, time.UTC); !first.PostedAt.Equal(want) {
			t.Errorf("posted at = %v, want %v", first.PostedAt, want)
		}

		if postings[1].Company != "Globex & Co" || postings[2].ExternalID != "3000003" {
			t.Errorf("postings = %+v", postings[1:])
		}
	})

	t.Run("queries longer together than one tag list go in more requests, and repeats are dropped", func(t *testing.T) {
		t.Parallel()

		source, fake := newSource(t)
		long := strings.Repeat("a", 100)

		postings, err := source.Postings(t.Context(), []string{long, "Go Developer", long + "b", "x"})
		if err != nil || len(postings) != 3 {
			t.Fatalf("got %d postings, err = %v; want 3 without repeats", len(postings), err)
		}

		want := []string{long + ",Go Developer", long + "b"}
		if tags := fake.requestedTags(); !slices.Equal(tags, want) {
			t.Errorf("tags = %q, want %q", tags, want)
		}
	})

	t.Run("without queries asks for all jobs", func(t *testing.T) {
		t.Parallel()

		source, fake := newSource(t)
		if _, err := source.Postings(t.Context(), nil); err != nil {
			t.Fatalf("postings: %v", err)
		}

		if tags := fake.requestedTags(); !slices.Equal(tags, []string{""}) {
			t.Errorf("tags = %q, want one request without a tag", tags)
		}
	})

	t.Run("reads at most three pages of one request", func(t *testing.T) {
		t.Parallel()

		var requests atomic.Int32

		handle := func(w http.ResponseWriter, _ *http.Request) {
			requests.Add(1)
			_, _ = w.Write([]byte(`{"jobs":[],"nextCursor":"more","hasMore":true}`))
		}

		server := httptest.NewServer(http.HandlerFunc(handle))
		t.Cleanup(server.Close)

		if _, err := jobicy.New(server.Client(), server.URL, testUserAgent).Postings(t.Context(), nil); err != nil {
			t.Fatalf("postings: %v", err)
		}

		if sent := requests.Load(); sent != 3 {
			t.Errorf("sent %d requests, want 3", sent)
		}
	})

	t.Run("no jobs for the tags give no postings and no error", func(t *testing.T) {
		t.Parallel()

		body := `{"jobCount":0,"nextCursor":null,"hasMore":false,"jobs":[],"success":true}`

		postings, err := newSourceWithBody(t, http.StatusOK, body).Postings(t.Context(), []string{"nothing"})
		if err != nil || len(postings) != 0 {
			t.Fatalf("postings = %v, err = %v", postings, err)
		}
	})

	t.Run("a response without the jobs list is an error, not an empty feed", func(t *testing.T) {
		t.Parallel()

		if _, err := newSourceWithBody(t, http.StatusOK, `{"success":false}`).Postings(t.Context(), nil); err == nil {
			t.Fatal("a response without jobs was accepted")
		}
	})

	t.Run("a status that is not 200 names the source", func(t *testing.T) {
		t.Parallel()

		_, err := newSourceWithBody(t, http.StatusBadGateway, "").Postings(t.Context(), nil)
		if err == nil || !strings.HasPrefix(err.Error(), "jobicy: ") {
			t.Fatalf("err = %v, want an error of jobicy", err)
		}
	})
}
