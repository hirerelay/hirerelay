// SPDX-License-Identifier: AGPL-3.0-only

package db_test

import "testing"

func TestProfileSchema(t *testing.T) {
	t.Parallel()

	database := open(t, dbPath(t))

	const insertQuery = `INSERT INTO profile_versions (document) VALUES (?)`

	if err := exec(t, database.Write, insertQuery, `{"name":"Maria"}`); err != nil {
		t.Fatalf("insert an object: %v", err)
	}

	for _, document := range []string{`[]`, `"Maria"`, `Maria`, ``} {
		if err := exec(t, database.Write, insertQuery, document); err == nil {
			t.Errorf("document %q was stored", document)
		}
	}
}
