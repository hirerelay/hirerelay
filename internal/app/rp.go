// SPDX-License-Identifier: AGPL-3.0-only

package app

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"os"
	"os/exec"
	"runtime"
	"time"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/hirerelay/hirerelay/internal/commands"
	"github.com/hirerelay/hirerelay/internal/config"
	"github.com/hirerelay/hirerelay/internal/db"
	"github.com/hirerelay/hirerelay/internal/guidance"
	"github.com/hirerelay/hirerelay/internal/harness"
	"github.com/hirerelay/hirerelay/internal/logging"
	"github.com/hirerelay/hirerelay/internal/mcp"
	"github.com/hirerelay/hirerelay/internal/repositories"
	"github.com/hirerelay/hirerelay/internal/services"
	"github.com/hirerelay/hirerelay/internal/tools"
	"github.com/hirerelay/hirerelay/internal/usecases"
	"github.com/hirerelay/hirerelay/internal/version"
	"github.com/hirerelay/hirerelay/sources/ashby"
	"github.com/hirerelay/hirerelay/sources/greenhouse"
	"github.com/hirerelay/hirerelay/sources/hackernews"
	"github.com/hirerelay/hirerelay/sources/himalayas"
	"github.com/hirerelay/hirerelay/sources/jobicy"
	"github.com/hirerelay/hirerelay/sources/lever"
	"github.com/hirerelay/hirerelay/sources/remoteok"
	"github.com/hirerelay/hirerelay/sources/remotive"
)

// requestTimeout limits one HTTP request with its response body. The largest career pages send about 6 MB.
const requestTimeout = time.Minute

// ResourceProvider makes the parts of one run when a command asks for them. The repositories, the services and the
// parts that use them need OpenDatabase first, and OpenLog before it.
type ResourceProvider struct {
	cfg     config.Config
	stdin   io.Reader
	stdout  io.Writer
	stderr  io.Writer
	session string
	calls   *logging.Calls
	logger  *slog.Logger

	logFile  *os.File
	command  string
	started  time.Time
	database *db.Database

	httpClient       *http.Client
	greenhouseSource *greenhouse.Source
	leverSource      *lever.Source
	leverEUSource    *lever.Source
	ashbySource      *ashby.Source
	remotiveSource   *remotive.Source
	remoteOKSource   *remoteok.Source
	jobicySource     *jobicy.Source
	himalayasSource  *himalayas.Source
	hackerNewsSource *hackernews.Source

	jobRepository         *repositories.JobRepository
	careerPageRepository  *repositories.CareerPageRepository
	aggregatorRepository  *repositories.AggregatorRepository
	savedSearchRepository *repositories.SavedSearchRepository
	profileRepository     *repositories.ProfileRepository
	applicationRepository *repositories.ApplicationRepository
	sourceService         *services.SourceService
	jobService            *services.JobService
	watchlistService      *services.WatchlistService
	aggregatorService     *services.AggregatorService
	savedSearchService    *services.SavedSearchService
	profileService        *services.ProfileService
	applicationService    *services.ApplicationService
	exportService         *services.ExportService
	jobUseCase            *usecases.JobUseCase
	watchlistUseCase      *usecases.WatchlistUseCase
	savedSearchUseCase    *usecases.SavedSearchUseCase
	searchUseCase         *usecases.SearchUseCase
	applicationUseCase    *usecases.ApplicationUseCase
	mcpServer             *mcpsdk.Server

	initCommand              *commands.InitCommand
	doctorCommand            *commands.DoctorCommand
	jobsCommand              *commands.JobsCommand
	jobCommand               *commands.JobCommand
	searchCommand            *commands.SearchCommand
	watchlistCommand         *commands.WatchlistCommand
	watchCommand             *commands.WatchCommand
	unwatchCommand           *commands.UnwatchCommand
	connectCommand           *commands.ConnectCommand
	addCommand               *commands.AddCommand
	savedSearchesCommand     *commands.SavedSearchesCommand
	saveSearchCommand        *commands.SaveSearchCommand
	removeSearchCommand      *commands.RemoveSearchCommand
	profileCommand           *commands.ProfileCommand
	applicationsCommand      *commands.ApplicationsCommand
	exportApplicationCommand *commands.ExportApplicationCommand
}

