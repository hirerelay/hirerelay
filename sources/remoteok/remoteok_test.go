// SPDX-License-Identifier: Apache-2.0

package remoteok_test

import (
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/hirerelay/hirerelay/sources"
	"github.com/hirerelay/hirerelay/sources/remoteok"
)

const testUserAgent = "hirerelay-test/1 (+https://example.com)"

func newSource(t *testing.T, status int, body []byte) *remoteok.Source {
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

	return remoteok.New(server.Client(), server.URL, testUserAgent)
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

	info := remoteok.New(http.DefaultClient, remoteok.BaseURL, testUserAgent).Info()
	if info.Name != "remoteok" || info.Kind != sources.KindAggregator || info.MinInterval != time.Hour {
		t.Fatalf("info = %+v, want an aggregator read at most once an hour", info)
	}
}

func TestSource_Postings(t *testing.T) {
	t.Parallel()

	t.Run("skips the legal notice and reads the jobs with an ID as text or as a number", func(t *testing.T) {
		t.Parallel()

		postings, err := newSource(t, http.StatusOK, readFixture(t)).Postings(t.Context(), []string{"go developer"})
		if err != nil || len(postings) != 2 {
			t.Fatalf("got %d postings, err = %v; want 2", len(postings), err)
		}

		first := postings[0]
		if first.ExternalID != "2000001" || first.Title != "Senior Go Developer" || first.Company != "Acme" ||
			first.URL != "https://remoteOK.com/remote-jobs/remote-senior-go-developer-acme-2000001" ||
			first.Location != "Europe" || first.Workplace != sources.WorkplaceRemote ||
			first.Description != "Build Go services." || len(first.Payload) == 0 {
			t.Fatalf("posting = %+v", first)
		}

		if want := time.Date(2026, 12, 26, 1, 40, 21, 0, time.UTC); !first.PostedAt.Equal(want) {
			t.Errorf("posted at = %v, want %v", first.PostedAt, want)
		}

		if postings[1].ExternalID != "2000002" || !postings[1].PostedAt.IsZero() {
			t.Errorf("second posting = %+v", postings[1])
		}
	})

	t.Run("a response that is not a list is an error, not an empty feed", func(t *testing.T) {
		t.Parallel()

		for _, body := range []string{`null`, `{"error":"blocked"}`} {
			if _, err := newSource(t, http.StatusOK, []byte(body)).Postings(t.Context(), nil); err == nil {
				t.Errorf("the response %s was accepted", body)
			}
		}
	})

	t.Run("a status that is not 200 names the source", func(t *testing.T) {
		t.Parallel()

		_, err := newSource(t, http.StatusForbidden, nil).Postings(t.Context(), nil)
		if err == nil || !strings.HasPrefix(err.Error(), "remoteok: ") {
			t.Fatalf("err = %v, want an error of remoteok", err)
		}
	})
}
