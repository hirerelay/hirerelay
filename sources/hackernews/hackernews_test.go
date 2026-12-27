// SPDX-License-Identifier: Apache-2.0

package hackernews_test

import (
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/hirerelay/hirerelay/sources"
	"github.com/hirerelay/hirerelay/sources/hackernews"
)

const testUserAgent = "hirerelay-test/1 (+https://example.com)"

func newSource(t *testing.T, stories, thread []byte) *hackernews.Source {
	t.Helper()

	mux := http.NewServeMux()
	mux.HandleFunc("GET /search_by_date", func(w http.ResponseWriter, r *http.Request) {
		query := r.URL.Query()
		if r.UserAgent() != testUserAgent || query.Get("tags") != "story,author_whoishiring" {
			t.Errorf("request %s with User-Agent %q", r.URL, r.UserAgent())
		}

		_, _ = w.Write(stories)
	})
	mux.HandleFunc("GET /items/9000001", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write(thread)
	})

	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)

	return hackernews.New(server.Client(), server.URL, testUserAgent)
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

	info := hackernews.New(http.DefaultClient, hackernews.BaseURL, testUserAgent).Info()
	if info.Name != "hackernews" || info.Kind != sources.KindAggregator || info.MinInterval != time.Hour {
		t.Fatalf("info = %+v, want an aggregator read at most once an hour", info)
	}
}

func TestSource_Postings(t *testing.T) {
	t.Parallel()

	t.Run("reads the top-level comments of the newest thread of open jobs", func(t *testing.T) {
		t.Parallel()

		source := newSource(t, readFixture(t, "stories.json"), readFixture(t, "thread.json"))

		postings, err := source.Postings(t.Context(), []string{"go developer"})
		if err != nil || len(postings) != 2 {
			t.Fatalf("got %d postings, err = %v; want 2 without the reply and the deleted comment", len(postings), err)
		}

		first := postings[0]
		header := "Acme | Senior Go Developer | Berlin or REMOTE (EU) | Full-time | https://acme.example/jobs"
		if first.ExternalID != "9000011" || first.URL != "https://news.ycombinator.com/item?id=9000011" ||
			first.Title != header || first.Company != "Acme" ||
			first.Location != "Senior Go Developer | Berlin or REMOTE (EU) | Full-time | https://acme.example/jobs" ||
			first.Workplace != sources.WorkplaceRemote {
			t.Fatalf("posting = %+v", first)
		}

		if want := header + "\nWe build payment services in Go.\nEmail jobs@acme.example"; first.Description != want {
			t.Errorf("description = %q, want %q", first.Description, want)
		}

		if want := time.Date(2026, 12, 1, 16, 2, 0, 0, time.UTC); !first.PostedAt.Equal(want) {
			t.Errorf("posted at = %v, want %v", first.PostedAt, want)
		}

		if strings.Contains(string(first.Payload), "children") || !strings.Contains(string(first.Payload), "9000011") {
			t.Errorf("payload = %s, want the comment without its replies", first.Payload)
		}
	})

	t.Run("a first line without fields gives a short title and no company", func(t *testing.T) {
		t.Parallel()

		source := newSource(t, readFixture(t, "stories.json"), readFixture(t, "thread.json"))

		postings, err := source.Postings(t.Context(), nil)
		if err != nil || len(postings) != 2 {
			t.Fatalf("got %d postings, err = %v", len(postings), err)
		}

		second := postings[1]
		if second.Company != "" || second.Location != "" || second.Workplace != sources.WorkplaceUnknown ||
			!strings.HasPrefix(second.Title, "Globex is hiring designers in London") ||
			!strings.HasSuffix(second.Title, "…") || utf8.RuneCountInString(second.Title) > 121 {
			t.Fatalf("posting = %+v", second)
		}
	})

	t.Run("no thread of open jobs among the newest stories is an error", func(t *testing.T) {
		t.Parallel()

		stories := []byte(`{"hits":[{"objectID":"1","title":"Ask HN: Who wants to be hired? (December 2026)"}]}`)

		_, err := newSource(t, stories, nil).Postings(t.Context(), nil)
		if err == nil || !strings.HasPrefix(err.Error(), "hackernews: ") {
			t.Fatalf("err = %v, want an error of hackernews", err)
		}
	})

	t.Run("a thread without the list of comments is an error, not an empty thread", func(t *testing.T) {
		t.Parallel()

		source := newSource(t, readFixture(t, "stories.json"), []byte(`{"id":9000001}`))
		if _, err := source.Postings(t.Context(), nil); err == nil {
			t.Fatal("a thread without comments was accepted")
		}
	})
}
