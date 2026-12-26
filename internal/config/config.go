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
	appName    = "hirerelay"
	dbFileName = "hirerelay.db"
)

// Config is the validated configuration of one run.
type Config struct {
	DBPath   string
	LogLevel slog.Level
}

// Load makes the configuration from the global flag values. It adds the default values and validates the result.
func Load(dbPath string, verbose bool) (Config, error) {
	cfg := Config{DBPath: dbPath, LogLevel: slog.LevelWarn}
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

	return nil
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
