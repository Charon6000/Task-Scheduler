package database

import (
	"database/sql"
	"log/slog"

	"github.com/Charon6000/Task-Scheduler-API.git/internal/model"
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
func GetJobsCount(db *sql.DB, logger *slog.Logger) int {
	var count int
	err := db.QueryRow("SELECT count(*) FROM jobs").Scan(&count)
	if err != nil {
		logger.Error("Failed to count jobs.", slog.Any("err", err))
		return 0
	}
	logger.Info("Jobs:", slog.Any("count", count))
	return count
}
