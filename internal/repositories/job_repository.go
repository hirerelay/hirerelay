// SPDX-License-Identifier: AGPL-3.0-only

// Package repositories reads and writes the data of hirerelay in SQLite. It is the only package with SQL queries, and
// it returns domain types.
package repositories

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/hirerelay/hirerelay/internal/domain"
)

const storedTimeLayout = "2006-01-02T15:04:05.000Z"

const jobColumns = `
	jobs.id, jobs.source, jobs.external_id, jobs.url, jobs.title, jobs.company, jobs.location,
	jobs.workplace, jobs.description, jobs.posted_at, jobs.first_seen_at, jobs.last_seen_at,
	jobs.closed_at, jobs.status, jobs.status_changed_at`

type JobRepository struct {
	db *sql.DB
}

func NewJobRepository(db *sql.DB) *JobRepository {
	return &JobRepository{db: db}
}

// Upsert saves a job from a source. If the source gave a job with the same external ID before, Upsert updates the
// posting and keeps the status and the notes. A closed job becomes open again.
func (r *JobRepository) Upsert(ctx context.Context, job domain.Job, payload string) (int64, error) {
	return upsertJob(ctx, r.db, sql.NullInt64{}, domain.FetchedJob{Job: job, Payload: payload})
}

// SyncBoard saves the jobs of one complete fetch of a board in one transaction, as Upsert does. Then it closes the
// open jobs of the board that the fetch did not have.
func (r *JobRepository) SyncBoard(
	ctx context.Context, boardID int64, fetched []domain.FetchedJob,
) (domain.BoardSync, error) {
	const (
		isKnownQuery      = `SELECT EXISTS (SELECT 1 FROM jobs WHERE source = ? AND external_id = ?)`
		closeMissingQuery = `
			UPDATE jobs SET closed_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now')
			WHERE board_id = ? AND closed_at IS NULL
			  AND external_id NOT IN (SELECT value FROM json_each(?))
		`
	)

	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return domain.BoardSync{}, fmt.Errorf("sync board %d: %w", boardID, err)
	}

	defer func() { _ = tx.Rollback() }()

	sync := domain.BoardSync{Found: len(fetched)}
	externalIDs := make([]string, len(fetched))
	board := sql.NullInt64{Int64: boardID, Valid: true}

	for i, job := range fetched {
		externalIDs[i] = job.Job.ExternalID

		var known bool
		if err := tx.QueryRowContext(ctx, isKnownQuery, job.Job.Source, job.Job.ExternalID).Scan(&known); err != nil {
			return domain.BoardSync{}, fmt.Errorf("sync board %d: %w", boardID, err)
		}

		if !known {
			sync.New++
		}

		if _, err := upsertJob(ctx, tx, board, job); err != nil {
			return domain.BoardSync{}, err
		}
	}

	seen, err := json.Marshal(externalIDs)
	if err != nil {
		return domain.BoardSync{}, fmt.Errorf("sync board %d: %w", boardID, err)
	}

	result, err := tx.ExecContext(ctx, closeMissingQuery, boardID, string(seen))
	if err != nil {
		return domain.BoardSync{}, fmt.Errorf("close the missing jobs of board %d: %w", boardID, err)
	}

	closed, err := result.RowsAffected()
	if err != nil {
		return domain.BoardSync{}, fmt.Errorf("close the missing jobs of board %d: %w", boardID, err)
	}

	sync.Closed = int(closed)

	if err := tx.Commit(); err != nil {
		return domain.BoardSync{}, fmt.Errorf("sync board %d: %w", boardID, err)
	}

	return sync, nil
}

