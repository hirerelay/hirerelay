// SPDX-License-Identifier: AGPL-3.0-only

package db

import (
	"testing"
	"testing/fstest"
)

func TestLoadMigrations_embedded(t *testing.T) {
	t.Parallel()

	migrations, err := loadMigrations(migrationFiles)
	if err != nil {
		t.Fatalf("embedded migrations: %v", err)
	}

	if len(migrations) == 0 {
		t.Fatal("no embedded migrations")
	}

	for i, m := range migrations {
		if m.version != i+1 {
			t.Fatalf("migration %d has version %d", i, m.version)
		}
	}
}

func TestLoadMigrations_rejectsBrokenSets(t *testing.T) {
	t.Parallel()

	sql := &fstest.MapFile{Data: []byte("CREATE TABLE t (id INTEGER PRIMARY KEY);")}

	tests := []struct {
		name  string
		files fstest.MapFS
	}{
		{"no migrations", fstest.MapFS{"migrations/README": &fstest.MapFile{}}},
		{"gap in numbering", fstest.MapFS{
			"migrations/0001_first.sql": sql,
			"migrations/0003_third.sql": sql,
		}},
		{"numbering does not start at 1", fstest.MapFS{"migrations/0002_second.sql": sql}},
		{"duplicate version", fstest.MapFS{
			"migrations/0001_first.sql": sql,
			"migrations/0001_again.sql": sql,
		}},
		{"name without a number", fstest.MapFS{"migrations/init.sql": sql}},
		{"empty file", fstest.MapFS{"migrations/0001_first.sql": &fstest.MapFile{Data: []byte("  \n")}}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			if _, err := loadMigrations(tt.files); err == nil {
				t.Fatal("loadMigrations accepted a broken set")
			}
		})
	}
}
