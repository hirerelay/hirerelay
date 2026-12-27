// SPDX-License-Identifier: AGPL-3.0-only

package app_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/hirerelay/hirerelay/internal/domain"
	"github.com/hirerelay/hirerelay/internal/repositories"
)

func TestSearchesCommand(t *testing.T) {
	t.Parallel()

	t.Run("saves a search, shows its new jobs, lists only its jobs and removes it", func(t *testing.T) {
		t.Parallel()

		path := dbPath(t)
		addJob(t, path, "Senior Product Manager")
		addJob(t, path, "Product Intern")
		addJob(t, path, "Backend Engineer")

		saved, err := run(t, "--db", path, "searches", "save", "product in Cyprus",
			"--title", "product manager,product owner", "--keywords", "go,python", "--exclude", "intern",
			"--location", "Cyprus", "--workplace", "remote,hybrid", "--seniority", "senior", "--posted-within", "14d")
		if err != nil {
			t.Fatalf("save: %v", err)
		}

		wantSaved := `Saved search "product in Cyprus": titles: product manager, product owner; ` +
			`keywords (any): go, python; exclude: intern; locations: Cyprus; workplaces: remote, hybrid; ` +
			`seniority: senior; posted within 14 days`
		if !strings.Contains(saved, wantSaved) {
			t.Errorf("save output does not contain %q:\n%s", wantSaved, saved)
		}

		listed, err := run(t, "--db", path, "searches")
		if err != nil || !strings.Contains(listed, "product in Cyprus  1") {
			t.Errorf("searches: err = %v, output:\n%s", err, listed)
		}

		jobs, err := run(t, "--db", path, "jobs", "--search", "PRODUCT IN CYPRUS")
		if err != nil || !strings.Contains(jobs, "Senior Product Manager") || strings.Contains(jobs, "Intern") ||
			strings.Contains(jobs, "Backend") {
			t.Errorf("jobs --search: err = %v, output:\n%s", err, jobs)
		}

		replaced, err := run(t, "--db", path, "searches", "save", "product in Cyprus", "--relocation")
		if err != nil || !strings.Contains(replaced, `Replaced search "product in Cyprus": relocation`) {
			t.Errorf("second save: err = %v, output:\n%s", err, replaced)
		}

		removed, err := run(t, "--db", path, "searches", "remove", "product in cyprus")
		if err != nil || !strings.Contains(removed, `Removed search "product in cyprus". The jobs stay.`) {
			t.Errorf("remove: err = %v, output:\n%s", err, removed)
		}

		empty, err := run(t, "--db", path, "searches")
		if err != nil || !strings.Contains(empty, "There are no saved searches.") {
			t.Errorf("searches after the remove: err = %v, output:\n%s", err, empty)
		}
	})

	t.Run("wrong input gives an error that tells what to give", func(t *testing.T) {
		t.Parallel()

		path := dbPath(t)

		for _, tc := range []struct {
			args []string
			want error
		}{
			{[]string{"searches", "save", "empty"}, domain.ErrNoConditions},
			{[]string{"searches", "save", "--keywords", "go"}, domain.ErrNoSearchName},
			{[]string{"searches", "save", "x", "--posted-within", "2w"}, domain.ErrInvalidPostedWithin},
			{[]string{"searches", "save", "x", "--workplace", "office"}, domain.ErrUnknownWorkplace},
			{[]string{"searches", "remove", "missing"}, repositories.ErrNotFound},
			{[]string{"jobs", "--search", "missing"}, repositories.ErrNotFound},
		} {
			if _, err := run(t, append([]string{"--db", path}, tc.args...)...); !errors.Is(err, tc.want) {
				t.Errorf("%v: err = %v, want %v", tc.args, err, tc.want)
			}
		}
	})
}
