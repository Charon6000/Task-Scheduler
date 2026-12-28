package repository

import (
	"context"
	"database/sql"
	"time"

	"github.com/Charon6000/Task-Scheduler-API.git/internal/model"
)

// Store is the context aware part of the repository used by the scheduler and
// the worker pool. It implements scheduler.Claimer and worker.Store.
//
// All timestamps are stored as UTC wall-clock values, because the next_run,
// started_at and finished_at columns are TIMESTAMP (without time zone). The
// queries below therefore compare against NOW() AT TIME ZONE 'UTC' and never
// depend on the time zone of the database session.
type Store struct {
	db *sql.DB
}

// NewStore returns a Store that uses db.
func NewStore(db *sql.DB) *Store {
	return &Store{db: db}
}

// claimDueJobsQuery atomically picks due, active jobs and leases them.
//
// FOR UPDATE SKIP LOCKED lets several schedulers (or several polls) run side by
// side without ever picking the same job twice.
//
// Instead of leaving next_run in the past, the job is leased: next_run is
// pushed far enough ahead to cover every attempt (timeout plus a 30 s margin,
// times retry_limit+1, plus 60 s). When the worker finishes it overwrites
// next_run with the real next cron time. If the application dies in the
// meantime, the lease expires and the job simply becomes due again, so a job
// is never lost (at-least-once execution).
const claimDueJobsQuery = `
WITH due AS (
	SELECT id
	FROM jobs
	WHERE status = 'ACTIVE'
	  AND next_run IS NOT NULL
	  AND next_run <= (NOW() AT TIME ZONE 'UTC')
	ORDER BY next_run
	LIMIT $1
	FOR UPDATE SKIP LOCKED
)
UPDATE jobs j
SET next_run = (NOW() AT TIME ZONE 'UTC')
	+ make_interval(secs => (((j.timeout + 30) * (j.retry_limit + 1) + 60))::double precision),
	updated_at = NOW()
FROM due
WHERE j.id = due.id
RETURNING j.id, j.name, j.url, j.method, COALESCE(j.cron, ''), j.status,
	j.retry_limit, j.timeout, j.next_run, j.created_at, j.updated_at
`

// ClaimDueJobs returns up to limit jobs that are due and leases them (see
// claimDueJobsQuery). The oldest due jobs come first. The NextRun field of the
// returned jobs holds the lease deadline, not the original schedule.
func (s *Store) ClaimDueJobs(ctx context.Context, limit int) ([]model.Job, error) {
	if limit <= 0 {
		return nil, nil
	}

	rows, err := s.db.QueryContext(ctx, claimDueJobsQuery, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var jobs []model.Job
	for rows.Next() {
		var job model.Job
		var nextRun sql.NullTime
		if err := rows.Scan(
			&job.ID,
			&job.Name,
			&job.URL,
			&job.Method,
			&job.Cron,
			&job.Status,
			&job.RetryLimit,
			&job.Timeout,
			&nextRun,
			&job.CreatedAt,
			&job.UpdatedAt,
		); err != nil {
			return nil, err
		}
		if nextRun.Valid {
			job.NextRun = nextRun.Time
		}
		jobs = append(jobs, job)
	}
	return jobs, rows.Err()
}

// SaveRun records one execution of a job and fills in run.ID.
func (s *Store) SaveRun(ctx context.Context, run *model.JobRun) error {
	const query = `
		INSERT INTO job_runs (job_id, status, started_at, finished_at, error, duration_ms)
		VALUES ($1, $2, $3, $4, $5, $6)
		RETURNING id;
	`
	return s.db.QueryRowContext(ctx, query,
		run.Job_id,
		run.Status,
		run.StartedAt.UTC(),
		run.FinishedAt.UTC(),
		run.Error,
		run.DurationMS,
	).Scan(&run.ID)
}

// Reschedule sets the next execution time of a recurring job. It returns
// sql.ErrNoRows if the job does not exist any more.
func (s *Store) Reschedule(ctx context.Context, jobID string, next time.Time) error {
	const query = `
		UPDATE jobs
		SET next_run = $2, updated_at = NOW()
		WHERE id = $1;
	`
	return s.execOne(ctx, query, jobID, next.UTC())
}

// Complete sets the final status of a job that will not run again. It returns
// sql.ErrNoRows if the job does not exist any more.
func (s *Store) Complete(ctx context.Context, jobID, status string) error {
	const query = `
		UPDATE jobs
		SET status = $2, updated_at = NOW()
		WHERE id = $1;
	`
	return s.execOne(ctx, query, jobID, status)
}

func (s *Store) execOne(ctx context.Context, query string, args ...any) error {
	result, err := s.db.ExecContext(ctx, query, args...)
	if err != nil {
		return err
	}
	rows, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if rows == 0 {
		return sql.ErrNoRows
	}
	return nil
}
