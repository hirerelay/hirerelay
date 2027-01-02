// SPDX-License-Identifier: AGPL-3.0-only

package config

import (
	"log/slog"
	"path/filepath"
	"testing"
)

func getenvFrom(vars map[string]string) func(string) string {
	return func(key string) string { return vars[key] }
}

func TestDataDir(t *testing.T) {
	t.Parallel()

	home := filepath.Join("/", "home", "ana")
	xdgDataHome := filepath.Join(t.TempDir(), "data")

	tests := []struct {
		name string
		goos string
		env  map[string]string
		home string
		want string
	}{
		{
			name: "macOS uses Application Support",
			goos: "darwin", home: home,
			want: filepath.Join(home, "Library", "Application Support", "hirerelay"),
		},
		{
			name: "Linux uses XDG_DATA_HOME when set",
			goos: "linux", home: home, env: map[string]string{"XDG_DATA_HOME": xdgDataHome},
			want: filepath.Join(xdgDataHome, "hirerelay"),
		},
		{
			name: "Linux falls back to ~/.local/share",
			goos: "linux", home: home,
			want: filepath.Join(home, ".local", "share", "hirerelay"),
		},
		{
			name: "Linux ignores a relative XDG_DATA_HOME",
			goos: "linux", home: home, env: map[string]string{"XDG_DATA_HOME": "data"},
			want: filepath.Join(home, ".local", "share", "hirerelay"),
		},
		{
			name: "other Unix systems follow XDG too",
			goos: "freebsd", home: home,
			want: filepath.Join(home, ".local", "share", "hirerelay"),
		},
		{
			name: "Windows uses APPDATA",
			goos: "windows", env: map[string]string{"APPDATA": `C:\Users\ana\AppData\Roaming`},
			want: filepath.Join(`C:\Users\ana\AppData\Roaming`, "hirerelay"),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got, err := dataDir(tt.goos, getenvFrom(tt.env), tt.home)
			if err != nil {
				t.Fatalf("dataDir: %v", err)
			}

			if got != tt.want {
				t.Fatalf("dataDir = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestDataDir_failsWithoutHomeOrEnv(t *testing.T) {
	t.Parallel()

	for _, goos := range []string{"darwin", "linux", "windows"} {
		t.Run(goos, func(t *testing.T) {
			t.Parallel()

			if _, err := dataDir(goos, getenvFrom(nil), ""); err == nil {
				t.Fatal("dataDir succeeded with no home folder and no environment")
			}
		})
	}
}

func TestLoad(t *testing.T) {
	t.Parallel()

	t.Run("an explicit path is made absolute", func(t *testing.T) {
		t.Parallel()

		cfg, err := Load("relative.db", "", false)
		if err != nil {
			t.Fatalf("load: %v", err)
		}

		want, err := filepath.Abs("relative.db")
		if err != nil {
			t.Fatalf("abs: %v", err)
		}

		if cfg.DBPath != want {
			t.Fatalf("DBPath = %q, want %q", cfg.DBPath, want)
		}
	})

	t.Run("no path means the default data folder", func(t *testing.T) {
		t.Parallel()

		cfg, err := Load("", "", false)
		if err != nil {
			t.Fatalf("load: %v", err)
		}

		dir, err := defaultDataDir()
		if err != nil {
			t.Fatalf("default data dir: %v", err)
		}

		if want := filepath.Join(dir, "hirerelay.db"); cfg.DBPath != want {
			t.Fatalf("DBPath = %q, want %q", cfg.DBPath, want)
		}
	})

	t.Run("the log file is next to the database", func(t *testing.T) {
		t.Parallel()

		dbPath := filepath.Join(t.TempDir(), "data", "jobs.db")

		cfg, err := Load(dbPath, "", false)
		if err != nil {
			t.Fatalf("load: %v", err)
		}

		if want := filepath.Join(filepath.Dir(dbPath), "hirerelay.log"); cfg.LogPath != want {
			t.Fatalf("LogPath = %q, want %q", cfg.LogPath, want)
		}
	})

	t.Run("verbose lowers the log level to debug", func(t *testing.T) {
		t.Parallel()

		quiet, err := Load("a.db", "", false)
		if err != nil {
			t.Fatalf("load: %v", err)
		}

		verbose, err := Load("a.db", "", true)
		if err != nil {
			t.Fatalf("load verbose: %v", err)
		}

		if quiet.LogLevel != slog.LevelWarn || verbose.LogLevel != slog.LevelDebug {
			t.Fatalf("levels = %v / %v, want WARN / DEBUG", quiet.LogLevel, verbose.LogLevel)
		}
	})
}

func TestLoad_exportDir(t *testing.T) {
	t.Parallel()

	t.Run("an explicit folder is made absolute", func(t *testing.T) {
		t.Parallel()

		cfg, err := Load("a.db", "exports", false)
		if err != nil {
			t.Fatalf("load: %v", err)
		}

		want, err := filepath.Abs("exports")
		if err != nil {
			t.Fatalf("abs: %v", err)
		}

		if cfg.ExportDir != want {
			t.Fatalf("ExportDir = %q, want %q", cfg.ExportDir, want)
		}
	})

	t.Run("no folder means hirerelay in Documents", func(t *testing.T) {
		t.Parallel()

		home := filepath.Join("/", "home", "ana")
		if got, want := defaultExportDir(home), filepath.Join(home, "Documents", "hirerelay"); got != want {
			t.Fatalf("defaultExportDir = %q, want %q", got, want)
		}
	})

	t.Run("no home folder means no default folder", func(t *testing.T) {
		t.Parallel()

		if got := defaultExportDir(""); got != "" {
			t.Fatalf("defaultExportDir without home = %q, want empty", got)
		}
	})
}

func TestValidate(t *testing.T) {
	t.Parallel()

	for _, path := range []string{"", "relative.db"} {
		if err := (Config{DBPath: path}).Validate(); err == nil {
			t.Errorf("Validate accepted DBPath %q", path)
		}
	}

	if err := (Config{DBPath: "/a.db", ExportDir: "exports"}).Validate(); err == nil {
		t.Error("Validate accepted a relative ExportDir")
	}
}