// NewResourceProvider logs only to stderr until OpenLog. The calls number the tool calls of the MCP server.
func NewResourceProvider(
	cfg config.Config, calls *logging.Calls, stdin io.Reader, stdout, stderr io.Writer,
) *ResourceProvider {
	session := logging.NewSessionID()

	return &ResourceProvider{
		cfg:     cfg,
		stdin:   stdin,
		stdout:  stdout,
		stderr:  stderr,
		session: session,
		calls:   calls,
		logger:  logging.New(session, cfg.LogLevel, stderr),
	}
}

// OpenLog makes the logger write to the log file too, and logs the start of the command. It runs one time per run and
// before OpenDatabase, so that the log shows the migrations. If the file does not open, the command goes on and logs
// only to stderr.
func (rp *ResourceProvider) OpenLog(ctx context.Context, command string) {
	if rp.logFile != nil {
		return
	}

	rotateErr := logging.Rotate(rp.cfg.LogPath, logging.RotateSize)

	file, err := logging.OpenFile(rp.cfg.LogPath)
	if err != nil {
		rp.logger.WarnContext(ctx, "the log file did not open; logging only to stderr", "error", err)
		return
	}

	rp.logFile = file
	rp.logger = logging.NewWithFile(rp.session, rp.cfg.LogLevel, rp.stderr, file)
	rp.command = command
	rp.started = time.Now()

	if rotateErr != nil {
		rp.logger.WarnContext(ctx, "the log file did not rotate", "error", rotateErr)
	}

	rp.logger.InfoContext(ctx, "command started",
		"command", command,
		"version", version.String(),
		"platform", runtime.GOOS+"/"+runtime.GOARCH,
		"pid", os.Getpid(),
		"db", rp.cfg.DBPath,
		"export_dir", rp.cfg.ExportDir,
	)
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

func (rp *ResourceProvider) HTTPClient() *http.Client {
	if rp.httpClient == nil {
		rp.httpClient = &http.Client{Timeout: requestTimeout}
	}

	return rp.httpClient
}

func (rp *ResourceProvider) GreenhouseSource() *greenhouse.Source {
	if rp.greenhouseSource == nil {
		rp.greenhouseSource = greenhouse.New(rp.HTTPClient(), greenhouse.BaseURL, version.UserAgent())
	}

	return rp.greenhouseSource
}

func (rp *ResourceProvider) LeverSource() *lever.Source {
	if rp.leverSource == nil {
		rp.leverSource = lever.New(rp.HTTPClient(), lever.Global, version.UserAgent())
	}

	return rp.leverSource
}

func (rp *ResourceProvider) LeverEUSource() *lever.Source {
	if rp.leverEUSource == nil {
		rp.leverEUSource = lever.New(rp.HTTPClient(), lever.EU, version.UserAgent())
	}

	return rp.leverEUSource
}

func (rp *ResourceProvider) AshbySource() *ashby.Source {
	if rp.ashbySource == nil {
		rp.ashbySource = ashby.New(rp.HTTPClient(), ashby.BaseURL, version.UserAgent())
	}

	return rp.ashbySource
}

func (rp *ResourceProvider) RemotiveSource() *remotive.Source {
	if rp.remotiveSource == nil {
		rp.remotiveSource = remotive.New(rp.HTTPClient(), remotive.BaseURL, version.UserAgent())
	}

	return rp.remotiveSource
}

func (rp *ResourceProvider) RemoteOKSource() *remoteok.Source {
	if rp.remoteOKSource == nil {
		rp.remoteOKSource = remoteok.New(rp.HTTPClient(), remoteok.BaseURL, version.UserAgent())
	}

	return rp.remoteOKSource
}

func (rp *ResourceProvider) JobicySource() *jobicy.Source {
	if rp.jobicySource == nil {
		rp.jobicySource = jobicy.New(rp.HTTPClient(), jobicy.BaseURL, version.UserAgent())
	}

	return rp.jobicySource
}

func (rp *ResourceProvider) HimalayasSource() *himalayas.Source {
	if rp.himalayasSource == nil {
		rp.himalayasSource = himalayas.New(rp.HTTPClient(), himalayas.BaseURL, version.UserAgent())
	}

	return rp.himalayasSource
}

func (rp *ResourceProvider) HackerNewsSource() *hackernews.Source {
	if rp.hackerNewsSource == nil {
		rp.hackerNewsSource = hackernews.New(rp.HTTPClient(), hackernews.BaseURL, version.UserAgent())
	}

	return rp.hackerNewsSource
}

func (rp *ResourceProvider) SourceService() *services.SourceService {
	if rp.sourceService == nil {
		careerPageSources := services.NewSourceService(
			rp.GreenhouseSource(),
			rp.LeverSource(),
			rp.LeverEUSource(),
			rp.AshbySource(),
		)
		rp.sourceService = careerPageSources.WithAggregators(
			rp.RemotiveSource(),
			rp.RemoteOKSource(),
			rp.JobicySource(),
			rp.HimalayasSource(),
			rp.HackerNewsSource(),
		)
	}

	return rp.sourceService
}

func (rp *ResourceProvider) CareerPageRepository() *repositories.CareerPageRepository {
	if rp.careerPageRepository == nil {
		rp.careerPageRepository = repositories.NewCareerPageRepository(rp.database)
	}

	return rp.careerPageRepository
}

func (rp *ResourceProvider) WatchlistService() *services.WatchlistService {
	if rp.watchlistService == nil {
		rp.watchlistService = services.NewWatchlistService(rp.CareerPageRepository())
	}

	return rp.watchlistService
}

func (rp *ResourceProvider) AggregatorRepository() *repositories.AggregatorRepository {
	if rp.aggregatorRepository == nil {
		rp.aggregatorRepository = repositories.NewAggregatorRepository(rp.database)
	}

	return rp.aggregatorRepository
}

func (rp *ResourceProvider) AggregatorService() *services.AggregatorService {
	if rp.aggregatorService == nil {
		rp.aggregatorService = services.NewAggregatorService(rp.AggregatorRepository())
	}

	return rp.aggregatorService
}

func (rp *ResourceProvider) JobRepository() *repositories.JobRepository {
	if rp.jobRepository == nil {
		rp.jobRepository = repositories.NewJobRepository(rp.database)
	}

	return rp.jobRepository
}

func (rp *ResourceProvider) JobService() *services.JobService {
	if rp.jobService == nil {
		rp.jobService = services.NewJobService(rp.JobRepository())
	}

	return rp.jobService
}

func (rp *ResourceProvider) SavedSearchRepository() *repositories.SavedSearchRepository {
	if rp.savedSearchRepository == nil {
		rp.savedSearchRepository = repositories.NewSavedSearchRepository(rp.database)
	}

	return rp.savedSearchRepository
}

func (rp *ResourceProvider) SavedSearchService() *services.SavedSearchService {
	if rp.savedSearchService == nil {
		rp.savedSearchService = services.NewSavedSearchService(rp.SavedSearchRepository())
	}

	return rp.savedSearchService
}

func (rp *ResourceProvider) ProfileRepository() *repositories.ProfileRepository {
	if rp.profileRepository == nil {
		rp.profileRepository = repositories.NewProfileRepository(rp.database)
	}

	return rp.profileRepository
}

func (rp *ResourceProvider) ProfileService() *services.ProfileService {
	if rp.profileService == nil {
		rp.profileService = services.NewProfileService(rp.ProfileRepository())
	}

	return rp.profileService
}

func (rp *ResourceProvider) ApplicationRepository() *repositories.ApplicationRepository {
	if rp.applicationRepository == nil {
		rp.applicationRepository = repositories.NewApplicationRepository(rp.database)
	}

	return rp.applicationRepository
}

func (rp *ResourceProvider) ApplicationService() *services.ApplicationService {
	if rp.applicationService == nil {
		rp.applicationService = services.NewApplicationService(rp.ApplicationRepository())
	}

	return rp.applicationService
}

func (rp *ResourceProvider) JobUseCase() *usecases.JobUseCase {
	if rp.jobUseCase == nil {
		rp.jobUseCase = usecases.NewJobUseCase(
			rp.JobService(), rp.ApplicationService(), rp.SavedSearchService(), rp.SourceService())
	}

	return rp.jobUseCase
}

func (rp *ResourceProvider) ExportService() *services.ExportService {
	if rp.exportService == nil {
		rp.exportService = services.NewExportService(rp.logger, rp.cfg.ExportDir)
	}

	return rp.exportService
}

func (rp *ResourceProvider) ApplicationUseCase() *usecases.ApplicationUseCase {
	if rp.applicationUseCase == nil {
		rp.applicationUseCase = usecases.NewApplicationUseCase(
			rp.ApplicationService(), rp.JobService(), rp.ProfileService(), rp.ExportService())
	}

	return rp.applicationUseCase
}

func (rp *ResourceProvider) WatchlistUseCase() *usecases.WatchlistUseCase {
	if rp.watchlistUseCase == nil {
		rp.watchlistUseCase = usecases.NewWatchlistUseCase(rp.SourceService(), rp.WatchlistService())
	}

	return rp.watchlistUseCase
}

func (rp *ResourceProvider) SavedSearchUseCase() *usecases.SavedSearchUseCase {
	if rp.savedSearchUseCase == nil {
		rp.savedSearchUseCase = usecases.NewSavedSearchUseCase(rp.SavedSearchService(), rp.JobService())
	}

	return rp.savedSearchUseCase
}

func (rp *ResourceProvider) SearchUseCase() *usecases.SearchUseCase {
	if rp.searchUseCase == nil {
		rp.searchUseCase = usecases.NewSearchUseCase(
			rp.WatchlistService(),
			rp.AggregatorService(),
			rp.SourceService(),
			rp.JobService(),
			rp.SavedSearchService(),
			usecases.DefaultFetchPolicy(),
			rp.logger,
		)
	}

	return rp.searchUseCase
}

func (rp *ResourceProvider) MCPServer() *mcpsdk.Server {
	if rp.mcpServer == nil {
		registry := tools.New(
			rp.JobService(),
			rp.JobUseCase(),
			rp.WatchlistService(),
			rp.WatchlistUseCase(),
			rp.SearchUseCase(),
			rp.SavedSearchService(),
			rp.SavedSearchUseCase(),
			rp.ProfileService(),
			rp.ApplicationUseCase(),
		)
		rp.mcpServer = mcp.NewServer(rp.logger, rp.calls, version.String(), registry)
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
			rp.cfg.DBPath, rp.cfg.LogPath, db.LatestSchemaVersion(), version.String(), rp.openDatabase, rp.stdout)
	}

	return rp.doctorCommand
}

