// SPDX-License-Identifier: AGPL-3.0-only

package repositories

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"time"
)

const storedTimeLayout = "2006-01-02T15:04:05.000Z"

type rowScanner interface {
	Scan(dest ...any) error
}

// queryRows runs the query and reads each row with scan. No rows give an empty list, not nil.
func queryRows[T any](
	ctx context.Context, tx *sql.Tx, scan func(rowScanner) (T, error), query string, arguments ...any,
) ([]T, error) {
	rows, err := tx.QueryContext(ctx, query, arguments...)
	if err != nil {
		return nil, err
	}

	defer func() { _ = rows.Close() }()

	list := make([]T, 0)

	for rows.Next() {
		item, err := scan(rows)
		if err != nil {
			return nil, err
		}

		list = append(list, item)
	}

	if err := rows.Err(); err != nil {
		return nil, err
	}

	return list, nil
}

// timeColumn reads a TEXT time in storedTimeLayout. NULL gives the zero time.
type timeColumn struct {
	target *time.Time
}

func (c timeColumn) Scan(value any) error {
	switch value := value.(type) {
	case nil:
		*c.target = time.Time{}
		return nil
	case string:
		parsed, err := time.Parse(storedTimeLayout, value)
		if err != nil {
			return err
		}

		*c.target = parsed

		return nil
	default:
		return fmt.Errorf("time column has Go type %T, want string", value)
	}
}

func formatOptionalTime(t time.Time) sql.NullString {
	if t.IsZero() {
		return sql.NullString{}
	}

	return sql.NullString{String: t.UTC().Format(storedTimeLayout), Valid: true}
}

// jsonColumn reads a TEXT column with JSON into the target.
type jsonColumn struct {
	target any
}

func (c jsonColumn) Scan(value any) error {
	text, ok := value.(string)
	if !ok {
		return fmt.Errorf("JSON column has Go type %T, want string", value)
	}

	return json.Unmarshal([]byte(text), c.target)
}

// jsonArray gives the list as a JSON array. A nil list gives [], not null.
func jsonArray(list []string) (string, error) {
	if list == nil {
		list = []string{}
	}

	data, err := json.Marshal(list)

	return string(data), err
}
