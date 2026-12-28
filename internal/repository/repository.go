package repository

import (
	"database/sql"
	"log/slog"

	"github.com/Charon6000/Task-Scheduler-API.git/internal/model"
	"github.com/Charon6000/Task-Scheduler-API.git/internal/scheduler"
)

// creating a job by post method
func CreateJob(
	db *sql.DB,
	job *model.Job) error {

	query := `
		INSERT INTO jobs (
			name,
			url,
			method,
			cron,
			status,
			retry_limit,
			timeout,
			next_run
		)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8)
		RETURNING id;
		`

	return db.QueryRow(
		query,
		job.Name,
		job.URL,
		job.Method,
		job.Cron,
		job.Status,
		job.RetryLimit,
		job.Timeout,
		job.NextRun,
	).Scan(&job.ID)
}

// listing all jobs from database
func ListJobs(db *sql.DB) (*sql.Rows, error) {
	query := `
	SELECT 
	id, name, url, method, cron, status, retry_limit, timeout, next_run, created_at, updated_at 
	FROM jobs;
	`
	return db.Query(query)
}

// getting a job by id
func GetJob(db *sql.DB, id string) *sql.Row {
	query := `
	SELECT
		id,
		name,
		url,
		method,
		cron,
		status,
		retry_limit,
		timeout,
		next_run,
		created_at,
		updated_at
	FROM jobs
	WHERE id = $1
	`
	return db.QueryRow(query, id)
}

// getting how many jobs is in database
func GetJobsCount(db *sql.DB) (int, error) {
	var count int
	err := db.QueryRow("SELECT count(*) FROM jobs").Scan(&count)
	return count, err
}

// getting how many job runs
func GetJobRunsCount(db *sql.DB, logger *slog.Logger) int {
	var count int
	err := db.QueryRow("SELECT count(*) FROM job_runs").Scan(&count)
	if err != nil {
		logger.Error("Failed to count jobs.", slog.Any("err", err))
		return 0
	}
	logger.Info("Jobruns:", slog.Any("count", count))
	return count
}

// getting the job that should be done right now
func GetDueJobs(db *sql.DB) (*sql.Rows, error) {
	query := `
	SELECT 
	id, name, url, method, cron, status, retry_limit, timeout, next_run, created_at, updated_at 
	FROM jobs
	WHERE next_run <= NOW()
	`
	return db.Query(query)
}

// updating specific job with specific id
func UpdateJob(db *sql.DB, job *model.Job) error {
	query := `
	UPDATE jobs
	SET 
		name = $2,
		url = $3,
		method = $4,
		cron = $5,
		status = $6,
		retry_limit = $7,
		timeout = $8,
		next_run = $9,
		updated_at = NOW()
	WHERE id = $1
	`

	result, err := db.Exec(query,
		job.ID,
		job.Name,
		job.URL,
		job.Method,
		job.Cron,
		job.Status,
		job.RetryLimit,
		job.Timeout,
		job.NextRun,
	)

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

// deleting job with specific id
func DeleteJob(db *sql.DB, id string) error {
	query := `
	DELETE 
	FROM jobs
	WHERE id = $1
	`
	_, err := db.Exec(query, id)
	return err
}

// deleting every job from database
func ClearJobs(db *sql.DB) error {
	query := `
	DELETE 
	FROM job_runs;
	DELETE 
	FROM jobs;
	`
	_, err := db.Exec(query)
	return err
}

// creating a job_run by post method
func CreateJobRun(
	db *sql.DB,
	jobrun *model.JobRun) error {

	query := `
		INSERT INTO job_runs (
			job_id,
			status,
			started_at,
			finished_at,
			error,
			duration_ms
		)
		VALUES ($1,$2,$3,$4,$5,$6)
		RETURNING id;
		`

	return db.QueryRow(
		query,
		jobrun.Job_id,
		jobrun.Status,
		jobrun.StartedAt,
		jobrun.FinishedAt,
		jobrun.Error,
		jobrun.DurationMS,
	).Scan(&jobrun.ID)
}

// listing all jobruns from database
func ListJobRuns(db *sql.DB) (*sql.Rows, error) {
	query := `
	SELECT 
	id, job_id, status, started_at, finished_at, error, duration_ms
	FROM job_runs;
	`
	return db.Query(query)
}

// updating next_run for cyclical jobs
func UpdateJobNextRun(db *sql.DB, job *model.Job) error {
	nextRun, err := scheduler.CalcNextRun(job.Cron, job.NextRun)

	if err != nil {
		return err
	}

	query := `
	UPDATE jobs
	SET
		next_run = $1,
		updated_at = NOW()
	WHERE id = $2;
	`

	result, err := db.Exec(query, nextRun, job.ID)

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