func (rp *ResourceProvider) JobsCommand() *commands.JobsCommand {
	if rp.jobsCommand == nil {
		rp.jobsCommand = commands.NewJobsCommand(rp.JobUseCase(), rp.stdout)
	}

	return rp.jobsCommand
}

func (rp *ResourceProvider) JobCommand() *commands.JobCommand {
	if rp.jobCommand == nil {
		rp.jobCommand = commands.NewJobCommand(rp.JobService(), rp.JobUseCase(), rp.stdout)
	}

	return rp.jobCommand
}

func (rp *ResourceProvider) SearchCommand() *commands.SearchCommand {
	if rp.searchCommand == nil {
		rp.searchCommand = commands.NewSearchCommand(rp.SearchUseCase(), rp.stdout)
	}

	return rp.searchCommand
}

func (rp *ResourceProvider) WatchlistCommand() *commands.WatchlistCommand {
	if rp.watchlistCommand == nil {
		rp.watchlistCommand = commands.NewWatchlistCommand(rp.WatchlistService(), rp.stdout)
	}

	return rp.watchlistCommand
}

func (rp *ResourceProvider) WatchCommand() *commands.WatchCommand {
	if rp.watchCommand == nil {
		rp.watchCommand = commands.NewWatchCommand(rp.WatchlistUseCase(), rp.stdout)
	}

	return rp.watchCommand
}

