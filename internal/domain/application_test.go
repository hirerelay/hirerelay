// SPDX-License-Identifier: AGPL-3.0-only

package domain_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/hirerelay/hirerelay/internal/domain"
)

func TestNewApplication(t *testing.T) {
	t.Parallel()

	t.Run("cleans the recipient and the texts and keeps the lines of the texts", func(t *testing.T) {
		t.Parallel()

		got, err := domain.NewApplication(domain.Application{
			JobID:     7,
			Channel:   " Email ",
			Recipient: "  Anna   Petrou <hr@acme.example> ",
			CV:        "\n# Maria\n\n- Go\n",
			Letter:    "  Dear Anna,\n\nI am glad to apply.  ",
		})
		if err != nil {
			t.Fatalf("NewApplication: %v", err)
		}

		want := domain.Application{
			JobID:     7,
			Channel:   domain.ChannelEmail,
			Recipient: "Anna Petrou <hr@acme.example>",
			CV:        "# Maria\n\n- Go",
			Letter:    "Dear Anna,\n\nI am glad to apply.",
		}
		if got != want {
			t.Fatalf("NewApplication = %+v, want %+v", got, want)
		}
	})

	t.Run("accepts an application without texts: the user can apply with a CV of their own", func(t *testing.T) {
		t.Parallel()

		if _, err := domain.NewApplication(domain.Application{JobID: 1, Channel: "linkedin"}); err != nil {
			t.Fatalf("NewApplication: %v", err)
		}
	})

	t.Run("rejects an application without a job", func(t *testing.T) {
		t.Parallel()

		_, err := domain.NewApplication(domain.Application{Channel: "email"})
		if !errors.Is(err, domain.ErrNoApplicationJob) {
			t.Fatalf("err = %v, want ErrNoApplicationJob", err)
		}
	})

	t.Run("rejects an unknown channel and names the valid channels", func(t *testing.T) {
		t.Parallel()

		_, err := domain.NewApplication(domain.Application{JobID: 1, Channel: "telegram"})
		if !errors.Is(err, domain.ErrUnknownChannel) {
			t.Fatalf("err = %v, want ErrUnknownChannel", err)
		}

		if !strings.Contains(err.Error(), "email, career_page, linkedin, aggregator, other") {
			t.Fatalf("err = %v, want the list of channels", err)
		}
	})
}

func TestApplication_State(t *testing.T) {
	t.Parallel()

	draft := domain.Application{}
	if draft.Sent() || draft.State() != domain.StateDraft {
		t.Fatalf("an application without a time of sending: Sent() = %t, State() = %q", draft.Sent(), draft.State())
	}

	sent := domain.Application{SentAt: time.Date(2026, 12, 29, 10, 0, 0, 0, time.UTC)}
	if !sent.Sent() || sent.State() != domain.StateSent {
		t.Fatalf("an application with a time of sending: Sent() = %t, State() = %q", sent.Sent(), sent.State())
	}
}

func TestParseApplicationState(t *testing.T) {
	t.Parallel()

	for _, state := range domain.ApplicationStates() {
		if got, err := domain.ParseApplicationState(" " + strings.ToUpper(string(state))); err != nil || got != state {
			t.Errorf("ParseApplicationState(%q) = %q, %v", state, got, err)
		}
	}

	if _, err := domain.ParseApplicationState("archived"); !errors.Is(err, domain.ErrUnknownApplicationState) {
		t.Fatalf("err = %v, want ErrUnknownApplicationState", err)
	}
}

func TestJobStatus_AfterApplication(t *testing.T) {
	t.Parallel()

	want := map[domain.JobStatus]domain.JobStatus{
		domain.StatusNew:          domain.StatusApplied,
		domain.StatusShortlisted:  domain.StatusApplied,
		domain.StatusApplied:      domain.StatusApplied,
		domain.StatusContacted:    domain.StatusContacted,
		domain.StatusReplied:      domain.StatusReplied,
		domain.StatusInterviewing: domain.StatusInterviewing,
		domain.StatusOffer:        domain.StatusOffer,
		domain.StatusRejected:     domain.StatusApplied,
		domain.StatusDismissed:    domain.StatusApplied,
	}

	for _, status := range domain.JobStatuses() {
		if got := status.AfterApplication(); got != want[status] {
			t.Errorf("%s.AfterApplication() = %s, want %s", status, got, want[status])
		}
	}
}
