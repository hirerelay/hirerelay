// SPDX-License-Identifier: AGPL-3.0-only

package testsupport

import (
	"log/slog"
	"path/filepath"
	"testing"

	"github.com/hirerelay/hirerelay/internal/db"
)

// OpenDatabase opens a new migrated database in a temporary directory of the test and closes it when the test ends.
func OpenDatabase(t *testing.T) *db.Database {
	t.Helper()

	database, err := db.Open(t.Context(), slog.New(slog.DiscardHandler), filepath.Join(t.TempDir(), "hirerelay.db"))
	if err != nil {
		t.Fatalf("open database: %v", err)
	}

	t.Cleanup(func() {
		if err := database.Close(); err != nil {
			t.Errorf("close database: %v", err)
		}
	})

	return database
}
