// SPDX-License-Identifier: AGPL-3.0-only

package app

import (
	"context"
	"io"
	"log/slog"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/hirerelay/hirerelay/internal/commands"
	"github.com/hirerelay/hirerelay/internal/config"
	"github.com/hirerelay/hirerelay/internal/db"
	"github.com/hirerelay/hirerelay/internal/mcp"
	"github.com/hirerelay/hirerelay/internal/repositories"
	"github.com/hirerelay/hirerelay/internal/services"
	"github.com/hirerelay/hirerelay/internal/tools"
	"github.com/hirerelay/hirerelay/internal/version"
)

// ResourceProvider makes the parts of one run when a command asks for them. The repositories, the services and the
// parts that use them need OpenDatabase first.
type ResourceProvider struct {
	cfg    config.Config
	stdout io.Writer
	logger *slog.Logger

	database *db.Database

	jobRepository *repositories.JobRepository
	jobService    *services.JobService
	mcpServer     *mcpsdk.Server

	initCommand   *commands.InitCommand
	doctorCommand *commands.DoctorCommand
	jobsCommand   *commands.JobsCommand
	jobCommand    *commands.JobCommand
}

func NewResourceProvider(cfg config.Config, stdout, stderr io.Writer) *ResourceProvider {
	return &ResourceProvider{
		cfg:    cfg,
		stdout: stdout,
		logger: slog.New(slog.NewTextHandler(stderr, &slog.HandlerOptions{Level: cfg.LogLevel})),
	}
}

// OpenDatabase opens the database one time per run. If necessary, it creates and migrates the database.
func (rp *ResourceProvider) OpenDatabase(ctx context.Context) (*db.Database, error) {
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
	database, err := rp.OpenDatabase(ctx)
	if err != nil {
		return nil, err
	}

	return database, nil
}

func (rp *ResourceProvider) JobRepository() *repositories.JobRepository {
	if rp.jobRepository == nil {
		rp.jobRepository = repositories.NewJobRepository(rp.database.Pool())
	}

	return rp.jobRepository
}

func (rp *ResourceProvider) JobService() *services.JobService {
	if rp.jobService == nil {
		rp.jobService = services.NewJobService(rp.JobRepository())
	}

	return rp.jobService
}

func (rp *ResourceProvider) MCPServer() *mcpsdk.Server {
	if rp.mcpServer == nil {
		rp.mcpServer = mcp.NewServer(rp.logger, version.String(), tools.New(rp.JobService()))
	}

	return rp.mcpServer
}

func (rp *ResourceProvider) InitCommand() *commands.InitCommand {
	if rp.initCommand == nil {
		rp.initCommand = commands.NewInitCommand(rp.cfg.DBPath, rp.openDatabase, rp.stdout)
	}

	return rp.initCommand
}

func (rp *ResourceProvider) DoctorCommand() *commands.DoctorCommand {
	if rp.doctorCommand == nil {
		rp.doctorCommand = commands.NewDoctorCommand(
			rp.cfg.DBPath, db.LatestSchemaVersion(), version.String(), rp.openDatabase, rp.stdout)
	}

	return rp.doctorCommand
}

func (rp *ResourceProvider) JobsCommand() *commands.JobsCommand {
	if rp.jobsCommand == nil {
		rp.jobsCommand = commands.NewJobsCommand(rp.JobService(), rp.stdout)
	}

	return rp.jobsCommand
}

func (rp *ResourceProvider) JobCommand() *commands.JobCommand {
	if rp.jobCommand == nil {
		rp.jobCommand = commands.NewJobCommand(rp.JobService(), rp.stdout)
	}

	return rp.jobCommand
}

func (rp *ResourceProvider) Close() error {
	if rp.database == nil {
		return nil
	}

	return rp.database.Close()
}
