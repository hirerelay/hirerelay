// SPDX-License-Identifier: AGPL-3.0-only

package commands

import (
	"cmp"
	"context"
	"io"
	"slices"
	"strings"

	"github.com/hirerelay/hirerelay/internal/domain"
)

const noProfileHint = "There is no profile yet. Give your CV to the model of your AI app, such as Claude Desktop or " +
	"Codex, and ask it to fill in your hirerelay profile."

// ProfileCommand shows the profile of the user. The model of a harness fills it in from the CV of the user.
type ProfileCommand struct {
	profileService ProfileService
	out            io.Writer
}

func NewProfileCommand(profileService ProfileService, out io.Writer) *ProfileCommand {
	return &ProfileCommand{profileService: profileService, out: out}
}

func (c *ProfileCommand) Run(ctx context.Context) error {
	current, err := c.profileService.Current(ctx)
	if err != nil {
		return err
	}

	p := &printer{out: c.out}

	if current.Version == 0 {
		p.printf("%s\n", noProfileHint)
		return p.err
	}

	printProfile(p, current.Profile)

	missing := "none"
	if sections := current.Profile.MissingSections(); len(sections) > 0 {
		missing = strings.Join(sections, ", ")
	}

	p.printf("\nVersion %d, saved %s. Empty sections: %s\n", current.Version, formatTime(current.SavedAt), missing)

	return p.err
}

func printProfile(p *printer, profile domain.Profile) {
	printLines(p, "", profile.Name, profile.Headline, contactLineOf(profile.Contacts))

	for _, link := range profile.Contacts.Links {
		printLines(p, "", joinNonEmpty(": ", link.Label, link.URL))
	}

	if profile.Summary != "" {
		p.printf("\n%s\n", indent(profile.Summary, "  "))
	}

	if len(profile.Experience) > 0 {
		p.printf("\nExperience:\n")
	}

	for _, job := range profile.Experience {
		printLines(p, "  ", joinNonEmpty(", ", job.Title, job.Company, job.Location, periodOf(job.Start, job.End)))

		if job.Description != "" {
			p.printf("%s\n", indent(job.Description, "    "))
		}

		for _, achievement := range job.Achievements {
			printLines(p, "    - ", achievement)
		}

		printList(p, "    Skills", job.Skills)
	}

	if len(profile.Education) > 0 {
		p.printf("\nEducation:\n")
	}

	for _, education := range profile.Education {
		period := periodOf(education.Start, education.End)
		printLines(p, "  ", joinNonEmpty(", ", education.Degree, education.Field, education.Institution, period))
	}

	p.printf("\n")
	printList(p, "Skills", profile.Skills)
	printList(p, "Languages", languagesOf(profile.Languages))
	printLines(p, "Right to work: ", strings.Join(rightsToWorkOf(profile.WorkAuthorization), "; "))
	printList(p, "Relocation", profile.Preferences.RelocationCountries)
	printLines(p, "Salary: ", profile.Preferences.Salary)

	if profile.Preferences.Notes != "" {
		p.printf("Notes:\n%s\n", indent(profile.Preferences.Notes, "  "))
	}

	for _, section := range profile.Sections {
		p.printf("%s:\n", singleLine(section.Title))

		for _, item := range section.Items {
			printLines(p, "  - ", item)
		}
	}
}

// printLines prints each text that is not empty on its own line after the prefix.
func printLines(p *printer, prefix string, texts ...string) {
	for _, text := range texts {
		if text != "" {
			p.printf("%s%s\n", prefix, singleLine(text))
		}
	}
}

// printList prints the items on one line after the label. It prints nothing for an empty list.
func printList(p *printer, label string, items []string) {
	if len(items) > 0 {
		p.printf("%s: %s\n", label, singleLine(strings.Join(items, ", ")))
	}
}

func contactLineOf(contacts domain.Contacts) string {
	return joinNonEmpty(" · ", joinNonEmpty(", ", contacts.City, contacts.Country), contacts.Email, contacts.Phone)
}

func languagesOf(languages []domain.Language) []string {
	described := make([]string, len(languages))

	for i, language := range languages {
		level := strings.ToUpper(string(language.Level))
		if language.Level == domain.LevelNative {
			level = string(language.Level)
		}

		described[i] = language.Name + " (" + level + ")"
	}

	return described
}

// rightsToWorkOf gives the citizenships and the permits as parts of a sentence, such as "citizen of CY" and "Blue
// Card in DE until 2027-05-31".
func rightsToWorkOf(authorization domain.WorkAuthorization) []string {
	var rights []string

	if len(authorization.Citizenships) > 0 {
		rights = append(rights, "citizen of "+strings.Join(authorization.Citizenships, ", "))
	}

	for _, permit := range authorization.Permits {
		right := joinNonEmpty(" ", cmp.Or(permit.Kind, "permit"), "in", permit.Country)
		if permit.Until != "" {
			right += " until " + permit.Until
		}

		rights = append(rights, right)
	}

	return rights
}

// periodOf gives the dates of a job or a study, such as "2021-03 – now". An empty end means that it did not end.
func periodOf(start, end string) string {
	switch {
	case start == "" && end == "":
		return ""
	case end == "":
		return start + " – now"
	case start == "":
		return "until " + end
	default:
		return start + " – " + end
	}
}

func joinNonEmpty(separator string, parts ...string) string {
	isEmpty := func(part string) bool { return part == "" }

	return strings.Join(slices.DeleteFunc(slices.Clone(parts), isEmpty), separator)
}

// indent puts the prefix before each line of a text from outside, and removes its control characters.
func indent(text, prefix string) string {
	lines := strings.Split(multiLine(text), "\n")
	for i, line := range lines {
		lines[i] = prefix + line
	}

	return strings.Join(lines, "\n")
}
