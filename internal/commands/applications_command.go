// SPDX-License-Identifier: AGPL-3.0-only

package commands

import (
	"context"
	"fmt"
	"io"
	"text/tabwriter"
	"time"

	"github.com/hirerelay/hirerelay/internal/domain"
)

const noApplicationsHint = "There are no applications yet. Ask the model of your AI app to write a CV for a job, " +
	"or to record an application that you sent.\n"

// ApplicationsCommand shows the applications as a table.
type ApplicationsCommand struct {
	applicationUseCase ApplicationUseCase
	out                io.Writer
}

func NewApplicationsCommand(applicationUseCase ApplicationUseCase, out io.Writer) *ApplicationsCommand {
	return &ApplicationsCommand{applicationUseCase: applicationUseCase, out: out}
}

func (c *ApplicationsCommand) Run(ctx context.Context, filter domain.ApplicationFilter) error {
	jobApplications, err := c.applicationUseCase.Matching(ctx, filter)
	if err != nil {
		return err
	}

	p := &printer{out: c.out}

	switch {
	case len(jobApplications) == 0 && filter.State == "":
		p.printf(noApplicationsHint)
		return p.err
	case len(jobApplications) == 0:
		p.printf("No applications found.\n")
		return p.err
	}

	table := tabwriter.NewWriter(c.out, 0, 0, 2, ' ', 0)
	tableRows := &printer{out: table}
	tableRows.printf("ID\tSTATE\tDATE\tCHANNEL\tJOB\tCOMPANY\n")

	for _, jobApplication := range jobApplications {
		application, job := jobApplication.Application, jobApplication.Job

		row := []any{
			application.ID,
			application.State(),
			formatTime(dateOf(application)),
			application.Channel,
			fmt.Sprintf("#%d %s", application.JobID, singleLine(job.Title)),
			singleLine(job.Company),
		}
		tableRows.printf("%d\t%s\t%s\t%s\t%s\t%s\n", row...)
	}

	if tableRows.err != nil {
		return tableRows.err
	}

	return table.Flush()
}

// applicationLineOf gives the state, the channel and the recipient of an application on one line:
// "sent 2026-12-29 12:00, email to hr@acme.example".
func applicationLineOf(application domain.Application) string {
	line := fmt.Sprintf("%s %s, %s", application.State(), formatTime(dateOf(application)), application.Channel)
	if application.Recipient != "" {
		line += " to " + singleLine(application.Recipient)
	}

	return line
}

// dateOf gives the time of sending of a sent application and the time of the last change of a draft.
func dateOf(application domain.Application) time.Time {
	if application.Sent() {
		return application.SentAt
	}

	return application.UpdatedAt
}

// ExportApplicationCommand writes the CV of an application as a PDF file and prints the path of the file.
type ExportApplicationCommand struct {
	applicationUseCase ApplicationUseCase
	out                io.Writer
}

func NewExportApplicationCommand(applicationUseCase ApplicationUseCase, out io.Writer) *ExportApplicationCommand {
	return &ExportApplicationCommand{applicationUseCase: applicationUseCase, out: out}
}

func (c *ExportApplicationCommand) Run(ctx context.Context, id int64) error {
	exported, err := c.applicationUseCase.Export(ctx, id)
	if err != nil {
		return err
	}

	job := exported.Job
	p := &printer{out: c.out}
	p.printf("The CV of application %d for %s at %s is in:\n", id, singleLine(job.Title), singleLine(job.Company))
	p.printf("%s\n", singleLine(exported.CVPath))

	return p.err
}
