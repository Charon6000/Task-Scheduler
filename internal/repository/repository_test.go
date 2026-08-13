package repository

import (
	"testing"
	"time"

	"github.com/Charon6000/Task-Scheduler-API.git/internal/database"
	"github.com/Charon6000/Task-Scheduler-API.git/internal/model"
	"github.com/joho/godotenv"
)

// testing if you can create job with proper values
func TestCreateJob(t *testing.T) {
	// loading envioronment variables
	err := godotenv.Load("../../.env")
	if err != nil {
		t.Fatalf("Failed to load .env file: %v", err)
	}

	// connecting to test database
	db, err := database.NetTestPostgres()
	if err != nil {
		t.Fatalf("database connection error: %v", err)
	}
	defer db.Close()

	// tested job to create
	job := model.Job{
		Name:       "Proper creating Job test",
		URL:        "https://example.com",
		Method:     "GET",
		Cron:       "* * * * *",
		Status:     "ACTIVE",
		RetryLimit: 3,
		Timeout:    5,
		NextRun:    time.Date(2027, time.May, 12, 8, 0, 0, 0, time.Local),
	}

	// creating job
	err = CreateJob(db, &job)
	if err != nil {
		t.Fatalf(`CreateJob() function error: %v`, err)
	}

	// checking if the job was created
	var jobGotten model.Job
	err = GetJob(db, job.ID).Scan(
		&jobGotten.ID,
		&jobGotten.Name,
		&jobGotten.URL,
		&jobGotten.Method,
		&jobGotten.Cron,
		&jobGotten.Status,
		&jobGotten.RetryLimit,
		&jobGotten.Timeout,
		&jobGotten.NextRun,
		&jobGotten.CreatedAt,
		&jobGotten.UpdatedAt)

	if err != nil {
		t.Fatalf("GetJob() function error: %v", err)
	}

	if job.Name != jobGotten.Name {
		t.Errorf("Job name expected: %q - Job name gotten %q", job.Name, jobGotten.Name)
	}

	if job.URL != jobGotten.URL {
		t.Errorf("Job url expected: %q - Job url gotten %q", job.URL, jobGotten.URL)
	}

	// Deleting created test job
	err = DeleteJob(db, job.ID)
	if err != nil {
		t.Fatalf("DeleteJob() function error: %v", err)
	}

}
