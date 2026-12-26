// SPDX-License-Identifier: AGPL-3.0-only

package db

import (
	"cmp"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

//go:embed migrations/*.sql
var migrationFiles embed.FS

var migrationNamePattern = regexp.MustCompile(`^(\d{4})_([a-z0-9_]+)\.sql$`)

type migration struct {
	version int
	name    string
	script  string
}

var migrations, migrationsErr = loadMigrations(migrationFiles)

// LatestSchemaVersion returns the schema version that this binary migrates to.
func LatestSchemaVersion() int {
	return len(migrations)
}

// loadMigrations reads migrations/*.sql from fsys. The versions must be 1, 2, 3 and so on, without gaps, because
// user_version is the number of migrations in the database.
func loadMigrations(fsys fs.FS) ([]migration, error) {
	entries, err := fs.ReadDir(fsys, "migrations")
	if err != nil {
		return nil, fmt.Errorf("read migrations: %w", err)
	}

	var loaded []migration

	for _, entry := range entries {
		if entry.IsDir() || path.Ext(entry.Name()) != ".sql" {
			continue
		}

		match := migrationNamePattern.FindStringSubmatch(entry.Name())
		if match == nil {
			return nil, fmt.Errorf("migration %q: name must look like 0001_short_name.sql", entry.Name())
		}

		version, _ := strconv.Atoi(match[1])

		data, err := fs.ReadFile(fsys, path.Join("migrations", entry.Name()))
		if err != nil {
			return nil, fmt.Errorf("read migration %q: %w", entry.Name(), err)
		}

		if strings.TrimSpace(string(data)) == "" {
			return nil, fmt.Errorf("migration %q is empty", entry.Name())
		}

		loaded = append(loaded, migration{version: version, name: match[2], script: string(data)})
	}

	if len(loaded) == 0 {
		return nil, errors.New("no migrations found")
	}

	byVersion := func(a, b migration) int { return cmp.Compare(a.version, b.version) }
	slices.SortFunc(loaded, byVersion)

	for i, m := range loaded {
		if m.version != i+1 {
			return nil, fmt.Errorf(
				"migration %04d_%s: expected version %d; versions must start at 1 without gaps or duplicates",
				m.version, m.name, i+1)
		}
	}

	return loaded, nil
}
