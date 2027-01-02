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
	return []Prompt{
		startPrompt(),
		updateProfilePrompt(),
		dailySearchPrompt(),
		reviewJobsPrompt(),
		applyPrompt(),
		addCompanyPrompt(),
	}
}

func startPrompt() Prompt {
	const text = "Help me set up my job search in hirerelay. Ask me one question at a time.\n\n" +
		"1. Ask me for my CV. Fill in my profile with only the facts of the CV, show me a short summary, and save " +
		"it with save_profile when I agree.\n" +
		"2. Ask what jobs I look for: roles, seniority, places, remote or office work, skills and languages. " +
		"Suggest the roles that my profile gives. Save my answer with save_search, one saved search for each kind " +
		"of role.\n" +
		"3. Ask which companies I want to follow. Find the career page of each company on Greenhouse, Lever or " +
		"Ashby and add it with watch_company. If you cannot find it, ask me for the link to a job of the company.\n" +
		"4. Run search_jobs, and show me the new jobs of each saved search: title, company, location, source and url."

	return Prompt{
		Name:  "start",
		Title: "Set up the job search",
		Description: "Give your CV, tell what jobs you look for and which companies you follow, then run the first " +
			"search.",
		Text: func(map[string]string) string { return text },
	}
}

func updateProfilePrompt() Prompt {
	const text = "Fill in my hirerelay profile from my CV.\n\n" +
		"1. Call get_profile.\n" +
		"2. If I did not give my CV in this conversation, ask me for it: a file or the text.\n" +
		"3. Fill in each section with only the facts of the CV. Keep each fact of the saved profile that the CV " +
		"does not change.\n" +
		"4. Show me a short summary of the changes, and ask me about the empty sections that matter: my right to " +
		"work, my languages and the countries where I can move.\n" +
		"5. Save with save_profile when I agree."

	return Prompt{
		Name:        "update_profile",
		Title:       "Fill in the profile from a CV",
		Description: "Give your CV; the model fills in your profile and saves it when you agree.",
		Text:        func(map[string]string) string { return text },
	}
}

func dailySearchPrompt() Prompt {
	const text = "Run my daily job search.\n\n" +
		"1. Call search_jobs. If a source failed, tell me in one line which one.\n" +
		"2. For each saved search with new jobs, call list_jobs with the status new and search set to its name.\n" +
		"3. Show each job in one line: title, company, location, source and url. Group the jobs by saved search. " +
		"If I have a profile, put the jobs that fit it best first, with a few words about the fit.\n" +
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
		"workplace, the salary if the posting gives it, and the main requirements. Compare it with my profile: tell " +
		"which requirements I meet, which I do not meet, and each deal-breaker.\n" +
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

func applyPrompt() Prompt {
	const steps = "2. Call get_job and get_profile. If I have no profile, ask me for my CV first. If the job has a " +
		"draft application, continue with it.\n" +
		"3. Tell me which requirements of the job I meet, which I do not meet, and each deal-breaker. My profile can " +
		"miss a fact: ask me about the main requirements that it does not show. Ask me how I apply: by email, on the " +
		"career page, on LinkedIn or in another way, and to whom.\n" +
		"4. Write a CV for the job in Markdown with only the facts of my profile and the facts that I gave you: the " +
		"facts that matter for the job first, in the words of the posting where they are true for me. Do not add a " +
		"skill, experience or result that I do not have. Write a short cover letter, or the text of the email if I " +
		"apply by email. Write in the language of the posting, unless I ask for a different language.\n" +
		"5. Show me the texts, and tell me what you changed against my profile: which facts you put first, which you " +
		"left out and which you worded again. Change the texts as I ask. If I tell you a new fact, use it and offer " +
		"to add it to my profile.\n" +
		"6. Save the texts with save_application.\n" +
		"7. When I need a CV file, call export_application and give me the path of the PDF. If you can make an " +
		"email draft with the letter, offer it, and I attach the PDF. Do not send anything.\n" +
		"8. When I tell you that I sent the application, call mark_application_sent."

	apply := func(arguments map[string]string) string {
		job := strings.TrimSpace(arguments["job"])
		if job != "" {
			findJob := fmt.Sprintf("Help me apply for the job %q.\n\n"+
				"1. If it is a link to a posting, save the posting with add_job: for a job on Greenhouse, Lever or "+
				"Ashby, give only the url; for another site, read the page if you can, or ask me for the text of the "+
				"posting. LinkedIn shows a posting only after a login, so ask me for its text. If it is not a job ID "+
				"or a link, find the job with list_jobs and the words of %q as query.\n", job, job)

			return findJob + steps
		}

		return "Help me apply for a job.\n\n" +
			"1. Call list_jobs with the status shortlisted, and ask me which job I want to apply for.\n" + steps
	}

	return Prompt{
		Name:        "apply",
		Title:       "Apply for a job",
		Description: "Write a CV and a cover letter for a job from your profile, and record the application.",
		Arguments: []Argument{{
			Name: "job",
			Description: "The job ID, the title and the company of the job, or a link to the posting. Without it, " +
				"choose from the shortlist.",
		}},
		Text: apply,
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
