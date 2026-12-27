// SPDX-License-Identifier: AGPL-3.0-only

package repositories

import (
	"context"
	"database/sql"

	"github.com/hirerelay/hirerelay/internal/db"
)

// execStatement gives the work of a transaction that runs one statement.
func execStatement(query string, arguments ...any) db.TxFunc {
	return func(ctx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, query, arguments...)
		return err
	}
}
