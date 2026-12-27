// SPDX-License-Identifier: AGPL-3.0-only

package commands_test

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/hirerelay/hirerelay/internal/commands"
	"github.com/hirerelay/hirerelay/internal/domain"
	"github.com/hirerelay/hirerelay/internal/services"
	"github.com/hirerelay/hirerelay/internal/usecases"
)

type fixedSearch struct {
	report services.SearchReport
}

func (f fixedSearch) Run(context.Context) (services.SearchReport, error) {
	return f.report, nil
}

type fixedSummaries struct {
	summaries []usecases.SearchSummary
}

func (f fixedSummaries) Summaries(context.Context) ([]usecases.SearchSummary, error) {
	return f.summaries, nil
}

func TestSearchCommand(t *testing.T) {
	t.Parallel()

	report := services.SearchReport{Boards: []services.BoardResult{
		{
			Board: domain.Board{Source: "greenhouse", Slug: "acme", Company: "Acme"},
			Sync:  domain.BoardSync{Found: 12, New: 3, Closed: 1},
		},
		{
			Board: domain.Board{Source: "greenhouse", Slug: "zeta", Company: "Zeta\x1b]8;;evil\x07"},
			Err:   errors.New("connection reset\x1b[2J"),
		},
	}}

	summaries := fixedSummaries{summaries: []usecases.SearchSummary{
		{Search: domain.SavedSearch{Name: "product in Cyprus\x1b[31m"}, New: 2},
	}}

	var out bytes.Buffer
	err := commands.NewSearchCommand(fixedSearch{report: report}, summaries, &out).Run(t.Context())

	if !errors.Is(err, commands.ErrSearchIncomplete) || !strings.Contains(err.Error(), "1 of 2 boards") {
		t.Errorf("err = %v, want ErrSearchIncomplete for 1 of 2 boards", err)
	}

	text := out.String()
	wants := []string{
		"12 found, 3 new, 1 closed", "failed: connection reset", "Found 12 jobs: 3 new, 1 closed",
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
