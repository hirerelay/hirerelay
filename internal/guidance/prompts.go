// SPDX-License-Identifier: AGPL-3.0-only

package guidance

import (
	"fmt"
	"strings"
)

// Prompt is a message that a harness shows to the user as a command, such as /daily_search. The MCP server calls Text
// only when the user gave each required argument.
type Prompt struct {
	Name        string
	Title       string
	Description string
	Arguments   []Argument
	Text        TextFunc
}

type Argument struct {
	Name        string
	Description string
	Required    bool
}

// TextFunc makes the message of a prompt from the arguments that the user gave.
type TextFunc func(arguments map[string]string) string

func Prompts() []Prompt {
	return []Prompt{startPrompt(), dailySearchPrompt(), reviewJobsPrompt(), addCompanyPrompt()}
}

func startPrompt() Prompt {
	const text = "Help me set up my job search in hirerelay. Ask me one question at a time.\n\n" +
		"1. Ask what jobs I look for: roles, seniority, places, remote or office work, skills and languages. " +
		"Save my answer with save_search, one saved search for each kind of role.\n" +
		"2. Ask which companies I want to follow. Find the career page of each company on Greenhouse, Lever or " +
		"Ashby and add it with watch_company. If you cannot find it, ask me for the link to a job of the company.\n" +
		"3. Run search_jobs, and show me the new jobs of each saved search: title, company, location, source and url."

	return Prompt{
		Name:        "start",
		Title:       "Set up the job search",
		Description: "Tell what jobs you look for and which companies you follow, then run the first search.",
		Text:        func(map[string]string) string { return text },
	}
}

func dailySearchPrompt() Prompt {
	const text = "Run my daily job search.\n\n" +
		"1. Call search_jobs. If a source failed, tell me in one line which one.\n" +
		"2. For each saved search with new jobs, call list_jobs with the status new and search set to its name.\n" +
		"3. Show each job in one line: title, company, location, source and url. Group the jobs by saved search.\n" +
		"4. Ask me which jobs I want to look at. Change nothing before I decide."

	return Prompt{
		Name:        "daily_search",
		Title:       "Run the daily search",
		Description: "Read the career pages and the job aggregators, then show the new jobs of each saved search.",
		Text:        func(map[string]string) string { return text },
	}
}

func reviewJobsPrompt() Prompt {
	const steps = "2. For each job, call get_job and give a short summary: the role, the company, the place, the " +
		"workplace, the salary if the posting gives it, and the main requirements. Tell what fits and what does " +
		"not.\n" +
		"3. Ask me what to do. Set the status that I choose with update_job: shortlisted if I want to apply, " +
		"dismissed if I do not want the job. Add my reasons to the job as a note.\n" +
		"4. Stop when no new jobs are left or when I say so."

	reviewJobs := func(arguments map[string]string) string {
		search := strings.TrimSpace(arguments["search"])
		if search != "" {
			return fmt.Sprintf("Go through the new jobs of my saved search %q with me, one job at a time.\n\n"+
				"1. Call list_jobs with the status new and search set to %q.\n", search, search) + steps
		}

		return "Go through my new jobs with me, one job at a time.\n\n" +
			"1. Call list_jobs with the status new.\n" + steps
	}

	return Prompt{
		Name:        "review_jobs",
		Title:       "Go through the new jobs",
		Description: "Look at the new jobs one at a time and record what you decide about each one.",
		Arguments: []Argument{{
			Name:        "search",
			Description: "The name of a saved search. Without it, go through all new jobs.",
		}},
		Text: reviewJobs,
	}
}

func addCompanyPrompt() Prompt {
	addCompany := func(arguments map[string]string) string {
		return fmt.Sprintf("Add the company %q to my watchlist.\n\n"+
			"1. If it is a name, find the career page of the company on Greenhouse, Lever or Ashby. If the company "+
			"uses another site for its jobs, tell me that hirerelay cannot read it yet, and stop.\n"+
			"2. Call watch_company with the link to the career page.\n"+
			"3. Call search_jobs, then call list_jobs with the status new and the name of the company as query. "+
			"Show me the new jobs of the company: title, location and url.", strings.TrimSpace(arguments["company"]))
	}

	return Prompt{
		Name:        "add_company",
		Title:       "Follow a company",
		Description: "Add the career page of a company to the watchlist and read its jobs.",
		Arguments: []Argument{{
			Name:        "company",
			Description: "The name of the company or the link to its career page.",
			Required:    true,
		}},
		Text: addCompany,
	}
}
