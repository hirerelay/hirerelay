// SPDX-License-Identifier: AGPL-3.0-only

package commands

import (
	"context"
	"errors"
	"io"
	"strings"

	"github.com/hirerelay/hirerelay/internal/domain"
	"github.com/hirerelay/hirerelay/internal/usecases"
)

var ErrNoJobID = errors.New("give the job ID: hirerelay job <id>")

const noteIndent = "                    "

// JobCommand shows one job. If the update is not empty, JobCommand applies it first.
type JobCommand struct {
	jobService JobService
	jobUseCase JobUseCase
	out        io.Writer
}

func NewJobCommand(jobService JobService, jobUseCase JobUseCase, out io.Writer) *JobCommand {
	return &JobCommand{jobService: jobService, jobUseCase: jobUseCase, out: out}
}

func (c *JobCommand) Run(ctx context.Context, id int64, update domain.JobUpdate) error {
	if id <= 0 {
		return ErrNoJobID
	}

	if !update.IsEmpty() {
		if _, err := c.jobService.Update(ctx, id, update); err != nil {
			return err
		}
	}

	details, err := c.jobUseCase.Details(ctx, id)
	if err != nil {
		return err
	}

	p := &printer{out: c.out}
	printDetails(p, details)

	return p.err
}

func printDetails(p *printer, details usecases.JobDetails) {
	job := details.Job

	p.printf("#%d %s\n", job.ID, singleLine(job.Title))

	if job.Company != "" {
		p.printf("Company:   %s\n", singleLine(job.Company))
	}

	if location := locationOf(job); location != "" {
		p.printf("Location:  %s\n", location)
	}

	p.printf("Status:    %s (since %s)\n", job.Status, formatTime(job.StatusChangedAt))
	if job.URL != "" {
		p.printf("URL:       %s\n", singleLine(job.URL))
	}

	p.printf("Source:    %s, first seen %s\n", job.Source, formatTime(job.FirstSeenAt))

	if !job.PostedAt.IsZero() {
		p.printf("Posted:    %s\n", formatTime(job.PostedAt))
	}

	if job.Closed() {
		p.printf("Closed:    %s, the posting is no longer on its career page\n", formatTime(job.ClosedAt))
	}

	if len(details.Notes) > 0 {
		p.printf("\nNotes:\n")

		for _, note := range details.Notes {
			body := strings.ReplaceAll(multiLine(note.Body), "\n", "\n"+noteIndent)
			p.printf("  %s  %s\n", formatTime(note.CreatedAt), body)
		}
	}

	if len(details.History) > 0 {
		p.printf("\nHistory:\n")

		for _, change := range details.History {
			p.printf("  %s  %s → %s\n", formatTime(change.ChangedAt), change.From, change.To)
		}
	}

	if len(details.Applications) > 0 {
		p.printf("\nApplications:\n")

		for _, application := range details.Applications {
			p.printf("  #%d  %s\n", application.ID, applicationLineOf(application))
		}
	}

	if description := strings.TrimSpace(multiLine(job.Description)); description != "" {
		p.printf("\nDescription:\n%s\n", description)
	}
}