func (rp *ResourceProvider) UnwatchCommand() *commands.UnwatchCommand {
	if rp.unwatchCommand == nil {
		rp.unwatchCommand = commands.NewUnwatchCommand(rp.WatchlistService(), rp.stdout)
	}

	return rp.unwatchCommand
}

func (rp *ResourceProvider) AddCommand() *commands.AddCommand {
	if rp.addCommand == nil {
		rp.addCommand = commands.NewAddCommand(rp.JobUseCase(), rp.stdin, rp.stdout)
	}

	return rp.addCommand
}

func (rp *ResourceProvider) SavedSearchesCommand() *commands.SavedSearchesCommand {
	if rp.savedSearchesCommand == nil {
		rp.savedSearchesCommand = commands.NewSavedSearchesCommand(rp.SavedSearchUseCase(), rp.stdout)
	}

	return rp.savedSearchesCommand
}

func (rp *ResourceProvider) SaveSearchCommand() *commands.SaveSearchCommand {
	if rp.saveSearchCommand == nil {
		rp.saveSearchCommand = commands.NewSaveSearchCommand(rp.SavedSearchService(), rp.stdout)
	}

	return rp.saveSearchCommand
}

func (rp *ResourceProvider) RemoveSearchCommand() *commands.RemoveSearchCommand {
	if rp.removeSearchCommand == nil {
		rp.removeSearchCommand = commands.NewRemoveSearchCommand(rp.SavedSearchService(), rp.stdout)
	}

	return rp.removeSearchCommand
}

