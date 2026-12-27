// SPDX-License-Identifier: AGPL-3.0-only

package commands

import (
	"context"
	"io"
	"text/tabwriter"

	"github.com/hirerelay/hirerelay/internal/domain"
)

// JobsCommand shows the saved jobs as a table.
type JobsCommand struct {
	jobUseCase JobUseCase
	out        io.Writer
}

func NewJobsCommand(jobUseCase JobUseCase, out io.Writer) *JobsCommand {
	return &JobsCommand{jobUseCase: jobUseCase, out: out}
}

// Run shows the jobs that match the filter. If searchName is not empty, it shows only the jobs of that saved search.
func (c *JobsCommand) Run(ctx context.Context, filter domain.JobFilter, searchName string) error {
	page, err := c.jobUseCase.Matching(ctx, filter, searchName)
	if err != nil {
		return err
	}

	p := &printer{out: c.out}

	if len(page.Jobs) == 0 {
		p.printf("No jobs found.\n")
		return p.err
	}

	table := tabwriter.NewWriter(c.out, 0, 0, 2, ' ', 0)
	tableRows := &printer{out: table}
	tableRows.printf("ID\tSTATUS\tTITLE\tCOMPANY\tSOURCE\tLOCATION\n")

	for _, job := range page.Jobs {
		title := singleLine(job.Title)
		if job.Closed() {
			title += " (closed)"
		}

		row := []any{job.ID, job.Status, title, singleLine(job.Company), job.Source, locationOf(job)}
		tableRows.printf("%d\t%s\t%s\t%s\t%s\t%s\n", row...)
	}

	if tableRows.err != nil {
		return tableRows.err
	}

	if err := table.Flush(); err != nil {
		return err
	}

	if page.HasMore {
		p.printf("More jobs: add --offset %d\n", page.NextOffset)
	}

	return p.err
}
