package repository

import (
	"database/sql"
	"io"
	"log/slog"
	"os"
	"testing"
	"time"

	"github.com/Charon6000/Task-Scheduler-API.git/internal/database"
	"github.com/Charon6000/Task-Scheduler-API.git/internal/model"
	"github.com/joho/godotenv"
)

// testDB connects to the test database and returns it with empty tables.
//
// The connection string comes from TEST_DATABASE_URL. A local .env file is
// loaded when present, but it is optional: in CI the variable is set by the
// workflow. Without a database the test is skipped, except in CI (the CI
// variable is set by GitHub Actions) where a missing database is a failure, so
// a broken workflow cannot go green by silently skipping everything.
func testDB(t *testing.T) *sql.DB {
	t.Helper()

	_ = godotenv.Load("../../.env")

	if os.Getenv("TEST_DATABASE_URL") == "" {
		if os.Getenv("CI") != "" {
			t.Fatal("TEST_DATABASE_URL is not set in CI")
		}
		t.Skip("TEST_DATABASE_URL is not set: skipping database integration test")
	}

	db, err := database.NetTestPostgres()
	if err != nil {
		t.Fatalf("database connection error: %v", err)
	}
	if err := ClearJobs(db); err != nil {
		db.Close()
		t.Fatalf("ClearJobs() error: %v", err)
	}

	t.Cleanup(func() {
		_ = ClearJobs(db)
		db.Close()
	})
	return db
}

func discardLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

// sampleJob returns a valid active job that is not due for two days.
func sampleJob(name string) model.Job {
	return model.Job{
		Name:       name,
		URL:        "https://example.com",
		Method:     "GET",
		Cron:       "* * * * *",
		Status:     "ACTIVE",
		RetryLimit: 3,
		Timeout:    5,
		NextRun:    time.Now().UTC().Add(48 * time.Hour),
	}
}

// dueJob returns a valid active job whose next_run is two days in the past
// (plus offset, so tests can control the order). The margin is large on
// purpose, so the result does not depend on the database time zone.
func dueJob(name string, offset time.Duration) model.Job {
	job := sampleJob(name)
	job.NextRun = time.Now().UTC().Add(-48*time.Hour + offset)
	return job
}

func mustCreate(t *testing.T, db *sql.DB, job model.Job) model.Job {
	t.Helper()
	if err := CreateJob(db, &job); err != nil {
		t.Fatalf("CreateJob() function error: %v", err)
	}
	return job
}

func fetchJob(db *sql.DB, id string) (model.Job, error) {
	var job model.Job
	err := GetJob(db, id).Scan(
		&job.ID,
		&job.Name,
		&job.URL,
		&job.Method,
		&job.Cron,
		&job.Status,
		&job.RetryLimit,
		&job.Timeout,
		&job.NextRun,
		&job.CreatedAt,
		&job.UpdatedAt,
	)
	return job, err
}

func mustFetch(t *testing.T, db *sql.DB, id string) model.Job {
	t.Helper()
	job, err := fetchJob(db, id)
	if err != nil {
		t.Fatalf("GetJob() function error: %v", err)
	}
	return job
}

func countRows(t *testing.T, rows *sql.Rows) int {
	t.Helper()
	defer rows.Close()

	n := 0
	for rows.Next() {
		n++
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("iterating rows: %v", err)
	}
	return n
}

// runsOf returns the recorded runs of one job.
func runsOf(t *testing.T, db *sql.DB, jobID string) []model.JobRun {
	t.Helper()

	rows, err := ListJobRuns(db)
	if err != nil {
		t.Fatalf("ListJobRuns() function error: %v", err)
	}
	defer rows.Close()

	var runs []model.JobRun
	for rows.Next() {
		var run model.JobRun
		if err := rows.Scan(&run.ID, &run.Job_id, &run.Status, &run.StartedAt,
			&run.FinishedAt, &run.Error, &run.DurationMS); err != nil {
			t.Fatalf("scanning job run: %v", err)
		}
		if run.Job_id == jobID {
			runs = append(runs, run)
		}
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("iterating job runs: %v", err)
	}
	return runs
}

// missingID is a well formed UUID that no job has.
const missingID = "00000000-0000-0000-0000-000000000000"