func (rp *ResourceProvider) ProfileCommand() *commands.ProfileCommand {
	if rp.profileCommand == nil {
		rp.profileCommand = commands.NewProfileCommand(rp.ProfileService(), rp.stdout)
	}

	return rp.profileCommand
}

func (rp *ResourceProvider) ConnectCommand() *commands.ConnectCommand {
	if rp.connectCommand == nil {
		skill := harness.Skill{Name: guidance.SkillName, Content: []byte(guidance.Skill())}
		connector := harness.NewConnector(harness.CurrentEnvironment(), skill, runCommand, exec.LookPath)
		rp.connectCommand = commands.NewConnectCommand(connector, rp.currentServer, rp.stdout)
	}

	return rp.connectCommand
}

func (rp *ResourceProvider) currentServer() (harness.Server, error) {
	defaultDBPath, err := config.DefaultDBPath()
	if err != nil {
		return harness.Server{}, err
	}

	return harness.CurrentServer(rp.cfg.DBPath, defaultDBPath)
}

func runCommand(ctx context.Context, name string, args ...string) ([]byte, error) {
	return exec.CommandContext(ctx, name, args...).CombinedOutput()
}

// Finish logs the end of the command with its error, then closes the database and the log file.
func (rp *ResourceProvider) Finish(ctx context.Context, commandErr error) error {
	var closeErr error

	if rp.database != nil {
		closeErr = rp.database.Close()
	}

	if rp.logFile == nil {
		return closeErr
	}

	attrs := []any{"command", rp.command, "duration_ms", time.Since(rp.started).Milliseconds()}
	if err := errors.Join(commandErr, closeErr); err != nil {
		attrs = append(attrs, "error", err)
	}

	rp.logger.InfoContext(ctx, "command finished", attrs...)

	return errors.Join(closeErr, rp.logFile.Close())
}

func (rp *ResourceProvider) ApplicationsCommand() *commands.ApplicationsCommand {
	if rp.applicationsCommand == nil {
		rp.applicationsCommand = commands.NewApplicationsCommand(rp.ApplicationUseCase(), rp.stdout)
	}

	return rp.applicationsCommand
}

func (rp *ResourceProvider) ExportApplicationCommand() *commands.ExportApplicationCommand {
	if rp.exportApplicationCommand == nil {
		rp.exportApplicationCommand = commands.NewExportApplicationCommand(rp.ApplicationUseCase(), rp.stdout)
	}

	return rp.exportApplicationCommand
}
