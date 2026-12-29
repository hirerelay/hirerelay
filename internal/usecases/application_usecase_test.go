// SPDX-License-Identifier: AGPL-3.0-only

package usecases_test

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/hirerelay/hirerelay/internal/domain"
	"github.com/hirerelay/hirerelay/internal/repositories"
)

func (f fixture) saveApplication(t *testing.T, jobID int64) domain.Application {
	t.Helper()

	application := domain.Application{JobID: jobID, Channel: domain.ChannelEmail, CV: "# Maria"}

	saved, err := f.applicationUseCase.Save(t.Context(), application)
	if err != nil {
		t.Fatalf("save an application for job %d: %v", jobID, err)
	}

	return saved
}

func (f fixture) setStatus(t *testing.T, jobID int64, status domain.JobStatus) {
	t.Helper()

	if _, err := f.jobService.Update(t.Context(), jobID, domain.JobUpdate{Status: status}); err != nil {
		t.Fatalf("set status %s of job %d: %v", status, jobID, err)
	}
}

func TestApplicationUseCase_Save(t *testing.T) {
	t.Parallel()

	t.Run("records the current version of the profile", func(t *testing.T) {
		t.Parallel()

		f := newFixture(t)
		jobID := f.addJob(t, "1", "Product Manager", "Limassol, Cyprus")

		if draft := f.saveApplication(t, jobID); draft.ProfileVersion != 0 {
			t.Fatalf("profile version without a profile = %d, want 0", draft.ProfileVersion)
		}

		profile, _, err := f.profileService.Save(t.Context(), domain.Profile{Name: "Maria"})
		if err != nil {
			t.Fatalf("save the profile: %v", err)
		}

		if draft := f.saveApplication(t, jobID); draft.ProfileVersion != profile.Version {
			t.Fatalf("profile version = %d, want %d", draft.ProfileVersion, profile.Version)
		}
	})

	t.Run("refuses a job that does not exist", func(t *testing.T) {
		t.Parallel()

		f := newFixture(t)

		_, err := f.applicationUseCase.Save(t.Context(), domain.Application{JobID: 99, Channel: domain.ChannelEmail})
		if !errors.Is(err, repositories.ErrNotFound) {
			t.Fatalf("err = %v, want ErrNotFound", err)
		}
	})

	t.Run("refuses an application without a job", func(t *testing.T) {
		t.Parallel()

		f := newFixture(t)

		_, err := f.applicationUseCase.Save(t.Context(), domain.Application{Channel: domain.ChannelEmail})
		if !errors.Is(err, domain.ErrNoApplicationJob) {
			t.Fatalf("err = %v, want ErrNoApplicationJob", err)
		}
	})
}

func TestApplicationUseCase_MarkSent(t *testing.T) {
	t.Parallel()

	t.Run("moves a shortlisted job to applied and records the change", func(t *testing.T) {
		t.Parallel()

		f := newFixture(t)
		jobID := f.addJob(t, "1", "Product Manager", "Limassol, Cyprus")
		f.setStatus(t, jobID, domain.StatusShortlisted)
		draft := f.saveApplication(t, jobID)

		sent, err := f.applicationUseCase.MarkSent(t.Context(), draft.ID)
		if err != nil {
			t.Fatalf("MarkSent: %v", err)
		}

		if !sent.Application.Sent() || sent.Job.ID != jobID || sent.Job.Status != domain.StatusApplied {
			t.Fatalf("MarkSent = %+v; want a sent application and an applied job", sent)
		}

		details, err := f.jobService.Details(t.Context(), jobID)
		if err != nil {
			t.Fatalf("Details: %v", err)
		}

		last := details.History[len(details.History)-1]
		if last.From != domain.StatusShortlisted || last.To != domain.StatusApplied {
			t.Fatalf("last status change = %+v, want shortlisted → applied", last)
		}
	})

	t.Run("keeps the status of a job that is further in the pipeline", func(t *testing.T) {
		t.Parallel()

		f := newFixture(t)
		jobID := f.addJob(t, "1", "Product Manager", "Limassol, Cyprus")
		f.setStatus(t, jobID, domain.StatusInterviewing)
		draft := f.saveApplication(t, jobID)

		sent, err := f.applicationUseCase.MarkSent(t.Context(), draft.ID)
		if err != nil || sent.Job.Status != domain.StatusInterviewing {
			t.Fatalf("MarkSent = %+v, %v; want the job to stay at interviewing", sent, err)
		}
	})

	t.Run("a second call keeps the time of sending", func(t *testing.T) {
		t.Parallel()

		f := newFixture(t)
		draft := f.saveApplication(t, f.addJob(t, "1", "Product Manager", "Limassol, Cyprus"))

		first, err := f.applicationUseCase.MarkSent(t.Context(), draft.ID)
		if err != nil {
			t.Fatalf("first MarkSent: %v", err)
		}

		second, err := f.applicationUseCase.MarkSent(t.Context(), draft.ID)
		if err != nil || !second.Application.SentAt.Equal(first.Application.SentAt) {
			t.Fatalf("second MarkSent = %+v, %v; want the first time of sending", second, err)
		}
	})

	t.Run("refuses an application that does not exist", func(t *testing.T) {
		t.Parallel()

		f := newFixture(t)

		if _, err := f.applicationUseCase.MarkSent(t.Context(), 99); !errors.Is(err, repositories.ErrNotFound) {
			t.Fatalf("err = %v, want ErrNotFound", err)
		}
	})
}

