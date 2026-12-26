// SPDX-License-Identifier: AGPL-3.0-only

package domain_test

import (
	"testing"

	"github.com/hirerelay/hirerelay/internal/domain"
)

func TestJob_WithBoard(t *testing.T) {
	t.Parallel()

	board := domain.Board{Source: "greenhouse", Slug: "acme", Company: "Acme"}

	t.Run("a job without a company gets the source and the company of the board", func(t *testing.T) {
		t.Parallel()

		job := domain.Job{ExternalID: "1", Title: "Go developer"}.WithBoard(board)
		if job.Source != "greenhouse" || job.Company != "Acme" || job.Title != "Go developer" {
			t.Fatalf("job = %+v", job)
		}
	})

	t.Run("a job with its own company keeps it", func(t *testing.T) {
		t.Parallel()

		job := domain.Job{ExternalID: "1", Company: "Acme Labs"}.WithBoard(board)
		if job.Company != "Acme Labs" {
			t.Fatalf("company = %q, want Acme Labs", job.Company)
		}
	})
}

func TestBoard_String(t *testing.T) {
	t.Parallel()

	if got := (domain.Board{Source: "greenhouse", Slug: "acme"}).String(); got != "greenhouse:acme" {
		t.Fatalf("String() = %q", got)
	}
}

func TestNewBoard(t *testing.T) {
	t.Parallel()

	t.Run("keeps the company name of the source", func(t *testing.T) {
		t.Parallel()

		board := domain.NewBoard("greenhouse", "acme", "Acme")
		if board != (domain.Board{Source: "greenhouse", Slug: "acme", Company: "Acme"}) {
			t.Fatalf("board = %+v", board)
		}
	})

	t.Run("a board without a company name is named after its slug", func(t *testing.T) {
		t.Parallel()

		if board := domain.NewBoard("greenhouse", "acme", ""); board.Company != "acme" {
			t.Fatalf("company = %q, want acme", board.Company)
		}
	})
}
