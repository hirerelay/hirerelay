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

	"github.com/hirerelay/hirerelay/internal/db"
	"github.com/hirerelay/hirerelay/internal/domain"
)

const storedTimeLayout = "2006-01-02T15:04:05.000Z"

const jobColumns = `
	jobs.id, jobs.source, jobs.external_id, jobs.url, jobs.title, jobs.company, jobs.location,
	jobs.workplace, jobs.description, jobs.posted_at, jobs.first_seen_at, jobs.last_seen_at,
	jobs.closed_at, jobs.status, jobs.status_changed_at`

type JobRepository struct {
	database *db.Database
}

func NewJobRepository(database *db.Database) *JobRepository {
	return &JobRepository{database: database}
}

// Upsert saves a job from a source. If the source gave a job with the same external ID before, Upsert updates the
// posting and keeps the status and the notes. A closed job becomes open again.
func (r *JobRepository) Upsert(ctx context.Context, job domain.Job, payload string) (int64, error) {
	var ids []int64

	save := func(ctx context.Context, tx *sql.Tx) error {
		var err error
		ids, _, err = upsertJobs(ctx, tx, sql.NullInt64{}, []domain.FetchedJob{{Job: job, Payload: payload}})

		return err
	}

	if err := r.database.Write(ctx, save); err != nil {
		return 0, err
	}

	return ids[0], nil
}

// Add saves a new job and returns its ID and true. If a job with the same source and external ID exists, Add changes
// nothing and returns the ID of that job and false.
func (r *JobRepository) Add(ctx context.Context, job domain.Job, payload string) (int64, bool, error) {
	const (
		insertQuery = `
			INSERT INTO jobs (source, external_id, url, title, company, location, workplace,
			                  description, posted_at, raw_payload)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT (source, external_id) DO NOTHING
			RETURNING id
		`
		existingQuery = `SELECT id FROM jobs WHERE source = ? AND external_id = ?`
	)

	var (
		id      int64
		created bool
	)

	save := func(ctx context.Context, tx *sql.Tx) error {
		arguments := []any{
			job.Source, job.ExternalID, job.URL, job.Title, job.Company, job.Location, string(job.Workplace),
			job.Description, formatOptionalTime(job.PostedAt), payload,
		}

		err := tx.QueryRowContext(ctx, insertQuery, arguments...).Scan(&id)
		if errors.Is(err, sql.ErrNoRows) {
			return tx.QueryRowContext(ctx, existingQuery, job.Source, job.ExternalID).Scan(&id)
		}

		created = err == nil

		return err
	}

	if err := r.database.Write(ctx, save); err != nil {
		return 0, false, fmt.Errorf("add job %s/%s: %w", job.Source, job.ExternalID, err)
	}

	return id, created, nil
}

// SyncBoard saves the jobs of one complete fetch of a board in one transaction, as Upsert does. Then it closes the
// open jobs of the board that the fetch did not have.
func (r *JobRepository) SyncBoard(
	ctx context.Context, boardID int64, fetched []domain.FetchedJob,
) (domain.BoardSync, error) {
	const closeMissingQuery = `
		UPDATE jobs SET closed_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now')
		WHERE board_id = ? AND closed_at IS NULL
		  AND external_id NOT IN (SELECT value FROM json_each(?))
	`

	externalIDs := make([]string, len(fetched))
	for i, job := range fetched {
		externalIDs[i] = job.Job.ExternalID
	}

	seen, err := json.Marshal(externalIDs)
	if err != nil {
		return domain.BoardSync{}, fmt.Errorf("sync board %d: %w", boardID, err)
	}

	sync := domain.BoardSync{Found: len(fetched)}
	board := sql.NullInt64{Int64: boardID, Valid: true}

	saveJobs := func(ctx context.Context, tx *sql.Tx) error {
		var err error
		if _, sync.New, err = upsertJobs(ctx, tx, board, fetched); err != nil {
			return err
		}

		result, err := tx.ExecContext(ctx, closeMissingQuery, boardID, string(seen))
		if err != nil {
			return fmt.Errorf("close the missing jobs: %w", err)
		}

		closed, err := result.RowsAffected()
		sync.Closed = int(closed)

		return err
	}

	if err := r.database.Write(ctx, saveJobs); err != nil {
		return domain.BoardSync{}, fmt.Errorf("sync board %d: %w", boardID, err)
	}

	return sync, nil
}

