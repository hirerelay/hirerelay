// SPDX-License-Identifier: AGPL-3.0-only

package commands

import (
	"context"
	"errors"
	"fmt"
	"io"

	"github.com/hirerelay/hirerelay/internal/domain"
	"github.com/hirerelay/hirerelay/internal/usecases"
)

// readFromInput is the value of --description that reads the text from stdin.
const readFromInput = "-"

var ErrNoJobInput = errors.New("give the URL of a posting, or its title and text: " +
	"hirerelay add <url>, or hirerelay add --title <title> --description - < posting.txt")

// AddCommand saves a job that the user gives by hand and shows it.
type AddCommand struct {
	jobUseCase JobUseCase
	in         io.Reader
	out        io.Writer
}

func NewAddCommand(jobUseCase JobUseCase, in io.Reader, out io.Writer) *AddCommand {
	return &AddCommand{jobUseCase: jobUseCase, in: in, out: out}
}

func (c *AddCommand) Run(ctx context.Context, manual domain.ManualJob) error {
	if manual == (domain.ManualJob{}) {
		return ErrNoJobInput
	}

	if manual.Description == readFromInput {
		text, err := io.ReadAll(c.in)
		if err != nil {
			return fmt.Errorf("read the description from stdin: %w", err)
		}

		manual.Description = string(text)
	}

	added, err := c.jobUseCase.Add(ctx, manual)
	if errors.Is(err, domain.ErrNoJobTitle) {
		return fmt.Errorf("%w: hirerelay cannot read this site, so give --title, and the text with "+
			"--description - < posting.txt", err)
	}

	if err != nil {
		return err
	}

	p := &printer{out: c.out}

	if added.Created {
		p.printf("Added job #%d.\n\n", added.Job.ID)
	} else {
		p.printf("Job #%d is in the list already and did not change.\n\n", added.Job.ID)
	}

	printDetails(p, usecases.JobDetails{JobDetails: added.JobDetails})

	return p.err
}
