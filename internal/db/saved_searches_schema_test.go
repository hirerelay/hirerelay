// SPDX-License-Identifier: AGPL-3.0-only

package db_test

import (
	"testing"

	"github.com/hirerelay/hirerelay/internal/domain"
)

func TestSavedSearchesSchema(t *testing.T) {
	t.Parallel()

	const insertQuery = `INSERT INTO saved_searches (name, keywords) VALUES (?, '["go"]')`

	t.Run("a name is unique with no difference between upper and lower case", func(t *testing.T) {
		t.Parallel()

		database := open(t, dbPath(t))
		if err := exec(t, database.Write, insertQuery, "Product in Cyprus"); err != nil {
			t.Fatalf("first insert: %v", err)
		}

		if err := exec(t, database.Write, insertQuery, "product IN cyprus"); err == nil {
			t.Fatal("the same name in other case was stored twice")
		}
	})

	t.Run("the database accepts every keyword match of the domain and refuses others", func(t *testing.T) {
		t.Parallel()

		database := open(t, dbPath(t))
		if err := exec(t, database.Write, insertQuery, "go"); err != nil {
			t.Fatalf("insert: %v", err)
		}

		const updateQuery = `UPDATE saved_searches SET keyword_match = ?`

		for _, match := range domain.KeywordMatches() {
			if err := exec(t, database.Write, updateQuery, match); err != nil {
				t.Errorf("match %s: %v", match, err)
			}
		}

		if err := exec(t, database.Write, updateQuery, "most"); err == nil {
			t.Error("match most was stored")
		}
	})

	t.Run("a list column holds only a JSON array", func(t *testing.T) {
		t.Parallel()

		database := open(t, dbPath(t))
		if err := exec(t, database.Write, insertQuery, "go"); err != nil {
			t.Fatalf("insert: %v", err)
		}

		for _, column := range []string{"titles", "keywords", "exclusions", "locations", "workplaces", "seniority"} {
			for _, value := range []string{`"go"`, `{"go":1}`, `go`} {
				query := `UPDATE saved_searches SET ` + column + ` = ?`
				if err := exec(t, database.Write, query, value); err == nil {
					t.Errorf("%s = %s was stored", column, value)
				}
			}
		}
	})
}
