// SPDX-License-Identifier: AGPL-3.0-only

package app

import (
	"context"
	"io"
	"log/slog"

	"github.com/hirerelay/hirerelay/internal/commands"
	"github.com/hirerelay/hirerelay/internal/config"
	"github.com/hirerelay/hirerelay/internal/db"
	"github.com/hirerelay/hirerelay/internal/version"
)

// ResourceProvider makes the parts of one run when a command asks for them.
type ResourceProvider struct {
	cfg    config.Config
	stdout io.Writer
	logger *slog.Logger

	database *db.Database

	initCommand   *commands.Init
	doctorCommand *commands.Doctor
}

func NewResourceProvider(cfg config.Config, stdout, stderr io.Writer) *ResourceProvider {
	return &ResourceProvider{
		cfg:    cfg,
		stdout: stdout,
		logger: slog.New(slog.NewTextHandler(stderr, &slog.HandlerOptions{Level: cfg.LogLevel})),
	}
}

func (rp *ResourceProvider) Database(ctx context.Context) (*db.Database, error) {
	if rp.database == nil {
		database, err := db.Open(ctx, rp.logger, rp.cfg.DBPath)
		if err != nil {
			return nil, err
		}

		rp.database = database
	}

	return rp.database, nil
}

func (rp *ResourceProvider) openDatabase(ctx context.Context) (commands.Database, error) {
	database, err := rp.Database(ctx)
	if err != nil {
		return nil, err
	}

	return database, nil
}

func (rp *ResourceProvider) InitCommand() *commands.Init {
	if rp.initCommand == nil {
		rp.initCommand = commands.NewInit(rp.cfg.DBPath, rp.openDatabase, rp.stdout)
	}

	return rp.initCommand
}

func (rp *ResourceProvider) DoctorCommand() *commands.Doctor {
	if rp.doctorCommand == nil {
		rp.doctorCommand = commands.NewDoctor(rp.cfg.DBPath, db.LatestSchemaVersion(), version.String(), rp.openDatabase, rp.stdout)
	}

	return rp.doctorCommand
}

func (rp *ResourceProvider) Close() error {
	if rp.database == nil {
		return nil
	}

	return rp.database.Close()
}
