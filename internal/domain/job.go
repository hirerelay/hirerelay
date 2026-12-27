// SPDX-License-Identifier: AGPL-3.0-only

// Package domain contains the types of hirerelay and pure functions on them. It does not use the database, the network
// or the file system.
package domain

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
)

// JobStatus is the place of a job in the pipeline of the user. The status does not tell if the posting is open;
// Job.ClosedAt tells that.
type JobStatus string

const (
	StatusNew          JobStatus = "new"
	StatusShortlisted  JobStatus = "shortlisted"
	StatusApplied      JobStatus = "applied"
	StatusContacted    JobStatus = "contacted"
	StatusReplied      JobStatus = "replied"
	StatusInterviewing JobStatus = "interviewing"
	StatusOffer        JobStatus = "offer"
	StatusRejected     JobStatus = "rejected"
	StatusDismissed    JobStatus = "dismissed"
)

var ErrUnknownStatus = errors.New("unknown job status")

var jobStatuses = []JobStatus{
	StatusNew, StatusShortlisted, StatusApplied, StatusContacted, StatusReplied,
	StatusInterviewing, StatusOffer, StatusRejected, StatusDismissed,
}

// JobStatuses returns the statuses in pipeline order.
func JobStatuses() []JobStatus {
	return slices.Clone(jobStatuses)
}

// ActiveJobStatuses returns the statuses in pipeline order without StatusDismissed: a dismissed job is out of the
// pipeline.
func ActiveJobStatuses() []JobStatus {
	isDismissed := func(status JobStatus) bool { return status == StatusDismissed }

	return slices.DeleteFunc(JobStatuses(), isDismissed)
}

func ParseJobStatus(s string) (JobStatus, error) {
	status := JobStatus(strings.ToLower(strings.TrimSpace(s)))
	if !slices.Contains(jobStatuses, status) {
		return "", fmt.Errorf("%w %q; use one of: %s", ErrUnknownStatus, s, joinStrings(jobStatuses))
	}

	return status, nil
}

type Workplace string

const (
	WorkplaceRemote  Workplace = "remote"
	WorkplaceHybrid  Workplace = "hybrid"
	WorkplaceOnsite  Workplace = "onsite"
	WorkplaceUnknown Workplace = "unknown"
)

var ErrUnknownWorkplace = errors.New("unknown workplace")

var workplaces = []Workplace{WorkplaceRemote, WorkplaceHybrid, WorkplaceOnsite, WorkplaceUnknown}

func Workplaces() []Workplace {
	return slices.Clone(workplaces)
}

func ParseWorkplace(s string) (Workplace, error) {
	workplace := Workplace(strings.ToLower(strings.TrimSpace(s)))
	if !slices.Contains(workplaces, workplace) {
		return "", fmt.Errorf("%w %q; use one of: %s", ErrUnknownWorkplace, s, joinStrings(workplaces))
	}

	return workplace, nil
}

// Job is one posting from one source. Source and ExternalID identify it in that source.
type Job struct {
	ID              int64
	Source          string
	ExternalID      string
	URL             string
	Title           string
	Company         string
	Location        string
	Workplace       Workplace
	Description     string
	PostedAt        time.Time
	FirstSeenAt     time.Time
	LastSeenAt      time.Time
	ClosedAt        time.Time
	Status          JobStatus
	StatusChangedAt time.Time
}

// Closed tells that the posting was missing from a complete fetch of its career page.
func (j Job) Closed() bool {
	return !j.ClosedAt.IsZero()
}

// JobFilter selects jobs for a list. If Query is not empty, only the jobs that contain all its words match. Only the
// jobs that meet Criteria match.
type JobFilter struct {
	Statuses []JobStatus
	Query    string
	Criteria JobCriteria
	Limit    int
	Offset   int
}

// JobUpdate changes a job. An empty Status keeps the status; an empty Note adds no note.
type JobUpdate struct {
	Status JobStatus
	Note   string
}

func (u JobUpdate) IsEmpty() bool {
	return u.Status == "" && u.Note == ""
}

type StatusChange struct {
	From      JobStatus
	To        JobStatus
	ChangedAt time.Time
}

type Note struct {
	ID        int64
	Body      string
	CreatedAt time.Time
}

func joinStrings[S ~string](values []S) string {
	parts := make([]string, len(values))
	for i, v := range values {
		parts[i] = string(v)
	}

	return strings.Join(parts, ", ")
}
