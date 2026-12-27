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
		t.Log("No .env file found, using environment variables")
	}

	// connecting to test database
	db, err := database.NetTestPostgres()
	if err != nil {
		t.Fatalf("database connection error: %v", err)
	}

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

	db.Close()
}

// testing if you can list jobs with proper values after changes
func TestListJob(t *testing.T) {
	// loading envioronment variables
	err := godotenv.Load("../../.env")
	if err != nil {
		t.Log("No .env file found, using environment variables")
	}

	// connecting to test database
	db, err := database.NetTestPostgres()
	if err != nil {
		t.Fatalf("database connection error: %v", err)
	}

	// Clearing created test jobs
	if err = ClearJobs(db); err != nil {
		t.Fatalf("ClearJobs() error: %v", err)
	}

	// tested job to create
	job := model.Job{
		Name:       "Proper listing Job test",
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

	// creating job
	job.URL = "https://example2.com"
	err = CreateJob(db, &job)
	if err != nil {
		t.Fatalf(`CreateJob() function error: %v`, err)
	}

	rows, err := ListJobs(db)
	if err != nil {
		t.Fatalf("ListJobs() function error: %v", err)
	}

	var count int = 0

	// taking all jobs and checking if they are correct
	for rows.Next() {
		count++
	}

	if count != 2 {
		t.Fatal("ListJobs() function error: Haven't get all jobs after creation.")
	}

	// checking if function will get jobs after one being removed
	err = DeleteJob(db, job.ID)
	if err != nil {
		t.Fatalf("DeleteJob() function error: %v", err)
	}

	rows, err = ListJobs(db)
	if err != nil {
		t.Fatalf("ListJobs() function error: %v", err)
	}

	count = 0

	for rows.Next() {
		count++
	}

	if count != 1 {
		t.Fatal("ListJobs() function error: Haven't get all jobs after one being removed.")
	}

	// Clearing created test jobs and checking if function will notice
	if err = ClearJobs(db); err != nil {
		t.Fatalf("ClearJobs() error: %v", err)
	}

	rows, err = ListJobs(db)
	if err != nil {
		t.Fatalf("ListJobs() function error: %v", err)
	}

	count = 0

	for rows.Next() {
		count++
	}

	if count != 0 {
		t.Fatal("ListJobs() function error: Haven't get all jobs after table being cleared.")
	}

	db.Close()
}

// tetsing deletion after creating a job
func TestDeleteJob(t *testing.T) {
	// loading envioronment variables
	err := godotenv.Load("../../.env")
	if err != nil {
		t.Log("No .env file found, using environment variables")
	}

	// connecting to test database
	db, err := database.NetTestPostgres()
	if err != nil {
		t.Fatalf("database connection error: %v", err)
	}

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

	// Deleting created test job
	err = DeleteJob(db, job.ID)
	if err != nil {
		t.Fatalf("DeleteJob() function error: %v", err)
	}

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

	if err == nil {
		t.Fatalf("DeleteJob() function error: Hadn't deleted a job")
	}

	db.Close()
}

func TestGetJobsCount(t *testing.T) {
	// loading envioronment variables
	err := godotenv.Load("../../.env")
	if err != nil {
		t.Log("No .env file found, using environment variables")
	}

	// connecting to test database
	db, err := database.NetTestPostgres()
	if err != nil {
		t.Fatalf("database connection error: %v", err)
	}

	// Clearing created test jobs
	if err = ClearJobs(db); err != nil {
		t.Fatalf("ClearJobs() error: %v", err)
	}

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

	count, err := GetJobsCount(db)
	if err != nil {
		t.Fatalf("GetJobsCount() function error: %v", err)
	}

	if count != 1 {
		t.Fatal("GetJobsCount() function error: Doesn't take all jobs")
	}

	// Deleting created test job
	err = DeleteJob(db, job.ID)
	if err != nil {
		t.Fatalf("DeleteJob() function error: %v", err)
	}

	count, err = GetJobsCount(db)
	if err != nil {
		t.Fatalf("GetJobsCount() function error: %v", err)
	}

	if count != 0 {
		t.Fatal("GetJobsCount() function error: Doesn't take all jobs")
	}

	db.Close()
}
