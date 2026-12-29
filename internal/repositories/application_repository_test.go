// SPDX-License-Identifier: AGPL-3.0-only

package repositories_test

import (
	"errors"
	"slices"
	"testing"

	"github.com/hirerelay/hirerelay/internal/db"
	"github.com/hirerelay/hirerelay/internal/domain"
	"github.com/hirerelay/hirerelay/internal/repositories"
)

type applicationFixture struct {
	database     *db.Database
	applications *repositories.ApplicationRepository
	jobs         *repositories.JobRepository
	jobID        int64
}

func newApplicationFixture(t *testing.T) applicationFixture {
	t.Helper()

	database := openDatabase(t)
	jobs := repositories.NewJobRepository(database)

	return applicationFixture{
		database:     database,
		applications: repositories.NewApplicationRepository(database),
		jobs:         jobs,
		jobID:        upsert(t, jobs, posting("1", "Backend engineer")),
	}
}

func (f applicationFixture) add(t *testing.T, application domain.Application) domain.Application {
	t.Helper()

	added, err := f.applications.Add(t.Context(), application)
	if err != nil {
		t.Fatalf("add %+v: %v", application, err)
	}

	return added
}

func (f applicationFixture) markSent(t *testing.T, id int64) domain.Application {
	t.Helper()

	sent, err := f.applications.MarkSent(t.Context(), id)
	if err != nil {
		t.Fatalf("mark application %d as sent: %v", id, err)
	}

	return sent
}

func applicationIDs(applications []domain.Application) []int64 {
	ids := make([]int64, len(applications))
	for i, application := range applications {
		ids[i] = application.ID
	}

	return ids
}

func TestApplicationRepository(t *testing.T) {
	t.Parallel()

	t.Run("adds a draft with every field and the time from the database", func(t *testing.T) {
		t.Parallel()

		f := newApplicationFixture(t)
		profile, _, err := repositories.NewProfileRepository(f.database).Save(
			t.Context(), domain.Profile{Name: "Maria"})
		if err != nil {
			t.Fatalf("save a profile: %v", err)
		}

		added := f.add(t, domain.Application{
			JobID:          f.jobID,
			ProfileVersion: profile.Version,
			Channel:        domain.ChannelEmail,
			Recipient:      "hr@acme.example",
			CV:             "# Maria",
			Letter:         "Dear Anna,",
		})

		got, err := f.applications.ByID(t.Context(), added.ID)
		if err != nil {
			t.Fatalf("ByID: %v", err)
		}

		if got != added || got.JobID != f.jobID || got.ProfileVersion != profile.Version || got.CV != "# Maria" ||
			got.Letter != "Dear Anna," || got.Recipient != "hr@acme.example" || got.Channel != domain.ChannelEmail {
			t.Fatalf("ByID = %+v, want %+v", got, added)
		}

		checkRecent(t, "created_at", got.CreatedAt)
		checkRecent(t, "updated_at", got.UpdatedAt)

		if got.Sent() {
			t.Fatalf("a new application is sent: %v", got.SentAt)
		}
	})

	t.Run("keeps version 0 when the user has no profile", func(t *testing.T) {
		t.Parallel()

		f := newApplicationFixture(t)

		added := f.add(t, domain.Application{JobID: f.jobID, Channel: domain.ChannelLinkedIn})
		if added.ProfileVersion != 0 {
			t.Fatalf("profile version = %d, want 0", added.ProfileVersion)
		}
	})

	t.Run("changes a draft but not a sent application", func(t *testing.T) {
		t.Parallel()

		f := newApplicationFixture(t)
		draft := f.add(t, domain.Application{JobID: f.jobID, Channel: domain.ChannelEmail, CV: "first"})

		draft.Channel, draft.CV, draft.Letter = domain.ChannelCareerPage, "second", "letter"

		updated, err := f.applications.UpdateDraft(t.Context(), draft)
		if err != nil {
			t.Fatalf("UpdateDraft: %v", err)
		}

		if updated.Channel != domain.ChannelCareerPage || updated.CV != "second" || updated.Letter != "letter" ||
			updated.CreatedAt != draft.CreatedAt || updated.UpdatedAt.Before(draft.UpdatedAt) {
			t.Fatalf("UpdateDraft = %+v", updated)
		}

		f.markSent(t, draft.ID)

		draft.CV = "third"
		if _, err := f.applications.UpdateDraft(t.Context(), draft); !errors.Is(err, repositories.ErrNotFound) {
			t.Fatalf("UpdateDraft of a sent application: err = %v, want ErrNotFound", err)
		}
	})

	t.Run("marks an application as sent once and keeps the first time", func(t *testing.T) {
		t.Parallel()

		f := newApplicationFixture(t)
		draft := f.add(t, domain.Application{JobID: f.jobID, Channel: domain.ChannelEmail})

		first := f.markSent(t, draft.ID)
		checkRecent(t, "sent_at", first.SentAt)

		if again := f.markSent(t, draft.ID); !again.SentAt.Equal(first.SentAt) {
			t.Fatalf("second MarkSent: sent_at = %v, want %v", again.SentAt, first.SentAt)
		}

		if _, err := f.applications.MarkSent(t.Context(), 99); !errors.Is(err, repositories.ErrNotFound) {
			t.Fatalf("MarkSent of a missing application: err = %v, want ErrNotFound", err)
		}
	})

	t.Run("gives the applications for one job, oldest first", func(t *testing.T) {
		t.Parallel()

		f := newApplicationFixture(t)
		otherJob := upsert(t, f.jobs, posting("2", "Designer"))
		first := f.add(t, domain.Application{JobID: f.jobID, Channel: domain.ChannelEmail})
		f.add(t, domain.Application{JobID: otherJob, Channel: domain.ChannelEmail})
		second := f.add(t, domain.Application{JobID: f.jobID, Channel: domain.ChannelLinkedIn})

		got, err := f.applications.ForJob(t.Context(), f.jobID)
		if err != nil {
			t.Fatalf("ForJob: %v", err)
		}

		if ids := applicationIDs(got); len(ids) != 2 || ids[0] != first.ID || ids[1] != second.ID {
			t.Fatalf("ForJob = %v, want [%d %d]", ids, first.ID, second.ID)
		}

		none, err := f.applications.ForJob(t.Context(), 99)
		if err != nil || none == nil || len(none) != 0 {
			t.Fatalf("ForJob of a job without applications = %v, %v; want an empty list", none, err)
		}
	})

	t.Run("lists the drafts, the sent applications or all, the last change first", func(t *testing.T) {
		t.Parallel()

		f := newApplicationFixture(t)
		sent := f.add(t, domain.Application{JobID: f.jobID, Channel: domain.ChannelEmail})
		draft := f.add(t, domain.Application{JobID: f.jobID, Channel: domain.ChannelEmail})
		f.markSent(t, sent.ID)

		tests := []struct {
			state domain.ApplicationState
			want  []int64
		}{
			{"", []int64{sent.ID, draft.ID}},
			{domain.StateDraft, []int64{draft.ID}},
			{domain.StateSent, []int64{sent.ID}},
		}

		for _, test := range tests {
			got, err := f.applications.Matching(t.Context(), domain.ApplicationFilter{State: test.state})
			if err != nil {
				t.Fatalf("Matching(%q): %v", test.state, err)
			}

			if ids := applicationIDs(got); !slices.Equal(ids, test.want) {
				t.Errorf("Matching(%q) = %v, want %v", test.state, ids, test.want)
			}
		}
	})
}
