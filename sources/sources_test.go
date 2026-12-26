// SPDX-License-Identifier: Apache-2.0

package sources_test

import (
	"net/http"
	"testing"
	"time"

	"github.com/hirerelay/hirerelay/sources"
)

func TestWorkplaceFromLocation(t *testing.T) {
	t.Parallel()

	tests := []struct {
		location string
		want     sources.Workplace
	}{
		{"Remote", sources.WorkplaceRemote},
		{"London, Dublin, UK-Remote", sources.WorkplaceRemote},
		{"Dublin or Germany (Berlin or Remote)", sources.WorkplaceRemote},
		{"Limassol, Cyprus (Hybrid)", sources.WorkplaceHybrid},
		{"Hybrid, remote days on Friday", sources.WorkplaceHybrid},
		{"San Francisco, CA", sources.WorkplaceUnknown},
		{"", sources.WorkplaceUnknown},
	}

	for _, tt := range tests {
		if got := sources.WorkplaceFromLocation(tt.location); got != tt.want {
			t.Errorf("WorkplaceFromLocation(%q) = %q, want %q", tt.location, got, tt.want)
		}
	}
}

func TestStatusErrorFrom(t *testing.T) {
	t.Parallel()

	response := func(status int, retryAfter string) *http.Response {
		header := http.Header{}
		if retryAfter != "" {
			header.Set("Retry-After", retryAfter)
		}

		return &http.Response{StatusCode: status, Header: header}
	}

	t.Run("reads the status and a delay in seconds", func(t *testing.T) {
		t.Parallel()

		got := sources.StatusErrorFrom(response(http.StatusTooManyRequests, "7"))
		if got.Status != http.StatusTooManyRequests || got.RetryAfter != 7*time.Second {
			t.Fatalf("status error = %+v", got)
		}

		if got.Error() != "the server answered 429 Too Many Requests" {
			t.Fatalf("message = %q", got.Error())
		}
	})

	t.Run("reads a delay given as a date", func(t *testing.T) {
		t.Parallel()

		at := time.Now().Add(time.Minute).UTC().Format(http.TimeFormat)
		got := sources.StatusErrorFrom(response(http.StatusServiceUnavailable, at))

		if got.RetryAfter < 50*time.Second || got.RetryAfter > time.Minute {
			t.Fatalf("retry after = %v, want about a minute", got.RetryAfter)
		}
	})

	t.Run("a missing, past or broken header gives no delay", func(t *testing.T) {
		t.Parallel()

		past := time.Now().Add(-time.Hour).UTC().Format(http.TimeFormat)
		for _, value := range []string{"", "soon", "-5", past} {
			if got := sources.StatusErrorFrom(response(http.StatusBadGateway, value)); got.RetryAfter != 0 {
				t.Errorf("Retry-After %q: delay = %v, want 0", value, got.RetryAfter)
			}
		}
	})
}

func TestJoinLocations(t *testing.T) {
	t.Parallel()

	got := sources.JoinLocations("Berlin", "", " Munich ", "Berlin", "Remote - Europe")
	if want := "Berlin; Munich; Remote - Europe"; got != want {
		t.Fatalf("JoinLocations = %q, want %q", got, want)
	}

	if got := sources.JoinLocations(); got != "" {
		t.Fatalf("JoinLocations() = %q, want empty", got)
	}
}
