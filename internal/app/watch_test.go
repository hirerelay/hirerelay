// SPDX-License-Identifier: AGPL-3.0-only

package app_test

import (
	"errors"
	"log/slog"
	"strconv"
	"strings"
	"testing"

	"github.com/hirerelay/hirerelay/internal/commands"
	"github.com/hirerelay/hirerelay/internal/db"
	"github.com/hirerelay/hirerelay/internal/domain"
	"github.com/hirerelay/hirerelay/internal/repositories"
	"github.com/hirerelay/hirerelay/internal/services"
)

func addCareerPage(t *testing.T, path, slug, company string) domain.CareerPage {
	t.Helper()

	database, err := db.Open(t.Context(), slog.New(slog.DiscardHandler), path)
	if err != nil {
		t.Fatalf("open database: %v", err)
	}

	defer func() {
		if err := database.Close(); err != nil {
			t.Errorf("close database: %v", err)
		}
	}()

	careerPage := domain.CareerPage{Source: "greenhouse", Slug: slug, Company: company}

	added, err := repositories.NewCareerPageRepository(database).Add(t.Context(), careerPage)
	if err != nil {
		t.Fatalf("add career page: %v", err)
	}

	return added
}

func TestWatchCommand(t *testing.T) {
	t.Parallel()

	t.Run("an empty watchlist says how to add a company", func(t *testing.T) {
		t.Parallel()

		out, err := run(t, "--db", dbPath(t), "watch")
		if err != nil || !strings.Contains(out, "hirerelay watch add") {
			t.Fatalf("out = %q, err = %v", out, err)
		}
	})

	t.Run("lists the career pages with company names made safe for the terminal", func(t *testing.T) {
		t.Parallel()

		path := dbPath(t)
		addCareerPage(t, path, "acme", "Acme\x1b[31m Corp")

		out, err := run(t, "--db", path, "watch")
		if err != nil {
			t.Fatalf("watch: %v", err)
		}

		if !strings.Contains(out, "greenhouse:acme") || !strings.Contains(out, "not yet") ||
			strings.Contains(out, "\x1b") {
			t.Fatalf("out = %q", out)
		}
	})

	t.Run("remove takes a career page off the watchlist", func(t *testing.T) {
		t.Parallel()

		path := dbPath(t)
		careerPage := addCareerPage(t, path, "acme", "Acme")

		id := strconv.FormatInt(careerPage.ID, 10)

		if _, err := run(t, "--db", path, "watch", "remove", id); err != nil {
			t.Fatalf("remove: %v", err)
		}

		if _, err := run(t, "--db", path, "watch", "remove", id); !errors.Is(err, repositories.ErrNotFound) {
			t.Fatalf("second remove: err = %v, want ErrNotFound", err)
		}
	})

	t.Run("add without an address and remove without an ID ask for them", func(t *testing.T) {
		t.Parallel()

		path := dbPath(t)

		if _, err := run(t, "--db", path, "watch", "add"); !errors.Is(err, commands.ErrNoAddress) {
			t.Errorf("add: err = %v, want ErrNoAddress", err)
		}

		if _, err := run(t, "--db", path, "watch", "remove"); !errors.Is(err, commands.ErrNoCareerPageID) {
			t.Errorf("remove: err = %v, want ErrNoCareerPageID", err)
		}
	})

	t.Run("add rejects an address of an unsupported site and names the supported form", func(t *testing.T) {
		t.Parallel()

		_, err := run(t, "--db", dbPath(t), "watch", "add", "workable:acme")
		if !errors.Is(err, services.ErrUnknownCareerPage) {
			t.Fatalf("err = %v, want ErrUnknownCareerPage", err)
		}

		for _, form := range []string{"greenhouse:<slug>", "lever:<slug>", "lever-eu:<slug>", "ashby:<slug>"} {
			if !strings.Contains(err.Error(), form) {
				t.Errorf("error does not name %s: %v", form, err)
			}
		}
	})
}

func TestSearchCommand(t *testing.T) {
	t.Parallel()

	out, err := run(t, "--db", dbPath(t), "search")
	if err != nil || !strings.Contains(out, "The watchlist is empty") ||
		!strings.Contains(out, "The aggregators need a saved search") {
		t.Fatalf("out = %q, err = %v; want both hints and no request without a saved search", out, err)
	}
}
