// SPDX-License-Identifier: AGPL-3.0-only

package repositories

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/hirerelay/hirerelay/internal/db"
	"github.com/hirerelay/hirerelay/internal/domain"
)

const careerPageColumns = `id, source, slug, company, added_at, fetched_at, fetch_error`

type CareerPageRepository struct {
	database *db.Database
}

func NewCareerPageRepository(database *db.Database) *CareerPageRepository {
	return &CareerPageRepository{database: database}
}

// Add puts a career page on the watchlist. If the career page is on the watchlist already, Add updates its company
// name.
func (r *CareerPageRepository) Add(ctx context.Context, careerPage domain.CareerPage) (domain.CareerPage, error) {
	const query = `
		INSERT INTO career_pages (source, slug, company) VALUES (?, ?, ?)
		ON CONFLICT (source, slug) DO UPDATE SET company = excluded.company
		RETURNING ` + careerPageColumns

	add := func(ctx context.Context, tx *sql.Tx) (domain.CareerPage, error) {
		return scanCareerPage(tx.QueryRowContext(ctx, query, careerPage.Source, careerPage.Slug, careerPage.Company))
	}

	added, err := db.WriteValue(ctx, r.database, add)
	if err != nil {
		return domain.CareerPage{}, fmt.Errorf("add career page %s: %w", careerPage, err)
	}

	return added, nil
}

// All returns the watchlist ordered by company name.
func (r *CareerPageRepository) All(ctx context.Context) ([]domain.CareerPage, error) {
	const query = `SELECT ` + careerPageColumns + ` FROM career_pages ORDER BY company COLLATE NOCASE, id`

	list := func(ctx context.Context, tx *sql.Tx) ([]domain.CareerPage, error) {
		return queryRows(ctx, tx, scanCareerPage, query)
	}

	careerPages, err := db.ReadValue(ctx, r.database, list)
	if err != nil {
		return nil, fmt.Errorf("read the watchlist: %w", err)
	}

	return careerPages, nil
}

// DeleteByID removes a career page from the watchlist and keeps its jobs. It returns ErrNotFound if no career page has
// the ID.
func (r *CareerPageRepository) DeleteByID(ctx context.Context, id int64) error {
	const query = `DELETE FROM career_pages WHERE id = ?`

	removed, err := db.WriteValue(ctx, r.database, execStatement(query, id))
	if err != nil {
		return fmt.Errorf("remove career page %d: %w", id, err)
	}

	if removed == 0 {
		return fmt.Errorf("career page %d: %w", id, ErrNotFound)
	}

	return nil
}

// MarkFetched records a successful fetch and clears the error of the last fetch.
func (r *CareerPageRepository) MarkFetched(ctx context.Context, id int64) error {
	const query = `
		UPDATE career_pages
		SET fetched_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now'), fetch_error = ''
		WHERE id = ?
	`

	if _, err := db.WriteValue(ctx, r.database, execStatement(query, id)); err != nil {
		return fmt.Errorf("mark career page %d fetched: %w", id, err)
	}

	return nil
}

// MarkFailed records the error of a failed fetch. The time of the last successful fetch does not change.
func (r *CareerPageRepository) MarkFailed(ctx context.Context, id int64, message string) error {
	const query = `UPDATE career_pages SET fetch_error = ? WHERE id = ?`

	if _, err := db.WriteValue(ctx, r.database, execStatement(query, message, id)); err != nil {
		return fmt.Errorf("mark career page %d failed: %w", id, err)
	}

	return nil
}

func scanCareerPage(row rowScanner) (domain.CareerPage, error) {
	var careerPage domain.CareerPage

	err := row.Scan(
		&careerPage.ID,
		&careerPage.Source,
		&careerPage.Slug,
		&careerPage.Company,
		timeColumn{&careerPage.AddedAt},
		timeColumn{&careerPage.FetchedAt},
		&careerPage.FetchError,
	)

	return careerPage, err
}