type queryRower interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// upsertJob keeps the board that the job has already if board is not valid.
func upsertJob(ctx context.Context, db queryRower, board sql.NullInt64, fetched domain.FetchedJob) (int64, error) {
	const query = `
		INSERT INTO jobs (source, external_id, url, title, company, location, workplace,
		                  description, posted_at, raw_payload, board_id)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (source, external_id) DO UPDATE SET
			url          = excluded.url,
			title        = excluded.title,
			company      = excluded.company,
			location     = excluded.location,
			workplace    = excluded.workplace,
			description  = excluded.description,
			posted_at    = excluded.posted_at,
			last_seen_at = excluded.last_seen_at,
			closed_at    = NULL,
			raw_payload  = excluded.raw_payload,
			board_id     = coalesce(excluded.board_id, jobs.board_id)
		RETURNING id
	`

	job := fetched.Job

	var id int64

	err := db.QueryRowContext(ctx, query,
		job.Source, job.ExternalID, job.URL, job.Title, job.Company, job.Location,
		string(job.Workplace), job.Description, formatOptionalTime(job.PostedAt), fetched.Payload, board,
	).Scan(&id)
	if err != nil {
		return 0, fmt.Errorf("save job %s/%s: %w", job.Source, job.ExternalID, err)
	}

	return id, nil
}

// Matching returns the jobs with one of filter.Statuses. If filter.Query is not empty, Matching returns only the jobs
// that contain all its words, best match first. Otherwise the jobs found most recently come first.
func (r *JobRepository) Matching(ctx context.Context, filter domain.JobFilter) ([]domain.Job, error) {
	const listQuery = `
		SELECT ` + jobColumns + `
		FROM jobs
		WHERE jobs.status IN (SELECT value FROM json_each(?))
		ORDER BY jobs.first_seen_at DESC, jobs.id DESC
		LIMIT ? OFFSET ?
	`

	const searchQuery = `
		SELECT ` + jobColumns + `
		FROM jobs_fts
		JOIN jobs ON jobs.id = jobs_fts.rowid
		WHERE jobs_fts MATCH ? AND jobs.status IN (SELECT value FROM json_each(?))
		ORDER BY jobs_fts.rank, jobs.id DESC
		LIMIT ? OFFSET ?
	`

	statuses, err := json.Marshal(filter.Statuses)
	if err != nil {
		return nil, fmt.Errorf("find jobs: %w", err)
	}

	var rows *sql.Rows

	if match := matchExpression(filter.Query); match == "" {
		rows, err = r.db.QueryContext(ctx, listQuery, string(statuses), filter.Limit, filter.Offset)
	} else {
		rows, err = r.db.QueryContext(ctx, searchQuery, match, string(statuses), filter.Limit, filter.Offset)
	}

	if err != nil {
		return nil, fmt.Errorf("find jobs: %w", err)
	}

	defer func() { _ = rows.Close() }()

	jobs := make([]domain.Job, 0)
	for rows.Next() {
		job, err := scanJob(rows)
		if err != nil {
			return nil, fmt.Errorf("find jobs: %w", err)
		}

		jobs = append(jobs, job)
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("find jobs: %w", err)
	}

	return jobs, nil
}

// ByID returns ErrNotFound if no job has the ID.
func (r *JobRepository) ByID(ctx context.Context, id int64) (domain.Job, error) {
	const query = `SELECT ` + jobColumns + ` FROM jobs WHERE jobs.id = ?`

	job, err := scanJob(r.db.QueryRowContext(ctx, query, id))
	if errors.Is(err, sql.ErrNoRows) {
		return domain.Job{}, jobNotFoundError(id)
	}

	if err != nil {
		return domain.Job{}, fmt.Errorf("job %d: %w", id, err)
	}

	return job, nil
}

// Notes returns the notes of a job, oldest first.
func (r *JobRepository) Notes(ctx context.Context, jobID int64) ([]domain.Note, error) {
	const query = `
		SELECT id, body, created_at
		FROM job_notes
		WHERE job_id = ?
		ORDER BY created_at, id
	`

	rows, err := r.db.QueryContext(ctx, query, jobID)
	if err != nil {
		return nil, fmt.Errorf("notes of job %d: %w", jobID, err)
	}

	defer func() { _ = rows.Close() }()

	notes := make([]domain.Note, 0)
	for rows.Next() {
		var note domain.Note
		if err := rows.Scan(&note.ID, &note.Body, timeColumn{&note.CreatedAt}); err != nil {
			return nil, fmt.Errorf("notes of job %d: %w", jobID, err)
		}

		notes = append(notes, note)
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("notes of job %d: %w", jobID, err)
	}

	return notes, nil
}

