// SPDX-License-Identifier: AGPL-3.0-only

package repositories

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/hirerelay/hirerelay/internal/db"
	"github.com/hirerelay/hirerelay/internal/domain"
)

const savedSearchColumns = `
	id, name, titles, keywords, keyword_match, exclusions, locations, workplaces, seniority, relocation,
	posted_within_days, created_at, updated_at`

type SavedSearchRepository struct {
	database *db.Database
}

func NewSavedSearchRepository(database *db.Database) *SavedSearchRepository {
	return &SavedSearchRepository{database: database}
}

// Save stores a search and returns it with true. If a search with the same name exists, Save replaces its conditions
// and its name, and returns false.
func (r *SavedSearchRepository) Save(ctx context.Context, search domain.SavedSearch) (domain.SavedSearch, bool, error) {
	const (
		existsQuery = `SELECT EXISTS (SELECT 1 FROM saved_searches WHERE name = ?)`
		saveQuery   = `
			INSERT INTO saved_searches (name, titles, keywords, exclusions, locations, workplaces, seniority,
			                            keyword_match, relocation, posted_within_days)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT (name) DO UPDATE SET
				name               = excluded.name,
				titles             = excluded.titles,
				keywords           = excluded.keywords,
				keyword_match      = excluded.keyword_match,
				exclusions         = excluded.exclusions,
				locations          = excluded.locations,
				workplaces         = excluded.workplaces,
				seniority          = excluded.seniority,
				relocation         = excluded.relocation,
				posted_within_days = excluded.posted_within_days,
				updated_at         = strftime('%Y-%m-%dT%H:%M:%fZ', 'now')
			RETURNING ` + savedSearchColumns
	)

	lists := [][]string{
		search.Criteria.Titles,
		search.Criteria.Keywords,
		search.Criteria.Exclusions,
		search.Criteria.Locations,
		stringsOf(search.Criteria.Workplaces),
		search.Criteria.Seniority,
	}

	arguments := []any{search.Name}

	for _, list := range lists {
		array, err := jsonArray(list)
		if err != nil {
			return domain.SavedSearch{}, false, fmt.Errorf("save search %q: %w", search.Name, err)
		}

		arguments = append(arguments, array)
	}

	arguments = append(
		arguments,
		string(search.Criteria.Match),
		search.Criteria.Relocation,
		search.Criteria.PostedWithinDays,
	)

	type savedSearch struct {
		search  domain.SavedSearch
		created bool
	}

	save := func(ctx context.Context, tx *sql.Tx) (savedSearch, error) {
		var exists bool
		if err := tx.QueryRowContext(ctx, existsQuery, search.Name).Scan(&exists); err != nil {
			return savedSearch{}, err
		}

		saved, err := scanSavedSearch(tx.QueryRowContext(ctx, saveQuery, arguments...))

		return savedSearch{search: saved, created: !exists}, err
	}

	saved, err := db.WriteValue(ctx, r.database, save)
	if err != nil {
		return domain.SavedSearch{}, false, fmt.Errorf("save search %q: %w", search.Name, err)
	}

	return saved.search, saved.created, nil
}

// All returns the saved searches ordered by name.
func (r *SavedSearchRepository) All(ctx context.Context) ([]domain.SavedSearch, error) {
	const query = `SELECT ` + savedSearchColumns + ` FROM saved_searches ORDER BY name, id`

	list := func(ctx context.Context, tx *sql.Tx) ([]domain.SavedSearch, error) {
		return queryRows(ctx, tx, scanSavedSearch, query)
	}

	searches, err := db.ReadValue(ctx, r.database, list)
	if err != nil {
		return nil, fmt.Errorf("read the saved searches: %w", err)
	}

	return searches, nil
}

// ByName finds a search with no difference between upper and lower case. It returns ErrNotFound if no search has the
// name.
func (r *SavedSearchRepository) ByName(ctx context.Context, name string) (domain.SavedSearch, error) {
	const query = `SELECT ` + savedSearchColumns + ` FROM saved_searches WHERE name = ?`

	read := func(ctx context.Context, tx *sql.Tx) (domain.SavedSearch, error) {
		return scanSavedSearch(tx.QueryRowContext(ctx, query, name))
	}

	search, err := db.ReadValue(ctx, r.database, read)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.SavedSearch{}, savedSearchNotFoundError(name)
	}

	if err != nil {
		return domain.SavedSearch{}, fmt.Errorf("saved search %q: %w", name, err)
	}

	return search, nil
}

// DeleteByName removes a search. It returns ErrNotFound if no search has the name.
func (r *SavedSearchRepository) DeleteByName(ctx context.Context, name string) error {
	const query = `DELETE FROM saved_searches WHERE name = ?`

	removed, err := db.WriteValue(ctx, r.database, execStatement(query, name))
	if err != nil {
		return fmt.Errorf("remove saved search %q: %w", name, err)
	}

	if removed == 0 {
		return savedSearchNotFoundError(name)
	}

	return nil
}

func savedSearchNotFoundError(name string) error {
	return fmt.Errorf("saved search %q: %w", name, ErrNotFound)
}

func stringsOf[S ~string](values []S) []string {
	converted := make([]string, len(values))
	for i, value := range values {
		converted[i] = string(value)
	}

	return converted
}

func scanSavedSearch(row rowScanner) (domain.SavedSearch, error) {
	var search domain.SavedSearch

	err := row.Scan(
		&search.ID,
		&search.Name,
		jsonColumn{&search.Criteria.Titles},
		jsonColumn{&search.Criteria.Keywords},
		&search.Criteria.Match,
		jsonColumn{&search.Criteria.Exclusions},
		jsonColumn{&search.Criteria.Locations},
		jsonColumn{&search.Criteria.Workplaces},
		jsonColumn{&search.Criteria.Seniority},
		&search.Criteria.Relocation,
		&search.Criteria.PostedWithinDays,
		timeColumn{&search.CreatedAt},
		timeColumn{&search.UpdatedAt},
	)

	return search, err
}
