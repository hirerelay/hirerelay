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

	"github.com/hirerelay/hirerelay/internal/db"
	"github.com/hirerelay/hirerelay/internal/domain"
)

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

// UpsertAll saves the jobs as Upsert does and returns the number of new jobs. A job keeps the career page that it has
// already, and UpsertAll closes no job.
func (r *JobRepository) UpsertAll(ctx context.Context, fetched []domain.FetchedJob) (int, error) {
	var newJobs int

	save := func(ctx context.Context, tx *sql.Tx) error {
		var err error
		_, newJobs, err = upsertJobs(ctx, tx, sql.NullInt64{}, fetched)

		return err
	}

	if err := r.database.Write(ctx, save); err != nil {
		return 0, fmt.Errorf("save %d jobs: %w", len(fetched), err)
	}

	return newJobs, nil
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

// SyncCareerPage saves the jobs of one complete fetch of a career page in one transaction, as Upsert does. Then it
// closes the open jobs of the career page that the fetch did not have.
func (r *JobRepository) SyncCareerPage(
	ctx context.Context, careerPageID int64, fetched []domain.FetchedJob,
) (domain.CareerPageSync, error) {
	const closeMissingQuery = `
		UPDATE jobs SET closed_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now')
		WHERE career_page_id = ? AND closed_at IS NULL
		  AND external_id NOT IN (SELECT value FROM json_each(?))
	`

	externalIDs := make([]string, len(fetched))
	for i, job := range fetched {
		externalIDs[i] = job.Job.ExternalID
	}

	seen, err := json.Marshal(externalIDs)
	if err != nil {
		return domain.CareerPageSync{}, fmt.Errorf("sync career page %d: %w", careerPageID, err)
	}

	sync := domain.CareerPageSync{Found: len(fetched)}
	careerPage := sql.NullInt64{Int64: careerPageID, Valid: true}

	saveJobs := func(ctx context.Context, tx *sql.Tx) error {
		var err error
		if _, sync.New, err = upsertJobs(ctx, tx, careerPage, fetched); err != nil {
			return err
		}

		result, err := tx.ExecContext(ctx, closeMissingQuery, careerPageID, string(seen))
		if err != nil {
			return fmt.Errorf("close the missing jobs: %w", err)
		}

		closed, err := result.RowsAffected()
		sync.Closed = int(closed)

		return err
	}

	if err := r.database.Write(ctx, saveJobs); err != nil {
		return domain.CareerPageSync{}, fmt.Errorf("sync career page %d: %w", careerPageID, err)
	}

	return sync, nil
}

// upsertJobs saves the jobs as Upsert does and returns their IDs and the number of new jobs. If career page is not
// valid, a job keeps the career page that it has already. upsertJobs prepares its statements once, because SQLite
// parses the text of a statement again on each call, and this parsing took more time than the writes for a career page
// of small jobs.
func upsertJobs(
	ctx context.Context, tx *sql.Tx, careerPage sql.NullInt64, fetched []domain.FetchedJob,
) (ids []int64, newJobs int, err error) {
	const (
		isKnownQuery = `SELECT EXISTS (SELECT 1 FROM jobs WHERE source = ? AND external_id = ?)`
		upsertQuery  = `
			INSERT INTO jobs (source, external_id, url, title, company, location, workplace,
			                  description, posted_at, raw_payload, career_page_id)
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
				career_page_id     = coalesce(excluded.career_page_id, jobs.career_page_id)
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
			job.Description, formatOptionalTime(job.PostedAt), fetchedJob.Payload, careerPage,
		}

		if err := upsert.QueryRowContext(ctx, arguments...).Scan(&ids[i]); err != nil {
			return nil, 0, fmt.Errorf("save job %s/%s: %w", job.Source, job.ExternalID, err)
		}
	}

	return ids, newJobs, nil
}

// Matching returns the jobs with one of filter.Statuses that meet filter.Criteria. If filter.Query is not empty,
// Matching returns only the jobs that contain all its words, best match first. Otherwise the jobs found most recently
// come first. For PostedWithinDays, a job without a posting date counts from the time when hirerelay found it.
func (r *JobRepository) Matching(ctx context.Context, filter domain.JobFilter) ([]domain.Job, error) {
	jobs := make([]domain.Job, 0)
	skip := filter.Offset

	collect := func(job domain.Job) bool {
		switch {
		case skip > 0:
			skip--
			return true
		case len(jobs) < filter.Limit:
			jobs = append(jobs, job)
			return len(jobs) < filter.Limit
		default:
			return false
		}
	}

	if err := r.visitMatching(ctx, filter, collect); err != nil {
		return nil, fmt.Errorf("find jobs: %w", err)
	}

	return jobs, nil
}

// CountMatching returns the number of jobs that Matching finds with no limit and no offset.
func (r *JobRepository) CountMatching(ctx context.Context, filter domain.JobFilter) (int, error) {
	count := 0

	countJob := func(domain.Job) bool {
		count++
		return true
	}

	if err := r.visitMatching(ctx, filter, countJob); err != nil {
		return 0, fmt.Errorf("count jobs: %w", err)
	}

	return count, nil
}

// visitMatching gives each job that Matching finds to visit, in the order of Matching, until visit returns false. The
// database checks the statuses, the query and the posting date; Criteria.Matches checks the other conditions.
func (r *JobRepository) visitMatching(ctx context.Context, filter domain.JobFilter, visit func(domain.Job) bool) error {
	const (
		conditions = `
			jobs.status IN (SELECT value FROM json_each(?))
			AND (? = '' OR coalesce(jobs.posted_at, jobs.first_seen_at) >= strftime('%Y-%m-%dT%H:%M:%fZ', 'now', ?))`
		listQuery = `
			SELECT ` + jobColumns + `
			FROM jobs
			WHERE ` + conditions + `
			ORDER BY jobs.first_seen_at DESC, jobs.id DESC`
		searchQuery = `
			SELECT ` + jobColumns + `
			FROM jobs_fts
			JOIN jobs ON jobs.id = jobs_fts.rowid
			WHERE jobs_fts MATCH ? AND ` + conditions + `
			ORDER BY jobs_fts.rank, jobs.id DESC`
	)

	statuses, err := json.Marshal(filter.Statuses)
	if err != nil {
		return err
	}

	criteria := filter.Criteria

	postedWithin := ""
	if criteria.PostedWithinDays > 0 {
		postedWithin = fmt.Sprintf("-%d days", criteria.PostedWithinDays)
	}

	query, arguments := listQuery, []any{string(statuses), postedWithin, postedWithin}
	if match := matchExpression(filter.Query); match != "" {
		query, arguments = searchQuery, append([]any{match}, arguments...)
	}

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

			if criteria.Matches(job) && !visit(job) {
				return nil
			}
		}

		return rows.Err()
	}

	return r.database.Read(ctx, find)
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

// ByIDs returns the jobs with the IDs. An ID that no job has is not in the map.
func (r *JobRepository) ByIDs(ctx context.Context, ids []int64) (map[int64]domain.Job, error) {
	const query = `SELECT ` + jobColumns + ` FROM jobs WHERE jobs.id IN (SELECT value FROM json_each(?))`

	list, err := json.Marshal(ids)
	if err != nil {
		return nil, err
	}

	jobs := make(map[int64]domain.Job, len(ids))

	read := func(ctx context.Context, tx *sql.Tx) error {
		rows, err := tx.QueryContext(ctx, query, string(list))
		if err != nil {
			return err
		}

		defer func() { _ = rows.Close() }()

		for rows.Next() {
			job, err := scanJob(rows)
			if err != nil {
				return err
			}

			jobs[job.ID] = job
		}

		return rows.Err()
	}

	if err := r.database.Read(ctx, read); err != nil {
		return nil, fmt.Errorf("read %d jobs: %w", len(ids), err)
	}

	return jobs, nil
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

func jobNotFoundError(id int64) error {
	return fmt.Errorf("job %d: %w", id, ErrNotFound)
}

func scanJob(row rowScanner) (domain.Job, error) {
	var job domain.Job

	err := row.Scan(
		&job.ID,
		&job.Source,
		&job.ExternalID,
		&job.URL,
		&job.Title,
		&job.Company,
		&job.Location,
		&job.Workplace,
		&job.Description,
		timeColumn{&job.PostedAt},
		timeColumn{&job.FirstSeenAt},
		timeColumn{&job.LastSeenAt},
		timeColumn{&job.ClosedAt},
		&job.Status,
		timeColumn{&job.StatusChangedAt},
	)

	return job, err
}
