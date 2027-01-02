// SPDX-License-Identifier: AGPL-3.0-only

// Package config gives the settings for one run. The settings come from the global flags and from the HIRERELAY_*
// environment variables.
package config

import (
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
)

const (
	appName     = "hirerelay"
	dbFileName  = "hirerelay.db"
	logFileName = "hirerelay.log"
)

// Config is the validated configuration of one run. ExportDir is empty when the user has no home folder and gives no
// folder: then an export fails and tells how to give one. LogPath is in the folder of the database, and LogLevel is
// the level of stderr.
type Config struct {
	DBPath    string
	LogPath   string
	ExportDir string
	LogLevel  slog.Level
}

// Load makes the configuration from the global flag values. It adds the default values and validates the result.
func Load(dbPath, exportDir string, verbose bool) (Config, error) {
	cfg := Config{DBPath: dbPath, ExportDir: exportDir, LogLevel: slog.LevelWarn}
	if verbose {
		cfg.LogLevel = slog.LevelDebug
	}

	if cfg.DBPath == "" {
		path, err := DefaultDBPath()
		if err != nil {
			return Config{}, err
		}

		cfg.DBPath = path
	}

	abs, err := filepath.Abs(cfg.DBPath)
	if err != nil {
		return Config{}, fmt.Errorf("database path %q: %w", cfg.DBPath, err)
	}

	cfg.DBPath = abs
	cfg.LogPath = filepath.Join(filepath.Dir(abs), logFileName)

	if cfg.ExportDir == "" {
		home, _ := os.UserHomeDir()
		cfg.ExportDir = defaultExportDir(home)
	}

	if cfg.ExportDir != "" {
		if cfg.ExportDir, err = filepath.Abs(cfg.ExportDir); err != nil {
			return Config{}, fmt.Errorf("export folder %q: %w", exportDir, err)
		}
	}

	if err := cfg.Validate(); err != nil {
		return Config{}, err
	}

	return cfg, nil
}

func (c Config) Validate() error {
	if c.DBPath == "" {
		return errors.New("database path is required")
	}

	if !filepath.IsAbs(c.DBPath) {
		return fmt.Errorf("database path %q must be absolute", c.DBPath)
	}

	if c.ExportDir != "" && !filepath.IsAbs(c.ExportDir) {
		return fmt.Errorf("export folder %q must be absolute", c.ExportDir)
	}

	return nil
}

// defaultExportDir gives the folder hirerelay in the Documents folder of the user, where the user finds an exported
// file to attach it. It gives an empty string without a home folder.
func defaultExportDir(home string) string {
	if home == "" {
		return ""
	}

	return filepath.Join(home, "Documents", appName)
}

// DefaultDBPath gives the database file in the user data folder, which hirerelay uses without --db.
func DefaultDBPath() (string, error) {
	dir, err := defaultDataDir()
	if err != nil {
		return "", err
	}

	return filepath.Join(dir, dbFileName), nil
}

func defaultDataDir() (string, error) {
	home, _ := os.UserHomeDir()

	return dataDir(runtime.GOOS, os.Getenv, home)
}

func dataDir(goos string, getenv func(string) string, home string) (string, error) {
	errNoDataDir := fmt.Errorf("can't find a folder for hirerelay's data on %s; pass --db or set HIRERELAY_DB", goos)

	switch goos {
	case "darwin":
		if home == "" {
			return "", errNoDataDir
		}

		return filepath.Join(home, "Library", "Application Support", appName), nil

	case "windows":
		appData := getenv("APPDATA")
		if appData == "" {
			return "", errNoDataDir
		}

		return filepath.Join(appData, appName), nil

	default:
		if xdg := getenv("XDG_DATA_HOME"); filepath.IsAbs(xdg) {
			return filepath.Join(xdg, appName), nil
		}

		if home == "" {
			return "", errNoDataDir
		}

		return filepath.Join(home, ".local", "share", appName), nil
	}
}
