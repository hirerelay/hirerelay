// SPDX-License-Identifier: AGPL-3.0-only

// Package app connects the parts of hirerelay. It has no business logic.
package app

import (
	"context"
	"fmt"
	"io"
	"strings"

	"github.com/urfave/cli/v3"

	"github.com/hirerelay/hirerelay/internal/config"
	"github.com/hirerelay/hirerelay/internal/domain"
	"github.com/hirerelay/hirerelay/internal/harness"
	"github.com/hirerelay/hirerelay/internal/mcp"
	"github.com/hirerelay/hirerelay/internal/services"
	"github.com/hirerelay/hirerelay/internal/version"
)

// Run does the CLI command in args. It writes the command output to stdout and the logs to stderr. The mcp command
// reads stdin, and the add command reads it for --description -.
func Run(ctx context.Context, args []string, stdin io.Reader, stdout, stderr io.Writer) error {
	var rp *ResourceProvider

	openDatabase := func(ctx context.Context, _ *cli.Command) (context.Context, error) {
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
			&cli.BoolFlag{
				Name:    "verbose",
				Usage:   "log debug details to stderr",
				Sources: cli.EnvVars("HIRERELAY_VERBOSE"),
			},
		},
		Before: func(ctx context.Context, cmd *cli.Command) (context.Context, error) {
			cfg, err := config.Load(cmd.String("db"), cmd.Bool("verbose"))
			if err != nil {
				return ctx, err
			}

			rp = NewResourceProvider(cfg, stdin, stdout, stderr)

			return ctx, nil
		},
		After: func(context.Context, *cli.Command) error {
			if rp == nil {
				return nil
			}

			return rp.Close()
		},
		Commands: []*cli.Command{
			{
				Name:  "init",
				Usage: "create the database",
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
					&cli.IntFlag{
						Name:  "limit",
						Value: services.DefaultJobPageSize,
						Usage: fmt.Sprintf("show at most this number of jobs (maximum %d)", services.MaxJobPageSize),
					},
					&cli.IntFlag{Name: "offset", Usage: "skip this number of jobs"},
				},
				Action: func(ctx context.Context, cmd *cli.Command) error {
					return rp.JobsCommand().Run(ctx, domain.JobFilter{
						Statuses: jobStatuses(cmd.StringSlice("status")),
						Query:    cmd.String("query"),
						Limit:    cmd.Int("limit"),
						Offset:   cmd.Int("offset"),
					})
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
				Name:   "search",
				Usage:  "read the job board of every company on the watchlist and save the new jobs",
				Before: openDatabase,
				Action: func(ctx context.Context, _ *cli.Command) error {
					return rp.SearchCommand().Run(ctx)
				},
			},
			{
				Name:   "watch",
				Usage:  "show the watchlist: the companies whose job boards the search reads",
				Before: openDatabase,
				Action: func(ctx context.Context, _ *cli.Command) error {
					return rp.WatchlistCommand().Run(ctx)
				},
				Commands: []*cli.Command{
					{
						Name: "add",
						Usage: "add job boards of Greenhouse, Lever or Ashby by URL " +
							"or as source:slug, such as greenhouse:acme or lever:acme",
						Arguments: []cli.Argument{&cli.StringArgs{Name: "address", UsageText: "<address>...", Max: -1}},
						Action: func(ctx context.Context, cmd *cli.Command) error {
							return rp.WatchCommand().Run(ctx, cmd.StringArgs("address"))
						},
					},
					{
						Name:      "remove",
						Usage:     "remove a board from the watchlist; its saved jobs stay",
						Arguments: []cli.Argument{&cli.IntArg{Name: "id", UsageText: "<id>"}},
						Action: func(ctx context.Context, cmd *cli.Command) error {
							return rp.UnwatchCommand().Run(ctx, int64(cmd.IntArg("id")))
						},
					},
				},
			},
			{
				Name:  "add",
				Usage: "add a job by hand: a link to a posting, or its title and text",
				Description: "If the URL is a job on Greenhouse, Lever or Ashby, hirerelay reads the posting " +
					"from the job board. For any other site, give --title and the text of the posting.",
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
				Usage: "add hirerelay to the MCP servers of an AI harness; " +
					"without a harness, show which harnesses have it",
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

	return root.Run(ctx, args)
}

func leaveExitToMain(context.Context, *cli.Command, error) {}

func harnessNames() string {
	names := harness.Names()

	parts := make([]string, len(names))
	for i, name := range names {
		parts[i] = string(name)
	}

	return strings.Join(parts, ", ")
}

func jobStatuses(values []string) []domain.JobStatus {
	statuses := make([]domain.JobStatus, len(values))
	for i, value := range values {
		statuses[i] = domain.JobStatus(value)
	}

	return statuses
}
