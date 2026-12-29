// SPDX-License-Identifier: AGPL-3.0-only

package repositories

import (
	"context"
	"database/sql"

	"github.com/hirerelay/hirerelay/internal/db"
)

// execStatement gives the work of a transaction that runs one statement and gives the number of the rows that it
// changed.
func execStatement(query string, arguments ...any) db.ValueTxFunc[int64] {
	return func(ctx context.Context, tx *sql.Tx) (int64, error) {
		result, err := tx.ExecContext(ctx, query, arguments...)
		if err != nil {
			return 0, err
		}

		return result.RowsAffected()
	}
}