// upsertJobs saves the jobs as Upsert does and returns their IDs and the number of new jobs. If board is not valid, a
// job keeps the board that it has already. upsertJobs prepares its statements once, because SQLite parses the text of
// a statement again on each call, and this parsing took more time than the writes for a board of small jobs.
func upsertJobs(
	ctx context.Context, tx *sql.Tx, board sql.NullInt64, fetched []domain.FetchedJob,
) (ids []int64, newJobs int, err error) {
	const (
		isKnownQuery = `SELECT EXISTS (SELECT 1 FROM jobs WHERE source = ? AND external_id = ?)`
		upsertQuery  = `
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
	)

	isKnown, err := tx.PrepareContext(ctx, isKnownQuery)
	if err != nil {
		return nil, 0, fmt.Errorf("prepare the job check: %w", err)
	}
	defer func() { _ = isKnown.Close() }()

	upsert, err := tx.PrepareContext(ctx, upsertQuery)
	if err != nil {
		return nil, 0, fmt.Errorf("prepare the job upsert: %w", err)
	}
	defer func() { _ = upsert.Close() }()

	ids = make([]int64, len(fetched))

	for i, fetchedJob := range fetched {
		job := fetchedJob.Job

		var known bool
		if err := isKnown.QueryRowContext(ctx, job.Source, job.ExternalID).Scan(&known); err != nil {
			return nil, 0, fmt.Errorf("save job %s/%s: %w", job.Source, job.ExternalID, err)
		}

		if !known {
			newJobs++
		}

		arguments := []any{
			job.Source, job.ExternalID, job.URL, job.Title, job.Company, job.Location, string(job.Workplace),
			job.Description, formatOptionalTime(job.PostedAt), fetchedJob.Payload, board,
		}

		if err := upsert.QueryRowContext(ctx, arguments...).Scan(&ids[i]); err != nil {
			return nil, 0, fmt.Errorf("save job %s/%s: %w", job.Source, job.ExternalID, err)
		}
	}

	return ids, newJobs, nil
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

	query, arguments := listQuery, []any{string(statuses), filter.Limit, filter.Offset}
	if match := matchExpression(filter.Query); match != "" {
		query, arguments = searchQuery, append([]any{match}, arguments...)
	}

	jobs := make([]domain.Job, 0)

	find := func(ctx context.Context, tx *sql.Tx) error {
		rows, err := tx.QueryContext(ctx, query, arguments...)
		if err != nil {
			return err
		}

		defer func() { _ = rows.Close() }()

		for rows.Next() {
			job, err := scanJob(rows)
			if err != nil {
				return err
			}

			jobs = append(jobs, job)
		}

		return rows.Err()
	}

	if err := r.database.Read(ctx, find); err != nil {
		return nil, fmt.Errorf("find jobs: %w", err)
	}

	return jobs, nil
}

// ByID returns ErrNotFound if no job has the ID.
func (r *JobRepository) ByID(ctx context.Context, id int64) (domain.Job, error) {
	const query = `SELECT ` + jobColumns + ` FROM jobs WHERE jobs.id = ?`

	var job domain.Job

	read := func(ctx context.Context, tx *sql.Tx) error {
		var err error
		job, err = scanJob(tx.QueryRowContext(ctx, query, id))

		return err
	}

	err := r.database.Read(ctx, read)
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

	notes := make([]domain.Note, 0)

	readNotes := func(ctx context.Context, tx *sql.Tx) error {
		rows, err := tx.QueryContext(ctx, query, jobID)
		if err != nil {
			return err
		}

		defer func() { _ = rows.Close() }()

		for rows.Next() {
			var note domain.Note
			if err := rows.Scan(&note.ID, &note.Body, timeColumn{&note.CreatedAt}); err != nil {
				return err
			}

			notes = append(notes, note)
		}

		return rows.Err()
	}

	if err := r.database.Read(ctx, readNotes); err != nil {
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

	changes := make([]domain.StatusChange, 0)

	readChanges := func(ctx context.Context, tx *sql.Tx) error {
		rows, err := tx.QueryContext(ctx, query, jobID)
		if err != nil {
			return err
		}

		defer func() { _ = rows.Close() }()

		for rows.Next() {
			var change domain.StatusChange
			if err := rows.Scan(&change.From, &change.To, timeColumn{&change.ChangedAt}); err != nil {
				return err
			}

			changes = append(changes, change)
		}

		return rows.Err()
	}

	if err := r.database.Read(ctx, readChanges); err != nil {
		return nil, fmt.Errorf("status history of job %d: %w", jobID, err)
	}

	return changes, nil
}

// Update changes the status, adds the note, or does both in one transaction. A new status goes into the status history.
// If the job has the status already, the status does not change. Update returns ErrNotFound if no job has the ID.
func (r *JobRepository) Update(ctx context.Context, id int64, update domain.JobUpdate) error {
	apply := func(ctx context.Context, tx *sql.Tx) error {
		return applyUpdate(ctx, tx, id, update)
	}

	return r.database.Write(ctx, apply)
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

// execStatement gives the work of a transaction that runs one statement.
func execStatement(query string, arguments ...any) db.TxFunc {
	return func(ctx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, query, arguments...)
		return err
	}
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