// StatusChanges returns the status history of a job, oldest first.
func (r *JobRepository) StatusChanges(ctx context.Context, jobID int64) ([]domain.StatusChange, error) {
	const query = `
		SELECT from_status, to_status, changed_at
		FROM job_status_changes
		WHERE job_id = ?
		ORDER BY changed_at, id
	`

	rows, err := r.db.QueryContext(ctx, query, jobID)
	if err != nil {
		return nil, fmt.Errorf("status history of job %d: %w", jobID, err)
	}

	defer func() { _ = rows.Close() }()

	changes := make([]domain.StatusChange, 0)
	for rows.Next() {
		var change domain.StatusChange
		if err := rows.Scan(&change.From, &change.To, timeColumn{&change.ChangedAt}); err != nil {
			return nil, fmt.Errorf("status history of job %d: %w", jobID, err)
		}

		changes = append(changes, change)
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("status history of job %d: %w", jobID, err)
	}

	return changes, nil
}

// Update changes the status, adds the note, or does both in one transaction. A new status goes into the status history.
// If the job has the status already, the status does not change. Update returns ErrNotFound if no job has the ID.
func (r *JobRepository) Update(ctx context.Context, id int64, update domain.JobUpdate) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("update job %d: %w", id, err)
	}

	defer func() { _ = tx.Rollback() }()

	if err := applyUpdate(ctx, tx, id, update); err != nil {
		return err
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("update job %d: %w", id, err)
	}

	return nil
}

func applyUpdate(ctx context.Context, tx *sql.Tx, id int64, update domain.JobUpdate) error {
	const (
		statusQuery    = `SELECT status FROM jobs WHERE id = ?`
		setStatusQuery = `
			UPDATE jobs
			SET status = ?, status_changed_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now')
			WHERE id = ?
		`
		recordChangeQuery = `
			INSERT INTO job_status_changes (job_id, from_status, to_status, changed_at)
			SELECT id, ?, status, status_changed_at FROM jobs WHERE id = ?
		`
		addNoteQuery = `INSERT INTO job_notes (job_id, body) VALUES (?, ?)`
	)

	var current domain.JobStatus

	err := tx.QueryRowContext(ctx, statusQuery, id).Scan(&current)
	if errors.Is(err, sql.ErrNoRows) {
		return jobNotFoundError(id)
	}

	if err != nil {
		return fmt.Errorf("update job %d: %w", id, err)
	}

	if update.Status != "" && update.Status != current {
		_, err := tx.ExecContext(ctx, setStatusQuery, string(update.Status), id)
		if err == nil {
			_, err = tx.ExecContext(ctx, recordChangeQuery, string(current), id)
		}

		if err != nil {
			return fmt.Errorf("set status of job %d: %w", id, err)
		}
	}

	if update.Note != "" {
		if _, err := tx.ExecContext(ctx, addNoteQuery, id, update.Note); err != nil {
			return fmt.Errorf("add note to job %d: %w", id, err)
		}
	}

	return nil
}

func jobNotFoundError(id int64) error {
	return fmt.Errorf("job %d: %w", id, ErrNotFound)
}

type rowScanner interface {
	Scan(dest ...any) error
}

func scanJob(row rowScanner) (domain.Job, error) {
	var job domain.Job

	err := row.Scan(
		&job.ID, &job.Source, &job.ExternalID, &job.URL, &job.Title, &job.Company, &job.Location,
		&job.Workplace, &job.Description, timeColumn{&job.PostedAt}, timeColumn{&job.FirstSeenAt},
		timeColumn{&job.LastSeenAt}, timeColumn{&job.ClosedAt}, &job.Status, timeColumn{&job.StatusChangedAt},
	)

	return job, err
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
