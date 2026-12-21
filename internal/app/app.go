// SPDX-License-Identifier: AGPL-3.0-only

// Package app connects the parts of hirerelay. It has no business logic.
package app

import (
	"context"
	"io"

	"github.com/urfave/cli/v3"

	"github.com/hirerelay/hirerelay/internal/config"
	"github.com/hirerelay/hirerelay/internal/version"
)

// Run runs the CLI one time. It writes the command output to stdout and the
// logs to stderr.
func Run(ctx context.Context, args []string, stdout, stderr io.Writer) error {
	var rp *ResourceProvider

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

			rp = NewResourceProvider(cfg, stdout, stderr)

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
		},
	}

	return root.Run(ctx, args)
}

func leaveExitToMain(context.Context, *cli.Command, error) {}
