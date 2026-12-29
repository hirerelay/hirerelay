// SPDX-License-Identifier: AGPL-3.0-only

package repositories

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/hirerelay/hirerelay/internal/db"
	"github.com/hirerelay/hirerelay/internal/domain"
)

const latestProfileQuery = `SELECT id, document, created_at FROM profile_versions ORDER BY id DESC LIMIT 1`

type ProfileRepository struct {
	database *db.Database
}

func NewProfileRepository(database *db.Database) *ProfileRepository {
	return &ProfileRepository{database: database}
}

// Save stores the profile as a new version and returns it with true. If the profile is the same as the latest
// version, Save stores nothing and returns the latest version with false.
func (r *ProfileRepository) Save(ctx context.Context, profile domain.Profile) (domain.ProfileVersion, bool, error) {
	const insertQuery = `INSERT INTO profile_versions (document) VALUES (?) RETURNING id, document, created_at`

	document, err := json.Marshal(profile)
	if err != nil {
		return domain.ProfileVersion{}, false, fmt.Errorf("save the profile: %w", err)
	}

	var (
		saved   domain.ProfileVersion
		changed bool
	)

	save := func(ctx context.Context, tx *sql.Tx) error {
		insert := func() error {
			var err error
			saved, _, err = scanProfileVersion(tx.QueryRowContext(ctx, insertQuery, string(document)))
			changed = err == nil

			return err
		}

		latest, latestDocument, err := scanProfileVersion(tx.QueryRowContext(ctx, latestProfileQuery))
		if errors.Is(err, sql.ErrNoRows) {
			return insert()
		}

		if err != nil {
			return err
		}

		if latestDocument == string(document) {
			saved = latest
			return nil
		}

		return insert()
	}

	if err := r.database.Write(ctx, save); err != nil {
		return domain.ProfileVersion{}, false, fmt.Errorf("save the profile: %w", err)
	}

	return saved, changed, nil
}

// Latest returns the latest version of the profile. It returns ErrNotFound if the profile was never saved.
func (r *ProfileRepository) Latest(ctx context.Context) (domain.ProfileVersion, error) {
	var latest domain.ProfileVersion

	read := func(ctx context.Context, tx *sql.Tx) error {
		var err error
		latest, _, err = scanProfileVersion(tx.QueryRowContext(ctx, latestProfileQuery))

		return err
	}

	err := r.database.Read(ctx, read)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.ProfileVersion{}, fmt.Errorf("profile: %w", ErrNotFound)
	}

	if err != nil {
		return domain.ProfileVersion{}, fmt.Errorf("read the profile: %w", err)
	}

	return latest, nil
}

// scanProfileVersion also gives the stored document, so that Save can compare it with a new one.
func scanProfileVersion(row rowScanner) (domain.ProfileVersion, string, error) {
	var (
		version  domain.ProfileVersion
		document string
	)

	if err := row.Scan(&version.Version, &document, timeColumn{&version.SavedAt}); err != nil {
		return domain.ProfileVersion{}, "", err
	}

	if err := json.Unmarshal([]byte(document), &version.Profile); err != nil {
		return domain.ProfileVersion{}, "", fmt.Errorf("profile version %d: %w", version.Version, err)
	}

	return version, document, nil
}
