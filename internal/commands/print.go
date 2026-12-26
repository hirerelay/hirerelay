// SPDX-License-Identifier: AGPL-3.0-only

package commands

import (
	"fmt"
	"io"
	"strings"
	"time"
	"unicode"

	"github.com/hirerelay/hirerelay/internal/domain"
)

const displayTimeLayout = "2006-01-02 15:04"

// printer keeps the first write error, so that a command writes many lines and checks one error at the end.
type printer struct {
	out io.Writer
	err error
}

func (p *printer) printf(format string, args ...any) {
	if p.err != nil {
		return
	}

	_, p.err = fmt.Fprintf(p.out, format, args...)
}

// singleLine makes text from outside safe to show on one line of a terminal. Control characters, such as escape
// sequences in a posting, become spaces.
func singleLine(text string) string {
	replaceControl := func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}

		return r
	}

	return strings.Map(replaceControl, text)
}

// multiLine makes text from outside safe to show on many lines of a terminal. It keeps new lines and tabs and removes
// the other control characters.
func multiLine(text string) string {
	dropControl := func(r rune) rune {
		if r == '\n' || r == '\t' || !unicode.IsControl(r) {
			return r
		}

		return -1
	}

	return strings.Map(dropControl, text)
}

// locationOf gives the location of a job and, if it is known, the workplace: "Limassol, Cyprus (hybrid)". If the
// location names the workplace already, locationOf does not add it again.
func locationOf(job domain.Job) string {
	location := singleLine(job.Location)

	switch {
	case job.Workplace == domain.WorkplaceUnknown:
		return location
	case strings.Contains(strings.ToLower(location), string(job.Workplace)):
		return location
	case location == "":
		return string(job.Workplace)
	default:
		return location + " (" + string(job.Workplace) + ")"
	}
}

func formatTime(t time.Time) string {
	return t.Local().Format(displayTimeLayout)
}
