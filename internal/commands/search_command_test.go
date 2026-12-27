// SPDX-License-Identifier: AGPL-3.0-only

package commands_test

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/hirerelay/hirerelay/internal/commands"
	"github.com/hirerelay/hirerelay/internal/domain"
	"github.com/hirerelay/hirerelay/internal/usecases"
)

type fixedSearch struct {
	report usecases.SearchReport
}

func (f fixedSearch) Run(context.Context) (usecases.SearchReport, error) {
	return f.report, nil
}

func TestSearchCommand(t *testing.T) {
	t.Parallel()

	fetchedAt := time.Date(2026, 12, 27, 9, 30, 0, 0, time.UTC)
	report := usecases.SearchReport{
		CareerPages: []usecases.CareerPageResult{
			{
				CareerPage: domain.CareerPage{Source: "greenhouse", Slug: "acme", Company: "Acme"},
				Sync:       domain.CareerPageSync{Found: 12, New: 3, Closed: 1},
			},
			{
				CareerPage: domain.CareerPage{Source: "greenhouse", Slug: "zeta", Company: "Zeta\x1b]8;;evil\x07"},
				Err:        errors.New("connection reset\x1b[2J"),
			},
		},
		Aggregators: []usecases.AggregatorResult{
			{Aggregator: domain.Aggregator{Name: "remotive"}, Found: 40, Kept: 3, New: 2},
			{Aggregator: domain.Aggregator{Name: "jobicy", MinInterval: time.Hour}, Skip: usecases.SkipRecentFetch,
				FetchedAt: fetchedAt},
			{Aggregator: domain.Aggregator{Name: "remoteok"}, Err: errors.New("blocked\x1b[2J")},
		},
		Searches: []domain.SearchSummary{
			{Search: domain.SavedSearch{Name: "product in Cyprus\x1b[31m"}, New: 2},
		},
	}

	var out bytes.Buffer
	err := commands.NewSearchCommand(fixedSearch{report: report}, &out).Run(t.Context())

	if !errors.Is(err, commands.ErrSearchIncomplete) || !strings.Contains(err.Error(), "2 failed") {
		t.Errorf("err = %v, want ErrSearchIncomplete for 2 failed", err)
	}

	text := out.String()
	skipped := "skipped: read at " + fetchedAt.Local().Format("2006-01-02 15:04") + ", next read after " +
		fetchedAt.Add(time.Hour).Local().Format("2006-01-02 15:04")
	wants := []string{
		"12 found, 3 new, 1 closed", "failed: connection reset", "Found 15 jobs: 5 new, 1 closed",
		"remotive  40 found, 3 meet a saved search, 2 new", skipped, "remoteok  failed: blocked",
		"product in Cyprus [31m: 2 new", "hirerelay jobs --search <name> --status new",
	}
	for _, want := range wants {
		if !strings.Contains(text, want) {
			t.Errorf("output does not contain %q:\n%s", want, text)
		}
	}

	if strings.ContainsAny(text, "\x1b\x07") {
		t.Errorf("output keeps control characters: %q", text)
	}
}

func TestSearchCommand_withoutCareerPagesOrSavedSearches(t *testing.T) {
	t.Parallel()

	report := usecases.SearchReport{
		Aggregators: []usecases.AggregatorResult{
			{Aggregator: domain.Aggregator{Name: "remotive"}, Skip: usecases.SkipNoSavedSearch},
			{Aggregator: domain.Aggregator{Name: "jobicy"}, Skip: usecases.SkipNoSavedSearch},
		},
	}

	var out bytes.Buffer
	if err := commands.NewSearchCommand(fixedSearch{report: report}, &out).Run(t.Context()); err != nil {
		t.Fatalf("run: %v", err)
	}

	text := out.String()
	for _, want := range []string{"The watchlist is empty.", "The aggregators need a saved search.", "Found 0 jobs"} {
		if !strings.Contains(text, want) {
			t.Errorf("output does not contain %q:\n%s", want, text)
		}
	}

	if strings.Contains(text, "remotive") {
		t.Errorf("output lists each skipped aggregator:\n%s", text)
	}
}
