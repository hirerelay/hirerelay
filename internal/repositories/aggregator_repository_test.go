// SPDX-License-Identifier: AGPL-3.0-only

package repositories_test

import (
	"testing"
	"time"

	"github.com/hirerelay/hirerelay/internal/domain"
	"github.com/hirerelay/hirerelay/internal/repositories"
)

func TestAggregatorRepository_LastFetch(t *testing.T) {
	t.Parallel()

	t.Run("an aggregator that was never read has no fetch", func(t *testing.T) {
		t.Parallel()

		repository := repositories.NewAggregatorRepository(openDatabase(t))

		fetch, err := repository.LastFetch(t.Context(), "remotive", time.Hour)
		if err != nil || fetch != (domain.AggregatorFetch{}) {
			t.Fatalf("fetch = %+v, err = %v; want no fetch", fetch, err)
		}
	})

	t.Run("a read is recent within the interval and not after it", func(t *testing.T) {
		t.Parallel()

		repository := repositories.NewAggregatorRepository(openDatabase(t))
		if err := repository.MarkFetched(t.Context(), "remotive"); err != nil {
			t.Fatalf("mark fetched: %v", err)
		}

		fetch, err := repository.LastFetch(t.Context(), "remotive", time.Hour)
		if err != nil || !fetch.Recent {
			t.Fatalf("fetch = %+v, err = %v; want a recent fetch", fetch, err)
		}

		checkRecent(t, "fetched at", fetch.FetchedAt)

		fetch, err = repository.LastFetch(t.Context(), "remotive", 0)
		if err != nil || fetch.Recent || fetch.FetchedAt.IsZero() {
			t.Fatalf("fetch = %+v, err = %v; want a fetch that is not recent without an interval", fetch, err)
		}
	})

	t.Run("a new read replaces the time of the last read of the same aggregator only", func(t *testing.T) {
		t.Parallel()

		repository := repositories.NewAggregatorRepository(openDatabase(t))
		for _, source := range []string{"remotive", "remotive", "jobicy"} {
			if err := repository.MarkFetched(t.Context(), source); err != nil {
				t.Fatalf("mark %s fetched: %v", source, err)
			}
		}

		for _, source := range []string{"remotive", "jobicy"} {
			if fetch, err := repository.LastFetch(t.Context(), source, time.Hour); err != nil || !fetch.Recent {
				t.Errorf("%s: fetch = %+v, err = %v", source, fetch, err)
			}
		}

		if fetch, err := repository.LastFetch(t.Context(), "remoteok", time.Hour); err != nil || fetch.Recent {
			t.Errorf("remoteok: fetch = %+v, err = %v; want no fetch", fetch, err)
		}
	})
}