func TestApplicationUseCase_Matching(t *testing.T) {
	t.Parallel()

	f := newFixture(t)
	manager := f.addJob(t, "1", "Product Manager", "Limassol, Cyprus")
	designer := f.addJob(t, "2", "Designer", "Berlin, Germany")
	first := f.saveApplication(t, manager)
	f.saveApplication(t, designer)
	second := f.saveApplication(t, manager)

	if _, err := f.applicationUseCase.MarkSent(t.Context(), first.ID); err != nil {
		t.Fatalf("MarkSent: %v", err)
	}

	all, err := f.applicationUseCase.Matching(t.Context(), domain.ApplicationFilter{})
	if err != nil || len(all) != 3 {
		t.Fatalf("Matching = %+v, %v; want 3 applications", all, err)
	}

	for _, item := range all {
		if item.Job.ID != item.Application.JobID || item.Job.Title == "" {
			t.Errorf("application %d has job %+v, want job %d", item.Application.ID, item.Job, item.Application.JobID)
		}
	}

	drafts, err := f.applicationUseCase.Matching(t.Context(), domain.ApplicationFilter{State: domain.StateDraft})
	if err != nil || len(drafts) != 2 || drafts[0].Application.ID != second.ID {
		t.Fatalf("Matching(draft) = %+v, %v; want 2 drafts, the last change first", drafts, err)
	}
}

func TestJobUseCase_Details(t *testing.T) {
	t.Parallel()

	f := newFixture(t)
	jobID := f.addJob(t, "1", "Product Manager", "Limassol, Cyprus")
	otherJob := f.addJob(t, "2", "Designer", "Berlin, Germany")
	draft := f.saveApplication(t, jobID)
	f.saveApplication(t, otherJob)

	details, err := f.jobUseCase.Details(t.Context(), jobID)
	if err != nil {
		t.Fatalf("Details: %v", err)
	}

	if details.Job.ID != jobID || len(details.Applications) != 1 || details.Applications[0].ID != draft.ID {
		t.Fatalf("Details = %+v; want job %d with application %d", details, jobID, draft.ID)
	}

	if _, err := f.jobUseCase.Details(t.Context(), 99); !errors.Is(err, repositories.ErrNotFound) {
		t.Fatalf("Details of a missing job: err = %v, want ErrNotFound", err)
	}
}

func TestApplicationUseCase_Export(t *testing.T) {
	t.Parallel()

	t.Run("writes the CV of a sent application, named after the user in the profile", func(t *testing.T) {
		t.Parallel()

		f := newFixture(t)
		jobID := f.addJob(t, "1", "Product Manager", "Limassol, Cyprus")

		if _, _, err := f.profileService.Save(t.Context(), domain.Profile{Name: "Maria Ivanova"}); err != nil {
			t.Fatalf("save the profile: %v", err)
		}

		draft := f.saveApplication(t, jobID)
		if _, err := f.applicationUseCase.MarkSent(t.Context(), draft.ID); err != nil {
			t.Fatalf("mark sent: %v", err)
		}

		exported, err := f.applicationUseCase.Export(t.Context(), draft.ID)
		if err != nil {
			t.Fatalf("Export: %v", err)
		}

		folder := fmt.Sprintf("%d Acme Product Manager", draft.ID)
		if want := filepath.Join(f.exportFolder, folder, "Maria_Ivanova_CV.pdf"); exported.CVPath != want {
			t.Fatalf("CVPath = %q, want %q", exported.CVPath, want)
		}

		if exported.Job.ID != jobID || exported.Application.ID != draft.ID {
			t.Fatalf("exported job %d, application %d; want %d, %d",
				exported.Job.ID, exported.Application.ID, jobID, draft.ID)
		}

		if _, err := os.Stat(exported.CVPath); err != nil {
			t.Fatalf("the PDF is not there: %v", err)
		}
	})

	t.Run("an application that does not exist gives ErrNotFound", func(t *testing.T) {
		t.Parallel()

		f := newFixture(t)

		if _, err := f.applicationUseCase.Export(t.Context(), 99); !errors.Is(err, repositories.ErrNotFound) {
			t.Fatalf("err = %v, want ErrNotFound", err)
		}
	})
}
