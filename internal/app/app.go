// SPDX-License-Identifier: AGPL-3.0-only

// Package app connects the parts of hirerelay. It has no business logic.
package app

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/urfave/cli/v3"

	"github.com/hirerelay/hirerelay/internal/config"
	"github.com/hirerelay/hirerelay/internal/domain"
	"github.com/hirerelay/hirerelay/internal/harness"
	"github.com/hirerelay/hirerelay/internal/logging"
	"github.com/hirerelay/hirerelay/internal/mcp"
	"github.com/hirerelay/hirerelay/internal/services"
	"github.com/hirerelay/hirerelay/internal/version"
)

// Run does the CLI command in args. It writes the command output to stdout and the logs to stderr. A command that
// uses the database also writes the logs to the log file next to it. The mcp command reads stdin, and the add command
// reads it for --description -.
func Run(ctx context.Context, args []string, stdin io.Reader, stdout, stderr io.Writer) error {
	var rp *ResourceProvider

	calls := &logging.Calls{}
	ctx = calls.Start(ctx)

	openLog := func(ctx context.Context, cmd *cli.Command) (context.Context, error) {
		rp.OpenLog(ctx, commandName(cmd))
		return ctx, nil
	}

	openDatabase := func(ctx context.Context, cmd *cli.Command) (context.Context, error) {
		rp.OpenLog(ctx, commandName(cmd))
		_, err := rp.OpenDatabase(ctx)

		return ctx, err
	}

	root := &cli.Command{
		Name:           "hirerelay",
		Usage:          "local-first job search agent",
		Version:        version.String(),
		Writer:         stdout,
		ErrWriter:      stderr,
		ExitErrHandler: leaveExitToMain,
		Flags: []cli.Flag{
			&cli.StringFlag{
				Name:    "db",
				Usage:   "database file (default: hirerelay.db in the user data folder)",
				Sources: cli.EnvVars("HIRERELAY_DB"),
			},
			&cli.StringFlag{
				Name:    "export-dir",
				Usage:   "folder for the exported files (default: hirerelay in the Documents folder)",
				Sources: cli.EnvVars("HIRERELAY_EXPORT_DIR"),
			},
			&cli.BoolFlag{
				Name:    "verbose",
				Usage:   "log debug details to stderr",
				Sources: cli.EnvVars("HIRERELAY_VERBOSE"),
			},
		},
		Before: func(ctx context.Context, cmd *cli.Command) (context.Context, error) {
			cfg, err := config.Load(cmd.String("db"), cmd.String("export-dir"), cmd.Bool("verbose"))
			if err != nil {
				return ctx, err
			}

			rp = NewResourceProvider(cfg, calls, stdin, stdout, stderr)

			return ctx, nil
		},
		Commands: []*cli.Command{
			{
				Name:   "init",
				Usage:  "create the database",
				Before: openLog,
				Action: func(ctx context.Context, _ *cli.Command) error {
					return rp.InitCommand().Run(ctx)
				},
			},
			{
				Name:  "doctor",
				Usage: "check the installation",
				Action: func(ctx context.Context, _ *cli.Command) error {
					return rp.DoctorCommand().Run(ctx)
				},
			},
			{
				Name:   "jobs",
				Usage:  "list the saved jobs, newest first",
				Before: openDatabase,
				Flags: []cli.Flag{
					&cli.StringSliceFlag{
						Name: "status",
						Usage: "show only the jobs with these statuses, separated with commas " +
							"(default: all but dismissed)",
					},
					&cli.StringFlag{
						Name:    "query",
						Aliases: []string{"q"},
						Usage:   "show only the jobs that contain all these words",
					},
					&cli.StringFlag{
						Name:  "search",
						Usage: "show only the jobs that meet the conditions of this saved search",
					},
					&cli.IntFlag{
						Name:  "limit",
						Value: services.DefaultJobPageSize,
						Usage: fmt.Sprintf("show at most this number of jobs (maximum %d)", services.MaxJobPageSize),
					},
					&cli.IntFlag{Name: "offset", Usage: "skip this number of jobs"},
				},
				Action: func(ctx context.Context, cmd *cli.Command) error {
					filter := domain.JobFilter{
						Statuses: jobStatuses(cmd.StringSlice("status")),
						Query:    cmd.String("query"),
						Limit:    cmd.Int("limit"),
						Offset:   cmd.Int("offset"),
					}

					return rp.JobsCommand().Run(ctx, filter, cmd.String("search"))
				},
			},
			{
				Name:      "job",
				Usage:     "show a job; with flags, change its status or add a note first",
				Before:    openDatabase,
				Arguments: []cli.Argument{&cli.IntArg{Name: "id", UsageText: "<id>"}},
				Flags: []cli.Flag{
					&cli.StringFlag{Name: "status", Usage: "set this status"},
					&cli.StringFlag{Name: "note", Usage: "add this note"},
				},
				Action: func(ctx context.Context, cmd *cli.Command) error {
					return rp.JobCommand().Run(ctx, int64(cmd.IntArg("id")), domain.JobUpdate{
						Status: domain.JobStatus(cmd.String("status")),
						Note:   cmd.String("note"),
					})
				},
			},
			{
				Name: "search",
				Usage: "read the career pages on the watchlist and the job aggregators, and save the new jobs; " +
					"the aggregators need a saved search",
				Before: openDatabase,
				Action: func(ctx context.Context, _ *cli.Command) error {
					return rp.SearchCommand().Run(ctx)
				},
			},
			{
				Name:   "watch",
				Usage:  "show the watchlist: the companies whose career pages the search reads",
				Before: openDatabase,
				Action: func(ctx context.Context, _ *cli.Command) error {
					return rp.WatchlistCommand().Run(ctx)
				},
				Commands: []*cli.Command{
					{
						Name: "add",
						Usage: "add career pages on Greenhouse, Lever or Ashby by URL " +
							"or as source:slug, such as greenhouse:acme or lever:acme",
						Arguments: []cli.Argument{&cli.StringArgs{Name: "address", UsageText: "<address>...", Max: -1}},
						Action: func(ctx context.Context, cmd *cli.Command) error {
							return rp.WatchCommand().Run(ctx, cmd.StringArgs("address"))
						},
					},
					{
						Name:      "remove",
						Usage:     "remove a career page from the watchlist; its saved jobs stay",
						Arguments: []cli.Argument{&cli.IntArg{Name: "id", UsageText: "<id>"}},
						Action: func(ctx context.Context, cmd *cli.Command) error {
							return rp.UnwatchCommand().Run(ctx, int64(cmd.IntArg("id")))
						},
					},
				},
			},
			{
				Name:   "searches",
				Usage:  "show the saved searches with the number of their new jobs",
				Before: openDatabase,
				Action: func(ctx context.Context, _ *cli.Command) error {
					return rp.SavedSearchesCommand().Run(ctx)
				},
				Commands: []*cli.Command{
					{
						Name:        "save",
						Usage:       "save a search; a search with the same name is replaced",
						Description: saveSearchDescription,
						Arguments:   []cli.Argument{&cli.StringArg{Name: "name", UsageText: "<name>"}},
						Flags:       saveSearchFlags(),
						Action: func(ctx context.Context, cmd *cli.Command) error {
							postedWithin, err := domain.ParsePostedWithin(cmd.String("posted-within"))
							if err != nil {
								return err
							}

							return rp.SaveSearchCommand().Run(ctx, cmd.StringArg("name"), domain.JobCriteria{
								Titles:           cmd.StringSlice("title"),
								Keywords:         cmd.StringSlice("keywords"),
								Match:            domain.KeywordMatch(cmd.String("match")),
								Exclusions:       cmd.StringSlice("exclude"),
								Locations:        cmd.StringSlice("location"),
								Workplaces:       workplaces(cmd.StringSlice("workplace")),
								Seniority:        cmd.StringSlice("seniority"),
								Relocation:       cmd.Bool("relocation"),
								PostedWithinDays: postedWithin,
							})
						},
					},
					{
						Name:      "remove",
						Usage:     "remove a saved search; the jobs stay",
						Arguments: []cli.Argument{&cli.StringArg{Name: "name", UsageText: "<name>"}},
						Action: func(ctx context.Context, cmd *cli.Command) error {
							return rp.RemoveSearchCommand().Run(ctx, cmd.StringArg("name"))
						},
					},
				},
			},
			{
				Name:   "profile",
				Usage:  "show your profile; the model of your AI app fills it in from your CV",
				Before: openDatabase,
				Action: func(ctx context.Context, _ *cli.Command) error {
					return rp.ProfileCommand().Run(ctx)
				},
			},
			{
				Name:   "applications",
				Usage:  "list your applications, the last sent or changed first",
				Before: openDatabase,
				Flags: []cli.Flag{
					&cli.StringFlag{Name: "state", Usage: "show only the applications in this state: draft or sent"},
				},
				Action: func(ctx context.Context, cmd *cli.Command) error {
					filter := domain.ApplicationFilter{State: domain.ApplicationState(cmd.String("state"))}

					return rp.ApplicationsCommand().Run(ctx, filter)
				},
				Commands: []*cli.Command{
					{
						Name:      "export",
						Usage:     "write the CV of an application as a PDF file and show its path",
						Arguments: []cli.Argument{&cli.IntArg{Name: "id", UsageText: "<id>"}},
						Action: func(ctx context.Context, cmd *cli.Command) error {
							return rp.ExportApplicationCommand().Run(ctx, int64(cmd.IntArg("id")))
						},
					},
				},
			},
			{
				Name:  "add",
				Usage: "add a job by hand: a link to a posting, or its title and text",
				Description: "If the URL is a job on Greenhouse, Lever or Ashby, hirerelay reads the posting " +
					"from the career page. For any other site, give --title and the text of the posting.",
				Arguments: []cli.Argument{&cli.StringArg{Name: "url", UsageText: "[url]"}},
				Flags: []cli.Flag{
					&cli.StringFlag{Name: "title", Usage: "the job title"},
					&cli.StringFlag{Name: "company", Usage: "the company"},
					&cli.StringFlag{Name: "location", Usage: "the location"},
					&cli.StringFlag{Name: "workplace", Usage: "remote, hybrid or onsite"},
					&cli.StringFlag{Name: "description", Usage: "the text of the posting; - reads it from stdin"},
				},
				Before: openDatabase,
				Action: func(ctx context.Context, cmd *cli.Command) error {
					return rp.AddCommand().Run(ctx, domain.ManualJob{
						URL:         cmd.StringArg("url"),
						Title:       cmd.String("title"),
						Company:     cmd.String("company"),
						Location:    cmd.String("location"),
						Workplace:   domain.Workplace(cmd.String("workplace")),
						Description: cmd.String("description"),
					})
				},
			},
			{
				Name: "connect",
				Usage: "add hirerelay to the MCP servers of an AI harness and its skill to the skills folder of " +
					"the harness; without a harness, show which harnesses have it",
				Arguments: []cli.Argument{&cli.StringArg{Name: "harness", UsageText: "[harness]"}},
				Flags: []cli.Flag{
					&cli.BoolFlag{Name: "dry-run", Usage: "show the change and change nothing"},
				},
				Description: "harnesses: " + harnessNames(),
				Action: func(ctx context.Context, cmd *cli.Command) error {
					return rp.ConnectCommand().Run(ctx, cmd.StringArg("harness"), cmd.Bool("dry-run"))
				},
			},
			{
				Name:   "mcp",
				Usage:  "serve the tools to an AI harness over stdin and stdout; the harness starts this command",
				Before: openDatabase,
				Action: func(ctx context.Context, _ *cli.Command) error {
					return mcp.Run(ctx, rp.MCPServer(), stdin, stdout)
				},
			},
		},
	}

	err := root.Run(ctx, args)
	if rp == nil {
		return err
	}

	return errors.Join(err, rp.Finish(ctx, err))
}

