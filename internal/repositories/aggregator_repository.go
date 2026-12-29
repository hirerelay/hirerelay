// SPDX-License-Identifier: AGPL-3.0-only

package repositories

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/hirerelay/hirerelay/internal/db"
	"github.com/hirerelay/hirerelay/internal/domain"
)

type AggregatorRepository struct {
	database *db.Database
}

func NewAggregatorRepository(database *db.Database) *AggregatorRepository {
	return &AggregatorRepository{database: database}
}

// MarkFetched records a read of the aggregator without an error at the current time.
func (r *AggregatorRepository) MarkFetched(ctx context.Context, source string) error {
	const query = `
		INSERT INTO aggregators (source, fetched_at) VALUES (?, strftime('%Y-%m-%dT%H:%M:%fZ', 'now'))
		ON CONFLICT (source) DO UPDATE SET fetched_at = excluded.fetched_at
	`

	if _, err := db.WriteValue(ctx, r.database, execStatement(query, source)); err != nil {
		return fmt.Errorf("mark aggregator %s fetched: %w", source, err)
	}

	return nil
}

// LastFetch tells when the aggregator was last read without an error, and if that was less than within ago. An
// aggregator that was never read gives the zero time.
func (r *AggregatorRepository) LastFetch(
	ctx context.Context, source string, within time.Duration,
) (domain.AggregatorFetch, error) {
	const query = `
		SELECT fetched_at, fetched_at > strftime('%Y-%m-%dT%H:%M:%fZ', 'now', printf('-%d seconds', ?))
		FROM aggregators WHERE source = ?
	`

	read := func(ctx context.Context, tx *sql.Tx) (domain.AggregatorFetch, error) {
		var fetch domain.AggregatorFetch

		row := tx.QueryRowContext(ctx, query, int64(within/time.Second), source)

		err := row.Scan(timeColumn{&fetch.FetchedAt}, &fetch.Recent)
		if errors.Is(err, sql.ErrNoRows) {
			return domain.AggregatorFetch{}, nil
		}

		return fetch, err
	}

	fetch, err := db.ReadValue(ctx, r.database, read)
	if err != nil {
		return domain.AggregatorFetch{}, fmt.Errorf("read the last fetch of aggregator %s: %w", source, err)
	}

	return fetch, nil
}
