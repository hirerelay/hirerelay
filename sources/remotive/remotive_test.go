// SPDX-License-Identifier: Apache-2.0

package remotive_test

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/hirerelay/hirerelay/sources"
	"github.com/hirerelay/hirerelay/sources/remotive"
)

const testUserAgent = "hirerelay-test/1 (+https://example.com)"

func newSource(t *testing.T, status int, body []byte) *remotive.Source {
	t.Helper()

	handle := func(w http.ResponseWriter, r *http.Request) {
		if r.UserAgent() != testUserAgent || r.URL.RawQuery != "" {
			t.Errorf("request %s with User-Agent %q", r.URL, r.UserAgent())
		}

		w.WriteHeader(status)
		_, _ = w.Write(body)
	}

	server := httptest.NewServer(http.HandlerFunc(handle))
	t.Cleanup(server.Close)

	return remotive.New(server.Client(), server.URL, testUserAgent)
}

func readFixture(t *testing.T) []byte {
	t.Helper()

	body, err := os.ReadFile("testdata/jobs.json")
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}

	return body
}

func TestSource_Info(t *testing.T) {
	t.Parallel()

	info := remotive.New(http.DefaultClient, remotive.BaseURL, testUserAgent).Info()
	if info.Name != "remotive" || info.Kind != sources.KindAggregator || info.MinInterval != 6*time.Hour {
		t.Fatalf("info = %+v, want an aggregator read at most four times a day", info)
	}
}

func TestSource_Postings(t *testing.T) {
	t.Parallel()

	t.Run("reads every job and does not send the queries", func(t *testing.T) {
		t.Parallel()

		postings, err := newSource(t, http.StatusOK, readFixture(t)).Postings(t.Context(), []string{"go developer"})
		if err != nil || len(postings) != 2 {
			t.Fatalf("got %d postings, err = %v; want 2", len(postings), err)
		}

		first := postings[0]
		if first.ExternalID != "1000001" || first.Title != "Senior Go Developer & Mentor" || first.Company != "Acme" ||
			first.URL != "https://remotive.com/remote-jobs/software-development/senior-go-developer-1000001" ||
			first.Location != "Europe, UK" || first.Workplace != sources.WorkplaceRemote || len(first.Payload) == 0 {
			t.Fatalf("posting = %+v", first)
		}

		if want := time.Date(2026, 12, 18, 17, 17, 18, 0, time.UTC); !first.PostedAt.Equal(want) {
			t.Errorf("posted at = %v, want %v", first.PostedAt, want)
		}

		if want := "Build Go services.\n\n- PostgreSQL\n- We sponsor visas."; first.Description != want {
			t.Errorf("description = %q, want %q", first.Description, want)
		}

		if !postings[1].PostedAt.IsZero() {
			t.Errorf("a job with a date that cannot be read has the date %v", postings[1].PostedAt)
		}
	})

	t.Run("a response without the jobs list is an error, not an empty feed", func(t *testing.T) {
		t.Parallel()

		if _, err := newSource(t, http.StatusOK, []byte(`{"job-count":0}`)).Postings(t.Context(), nil); err == nil {
			t.Fatal("a response without jobs was accepted")
		}
	})

	t.Run("a job without an ID is an error", func(t *testing.T) {
		t.Parallel()

		body := []byte(`{"jobs":[{"title":"Go Developer"}]}`)
		if _, err := newSource(t, http.StatusOK, body).Postings(t.Context(), nil); err == nil {
			t.Fatal("a job without an ID was accepted")
		}
	})

	t.Run("a status that is not 200 is a StatusError that names the source", func(t *testing.T) {
		t.Parallel()

		_, err := newSource(t, http.StatusTooManyRequests, nil).Postings(t.Context(), nil)

		statusErr, ok := errors.AsType[*sources.StatusError](err)
		if !ok || statusErr.Status != http.StatusTooManyRequests || !strings.HasPrefix(err.Error(), "remotive: ") {
			t.Fatalf("err = %v, want a 429 StatusError of remotive", err)
		}
	})
}