func leaveExitToMain(context.Context, *cli.Command, error) {}

// commandName gives the names of the command that runs, without the name of the program. A Before hook of a parent
// command gets the parent, and the name of the subcommand is then its first argument.
func commandName(cmd *cli.Command) string {
	for {
		sub := cmd.Command(cmd.Args().First())
		if sub == nil {
			return strings.Join(cmd.Path()[1:], " ")
		}

		cmd = sub
	}
}

func harnessNames() string {
	names := harness.Names()

	parts := make([]string, len(names))
	for i, name := range names {
		parts[i] = string(name)
	}

	return strings.Join(parts, ", ")
}

const saveSearchDescription = "A job matches when it meets each condition that you give. Titles, keywords, " +
	"exclusions, locations and seniority are phrases that match whole words, in upper or lower case, with or " +
	"without accents. Separate the phrases of a flag with commas. Give the roles with --title and the skills, " +
	"languages and industries with --keywords."

func saveSearchFlags() []cli.Flag {
	return []cli.Flag{
		&cli.StringSliceFlag{Name: "title", Usage: "the title contains one of these phrases, such as product manager"},
		&cli.StringSliceFlag{Name: "keywords", Usage: "the title or the description contains one of these phrases"},
		&cli.StringFlag{
			Name:  "match",
			Value: string(domain.MatchAny),
			Usage: "any: one keyword is enough; all: each keyword is necessary",
		},
		&cli.StringSliceFlag{Name: "exclude", Usage: "the title and the company contain none of these phrases"},
		&cli.StringSliceFlag{Name: "location", Usage: "the location contains one of these phrases"},
		&cli.StringSliceFlag{
			Name:  "workplace",
			Usage: "remote, hybrid or onsite; a job with an unknown workplace also matches",
		},
		&cli.StringSliceFlag{
			Name:  "seniority",
			Usage: "the title contains one of these phrases, such as senior or lead",
		},
		&cli.BoolFlag{Name: "relocation", Usage: "the posting tells about relocation or visa sponsorship"},
		&cli.StringFlag{Name: "posted-within", Usage: "the job was posted in this number of days, such as 14d"},
	}
}

func workplaces(values []string) []domain.Workplace {
	converted := make([]domain.Workplace, len(values))
	for i, value := range values {
		converted[i] = domain.Workplace(value)
	}

	return converted
}

func jobStatuses(values []string) []domain.JobStatus {
	statuses := make([]domain.JobStatus, len(values))
	for i, value := range values {
		statuses[i] = domain.JobStatus(value)
	}

	return statuses
}
