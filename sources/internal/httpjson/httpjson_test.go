// SPDX-License-Identifier: Apache-2.0

package httpjson_test

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/hirerelay/hirerelay/sources"
	"github.com/hirerelay/hirerelay/sources/internal/httpjson"
)

const testUserAgent = "hirerelay-test/1 (+https://example.com)"

func TestGet(t *testing.T) {
	t.Parallel()

	mux := http.NewServeMux()
	mux.HandleFunc("GET /ok", func(w http.ResponseWriter, r *http.Request) {
		if r.UserAgent() != testUserAgent || r.Header.Get("Accept") != "application/json" {
			t.Errorf("headers = %v", r.Header)
		}

		_, _ = w.Write([]byte(`{"name": "Acme"}`))
	})
	mux.HandleFunc("GET /broken", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`<html>`))
	})
	mux.HandleFunc("GET /busy", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Retry-After", "7")
		http.Error(w, "slow down", http.StatusTooManyRequests)
	})

	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)

	get := func(path string, target any) error {
		return httpjson.Get(t.Context(), server.Client(), server.URL+path, testUserAgent, target)
	}

	t.Run("decodes a 200 response", func(t *testing.T) {
		t.Parallel()

		var document struct{ Name string }
		if err := get("/ok", &document); err != nil || document.Name != "Acme" {
			t.Fatalf("document = %+v, err = %v", document, err)
		}
	})

	t.Run("a 404 status is ErrNotFound", func(t *testing.T) {
		t.Parallel()

		if err := get("/missing", &struct{}{}); !errors.Is(err, sources.ErrNotFound) {
			t.Fatalf("err = %v, want ErrNotFound", err)
		}
	})

	t.Run("another status is a StatusError with the delay that the server asked for", func(t *testing.T) {
		t.Parallel()

		var statusErr *sources.StatusError

		err := get("/busy", &struct{}{})
		want := sources.StatusError{Status: http.StatusTooManyRequests, RetryAfter: 7 * time.Second}

		if !errors.As(err, &statusErr) || *statusErr != want {
			t.Fatalf("err = %v, want %+v", err, want)
		}
	})

	t.Run("a body that is not JSON is an error", func(t *testing.T) {
		t.Parallel()

		if err := get("/broken", &struct{}{}); err == nil {
			t.Fatal("a body that is not JSON was accepted")
		}
	})
}
