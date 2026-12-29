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

const applicationColumns = `
	id, job_id, profile_version_id, channel, recipient, cv, letter, created_at, updated_at, sent_at`

type ApplicationRepository struct {
	database *db.Database
}

func NewApplicationRepository(database *db.Database) *ApplicationRepository {
	return &ApplicationRepository{database: database}
}

func (r *ApplicationRepository) Add(ctx context.Context, application domain.Application) (domain.Application, error) {
	const query = `
		INSERT INTO applications (job_id, profile_version_id, channel, recipient, cv, letter)
		VALUES (?, ?, ?, ?, ?, ?)
		RETURNING ` + applicationColumns

	arguments := []any{
		application.JobID,
		profileVersionOf(application),
		string(application.Channel),
		application.Recipient,
		application.CV,
		application.Letter,
	}

	var added domain.Application

	insert := func(ctx context.Context, tx *sql.Tx) error {
		var err error
		added, err = scanApplication(tx.QueryRowContext(ctx, query, arguments...))

		return err
	}

	if err := r.database.Write(ctx, insert); err != nil {
		return domain.Application{}, fmt.Errorf("add an application for job %d: %w", application.JobID, err)
	}

	return added, nil
}

// UpdateDraft replaces the channel, the recipient, the texts and the profile version of a draft. It returns ErrNotFound
// if no draft has the ID: a sent application does not change.
func (r *ApplicationRepository) UpdateDraft(
	ctx context.Context, application domain.Application,
) (domain.Application, error) {
	const query = `
		UPDATE applications
		SET profile_version_id = ?, channel = ?, recipient = ?, cv = ?, letter = ?,
		    updated_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now')
		WHERE id = ? AND sent_at IS NULL
		RETURNING ` + applicationColumns

	arguments := []any{
		profileVersionOf(application),
		string(application.Channel),
		application.Recipient,
		application.CV,
		application.Letter,
		application.ID,
	}

	var updated domain.Application

	update := func(ctx context.Context, tx *sql.Tx) error {
		var err error
		updated, err = scanApplication(tx.QueryRowContext(ctx, query, arguments...))

		return err
	}

	err := r.database.Write(ctx, update)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.Application{}, fmt.Errorf("draft application %d: %w", application.ID, ErrNotFound)
	}

	if err != nil {
		return domain.Application{}, fmt.Errorf("update application %d: %w", application.ID, err)
	}

	return updated, nil
}

// MarkSent records the time of sending. An application that was sent before keeps its time. MarkSent returns
// ErrNotFound if no application has the ID.
func (r *ApplicationRepository) MarkSent(ctx context.Context, id int64) (domain.Application, error) {
	const query = `
		UPDATE applications
		SET sent_at = coalesce(sent_at, strftime('%Y-%m-%dT%H:%M:%fZ', 'now'))
		WHERE id = ?
		RETURNING ` + applicationColumns

	var sent domain.Application

	update := func(ctx context.Context, tx *sql.Tx) error {
		var err error
		sent, err = scanApplication(tx.QueryRowContext(ctx, query, id))

		return err
	}

	err := r.database.Write(ctx, update)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.Application{}, applicationNotFoundError(id)
	}

	if err != nil {
		return domain.Application{}, fmt.Errorf("mark application %d as sent: %w", id, err)
	}

	return sent, nil
}

// ByID returns ErrNotFound if no application has the ID.
func (r *ApplicationRepository) ByID(ctx context.Context, id int64) (domain.Application, error) {
	const query = `SELECT ` + applicationColumns + ` FROM applications WHERE id = ?`

	var application domain.Application

	read := func(ctx context.Context, tx *sql.Tx) error {
		var err error
		application, err = scanApplication(tx.QueryRowContext(ctx, query, id))

		return err
	}

	err := r.database.Read(ctx, read)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.Application{}, applicationNotFoundError(id)
	}

	if err != nil {
		return domain.Application{}, fmt.Errorf("application %d: %w", id, err)
	}

	return application, nil
}

// ForJob returns the applications for a job, oldest first.
func (r *ApplicationRepository) ForJob(ctx context.Context, jobID int64) ([]domain.Application, error) {
	const query = `SELECT ` + applicationColumns + ` FROM applications WHERE job_id = ? ORDER BY created_at, id`

	applications, err := r.applications(ctx, query, jobID)
	if err != nil {
		return nil, fmt.Errorf("applications for job %d: %w", jobID, err)
	}

	return applications, nil
}

// Matching returns the applications that match the filter, the last sent or changed first.
func (r *ApplicationRepository) Matching(
	ctx context.Context, filter domain.ApplicationFilter,
) ([]domain.Application, error) {
	const query = `
		SELECT ` + applicationColumns + `
		FROM applications
		WHERE ? = ''
		   OR (? = 'draft' AND sent_at IS NULL)
		   OR (? = 'sent' AND sent_at IS NOT NULL)
		ORDER BY coalesce(sent_at, updated_at) DESC, id DESC
	`

	state := string(filter.State)

	applications, err := r.applications(ctx, query, state, state, state)
	if err != nil {
		return nil, fmt.Errorf("list applications: %w", err)
	}

	return applications, nil
}

func (r *ApplicationRepository) applications(
	ctx context.Context, query string, arguments ...any,
) ([]domain.Application, error) {
	applications := make([]domain.Application, 0)

	read := func(ctx context.Context, tx *sql.Tx) error {
		rows, err := tx.QueryContext(ctx, query, arguments...)
		if err != nil {
			return err
		}

		defer func() { _ = rows.Close() }()

		for rows.Next() {
			application, err := scanApplication(rows)
			if err != nil {
				return err
			}

			applications = append(applications, application)
		}

		return rows.Err()
	}

	if err := r.database.Read(ctx, read); err != nil {
		return nil, err
	}

	return applications, nil
}

func applicationNotFoundError(id int64) error {
	return fmt.Errorf("application %d: %w", id, ErrNotFound)
}

// profileVersionOf gives NULL for version 0: the user had no profile.
func profileVersionOf(application domain.Application) sql.NullInt64 {
	return sql.NullInt64{Int64: application.ProfileVersion, Valid: application.ProfileVersion > 0}
}

func scanApplication(row rowScanner) (domain.Application, error) {
	var (
		application    domain.Application
		profileVersion sql.NullInt64
	)

	err := row.Scan(
		&application.ID,
		&application.JobID,
		&profileVersion,
		&application.Channel,
		&application.Recipient,
		&application.CV,
		&application.Letter,
		timeColumn{&application.CreatedAt},
		timeColumn{&application.UpdatedAt},
		timeColumn{&application.SentAt},
	)
	application.ProfileVersion = profileVersion.Int64

	return application, err
}
