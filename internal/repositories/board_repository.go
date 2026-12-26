// SPDX-License-Identifier: AGPL-3.0-only

package repositories

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/hirerelay/hirerelay/internal/domain"
)

const boardColumns = `id, source, slug, company, added_at, fetched_at, fetch_error`

type BoardRepository struct {
	db *sql.DB
}

func NewBoardRepository(db *sql.DB) *BoardRepository {
	return &BoardRepository{db: db}
}

// Add puts a board on the watchlist. If the board is on the watchlist already, Add updates its company name.
func (r *BoardRepository) Add(ctx context.Context, board domain.Board) (domain.Board, error) {
	const query = `
		INSERT INTO boards (source, slug, company) VALUES (?, ?, ?)
		ON CONFLICT (source, slug) DO UPDATE SET company = excluded.company
		RETURNING ` + boardColumns

	added, err := scanBoard(r.db.QueryRowContext(ctx, query, board.Source, board.Slug, board.Company))
	if err != nil {
		return domain.Board{}, fmt.Errorf("add board %s: %w", board, err)
	}

	return added, nil
}

// All returns the watchlist ordered by company name.
func (r *BoardRepository) All(ctx context.Context) ([]domain.Board, error) {
	const query = `SELECT ` + boardColumns + ` FROM boards ORDER BY company COLLATE NOCASE, id`

	rows, err := r.db.QueryContext(ctx, query)
	if err != nil {
		return nil, fmt.Errorf("read the watchlist: %w", err)
	}

	defer func() { _ = rows.Close() }()

	boards := make([]domain.Board, 0)
	for rows.Next() {
		board, err := scanBoard(rows)
		if err != nil {
			return nil, fmt.Errorf("read the watchlist: %w", err)
		}

		boards = append(boards, board)
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read the watchlist: %w", err)
	}

	return boards, nil
}

// DeleteByID removes a board from the watchlist and keeps its jobs. It returns ErrNotFound if no board has the ID.
func (r *BoardRepository) DeleteByID(ctx context.Context, id int64) error {
	const query = `DELETE FROM boards WHERE id = ?`

	result, err := r.db.ExecContext(ctx, query, id)
	if err != nil {
		return fmt.Errorf("remove board %d: %w", id, err)
	}

	removed, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("remove board %d: %w", id, err)
	}

	if removed == 0 {
		return fmt.Errorf("board %d: %w", id, ErrNotFound)
	}

	return nil
}

// MarkFetched records a successful fetch and clears the error of the last fetch.
func (r *BoardRepository) MarkFetched(ctx context.Context, id int64) error {
	const query = `
		UPDATE boards
		SET fetched_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now'), fetch_error = ''
		WHERE id = ?
	`

	if _, err := r.db.ExecContext(ctx, query, id); err != nil {
		return fmt.Errorf("mark board %d fetched: %w", id, err)
	}

	return nil
}

// MarkFailed records the error of a failed fetch. The time of the last successful fetch does not change.
func (r *BoardRepository) MarkFailed(ctx context.Context, id int64, message string) error {
	const query = `UPDATE boards SET fetch_error = ? WHERE id = ?`

	if _, err := r.db.ExecContext(ctx, query, message, id); err != nil {
		return fmt.Errorf("mark board %d failed: %w", id, err)
	}

	return nil
}

func scanBoard(row rowScanner) (domain.Board, error) {
	var board domain.Board

	err := row.Scan(
		&board.ID, &board.Source, &board.Slug, &board.Company,
		timeColumn{&board.AddedAt}, timeColumn{&board.FetchedAt}, &board.FetchError,
	)

	return board, err
}
