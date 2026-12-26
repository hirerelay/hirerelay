// SPDX-License-Identifier: AGPL-3.0-only

package domain_test

import (
	"errors"
	"slices"
	"testing"

	"github.com/hirerelay/hirerelay/internal/domain"
)

func TestParseJobStatus(t *testing.T) {
	t.Parallel()

	t.Run("accepts every pipeline status", func(t *testing.T) {
		t.Parallel()

		for _, status := range domain.JobStatuses() {
			got, err := domain.ParseJobStatus(string(status))
			if err != nil {
				t.Fatalf("ParseJobStatus(%q): %v", status, err)
			}

			if got != status {
				t.Fatalf("ParseJobStatus(%q) = %q", status, got)
			}
		}
	})

	t.Run("ignores case and surrounding spaces from people and harnesses", func(t *testing.T) {
		t.Parallel()

		got, err := domain.ParseJobStatus("  Shortlisted ")
		if err != nil || got != domain.StatusShortlisted {
			t.Fatalf("ParseJobStatus = %q, %v; want shortlisted", got, err)
		}
	})

	t.Run("rejects closed, which is a flag and not a status", func(t *testing.T) {
		t.Parallel()

		for _, input := range []string{"closed", "archived", ""} {
			if _, err := domain.ParseJobStatus(input); !errors.Is(err, domain.ErrUnknownStatus) {
				t.Errorf("ParseJobStatus(%q) err = %v, want ErrUnknownStatus", input, err)
			}
		}
	})

	t.Run("the list starts with new and has the nine statuses of the pipeline", func(t *testing.T) {
		t.Parallel()

		statuses := domain.JobStatuses()
		if len(statuses) != 9 || statuses[0] != domain.StatusNew {
			t.Fatalf("JobStatuses() = %v", statuses)
		}
	})
}

func TestParseWorkplace(t *testing.T) {
	t.Parallel()

	for _, workplace := range domain.Workplaces() {
		got, err := domain.ParseWorkplace(string(workplace))
		if err != nil || got != workplace {
			t.Errorf("ParseWorkplace(%q) = %q, %v", workplace, got, err)
		}
	}

	if got, err := domain.ParseWorkplace(" Remote"); err != nil || got != domain.WorkplaceRemote {
		t.Errorf("ParseWorkplace(\" Remote\") = %q, %v; want remote", got, err)
	}

	if _, err := domain.ParseWorkplace("office"); !errors.Is(err, domain.ErrUnknownWorkplace) {
		t.Errorf("ParseWorkplace(\"office\") err = %v, want ErrUnknownWorkplace", err)
	}
}

func TestActiveJobStatuses(t *testing.T) {
	t.Parallel()

	got := domain.ActiveJobStatuses()
	want := slices.DeleteFunc(domain.JobStatuses(), func(status domain.JobStatus) bool {
		return status == domain.StatusDismissed
	})

	if !slices.Equal(got, want) || slices.Contains(got, domain.StatusDismissed) {
		t.Fatalf("ActiveJobStatuses() = %v, want all statuses in pipeline order without dismissed", got)
	}
}

func TestJobUpdate_IsEmpty(t *testing.T) {
	t.Parallel()

	tests := []struct {
		update domain.JobUpdate
		want   bool
	}{
		{domain.JobUpdate{}, true},
		{domain.JobUpdate{Status: domain.StatusApplied}, false},
		{domain.JobUpdate{Note: "Sent CV"}, false},
	}

	for _, tt := range tests {
		if got := tt.update.IsEmpty(); got != tt.want {
			t.Errorf("%+v.IsEmpty() = %t, want %t", tt.update, got, tt.want)
		}
	}
}
