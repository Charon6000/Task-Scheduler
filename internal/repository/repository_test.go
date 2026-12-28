package repository

import (
	"database/sql"
	"testing"
	"time"

	"github.com/Charon6000/Task-Scheduler-API.git/internal/model"
)

// testing if you can create job with proper values
func TestCreateJob(t *testing.T) {
	db := testDB(t)

	// tested job to create
	job := model.Job{
		Name:       "Proper creating Job test",
		URL:        "https://example.com",
		Method:     "GET",
		Cron:       "* * * * *",
		Status:     "ACTIVE",
		RetryLimit: 3,
		Timeout:    5,
		NextRun:    time.Date(2027, time.May, 12, 8, 0, 0, 0, time.UTC),
	}

	// creating job
	err := CreateJob(db, &job)
	if err != nil {
		t.Fatalf(`CreateJob() function error: %v`, err)
	}
	if job.ID == "" {
		t.Fatal("CreateJob() did not fill in the job ID")
	}

	// checking if the job was created
	jobGotten := mustFetch(t, db, job.ID)

	if job.Name != jobGotten.Name {
		t.Errorf("Job name expected: %q - Job name gotten %q", job.Name, jobGotten.Name)
	}

	if job.URL != jobGotten.URL {
		t.Errorf("Job url expected: %q - Job url gotten %q", job.URL, jobGotten.URL)
	}

	if job.Method != jobGotten.Method || job.Cron != jobGotten.Cron || job.Status != jobGotten.Status {
		t.Errorf("Job fields differ: expected %+v - gotten %+v", job, jobGotten)
	}

	if job.RetryLimit != jobGotten.RetryLimit || job.Timeout != jobGotten.Timeout {
		t.Errorf("Job limits differ: expected %d/%d - gotten %d/%d",
			job.RetryLimit, job.Timeout, jobGotten.RetryLimit, jobGotten.Timeout)
	}

	if !job.NextRun.Equal(jobGotten.NextRun) {
		t.Errorf("Job next run expected: %v - gotten %v", job.NextRun, jobGotten.NextRun)
	}

	if jobGotten.CreatedAt.IsZero() || jobGotten.UpdatedAt.IsZero() {
		t.Error("created_at and updated_at should be filled in by the database")
	}

	// Deleting created test job
	err = DeleteJob(db, job.ID)
	if err != nil {
		t.Fatalf("DeleteJob() function error: %v", err)
	}
}

// testing if you can list jobs with proper values after changes
func TestListJob(t *testing.T) {
	db := testDB(t)

	// tested job to create
	job := sampleJob("Proper listing Job test")

	// creating job
	err := CreateJob(db, &job)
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

	// taking all jobs and checking if they are correct
	if count := countRows(t, rows); count != 2 {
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

	if count := countRows(t, rows); count != 1 {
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

	if count := countRows(t, rows); count != 0 {
		t.Fatal("ListJobs() function error: Haven't get all jobs after table being cleared.")
	}
}

// tetsing deletion after creating a job
func TestDeleteJob(t *testing.T) {
	db := testDB(t)

	job := mustCreate(t, db, sampleJob("Proper deleting Job test"))

	// Deleting created test job
	err := DeleteJob(db, job.ID)
	if err != nil {
		t.Fatalf("DeleteJob() function error: %v", err)
	}

	_, err = fetchJob(db, job.ID)
	if err == nil {
		t.Fatalf("DeleteJob() function error: Hadn't deleted a job")
	}
	if err != sql.ErrNoRows {
		t.Fatalf("GetJob() after deletion: expected sql.ErrNoRows, got %v", err)
	}
}

func TestGetJobsCount(t *testing.T) {
	db := testDB(t)

	// creating job
	job := mustCreate(t, db, sampleJob("Proper counting Job test"))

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
}

func TestGetJobNotFound(t *testing.T) {
	db := testDB(t)

	if _, err := fetchJob(db, missingID); err != sql.ErrNoRows {
		t.Fatalf("expected sql.ErrNoRows, got %v", err)
	}
}

func TestUpdateJob(t *testing.T) {
	db := testDB(t)
	job := mustCreate(t, db, sampleJob("before update"))

	job.Name = "after update"
	job.URL = "https://example.org/health"
	job.Method = "POST"
	job.Cron = "*/10 * * * *"
	job.Status = "PAUSED"
	job.RetryLimit = 7
	job.Timeout = 30
	job.NextRun = time.Date(2028, time.February, 3, 4, 5, 0, 0, time.UTC)

	if err := UpdateJob(db, &job); err != nil {
		t.Fatalf("UpdateJob() function error: %v", err)
	}

	got := mustFetch(t, db, job.ID)
	if got.Name != job.Name || got.URL != job.URL || got.Method != job.Method ||
		got.Cron != job.Cron || got.Status != job.Status ||
		got.RetryLimit != job.RetryLimit || got.Timeout != job.Timeout {
		t.Errorf("job was not updated: expected %+v - gotten %+v", job, got)
	}
	if !got.NextRun.Equal(job.NextRun) {
		t.Errorf("next run expected %v - gotten %v", job.NextRun, got.NextRun)
	}
	if got.UpdatedAt.Before(got.CreatedAt) {
		t.Errorf("updated_at (%v) should not be before created_at (%v)", got.UpdatedAt, got.CreatedAt)
	}
}

func TestUpdateJobNotFound(t *testing.T) {
	db := testDB(t)

	job := sampleJob("does not exist")
	job.ID = missingID

	if err := UpdateJob(db, &job); err != sql.ErrNoRows {
		t.Fatalf("expected sql.ErrNoRows, got %v", err)
	}
}

func TestCreateJobRunAndListJobRuns(t *testing.T) {
	db := testDB(t)
	job := mustCreate(t, db, sampleJob("job with runs"))

	started := time.Date(2027, time.January, 3, 18, 0, 0, 0, time.UTC)
	ok := model.JobRun{
		Job_id: job.ID, Status: "SUCCESS",
		StartedAt: started, FinishedAt: started.Add(time.Second), DurationMS: 1000,
	}
	failed := model.JobRun{
		Job_id: job.ID, Status: "FAILED", Error: "unexpected status code 500",
		StartedAt: started.Add(time.Minute), FinishedAt: started.Add(time.Minute + 2*time.Second), DurationMS: 2000,
	}

	for _, run := range []*model.JobRun{&ok, &failed} {
		if err := CreateJobRun(db, run); err != nil {
			t.Fatalf("CreateJobRun() function error: %v", err)
		}
		if run.ID == "" {
			t.Fatal("CreateJobRun() did not fill in the run ID")
		}
	}

	runs := runsOf(t, db, job.ID)
	if len(runs) != 2 {
		t.Fatalf("expected 2 runs, got %d", len(runs))
	}

	byStatus := map[string]model.JobRun{}
	for _, run := range runs {
		byStatus[run.Status] = run
	}
	if got := byStatus["FAILED"]; got.Error != failed.Error || got.DurationMS != 2000 {
		t.Errorf("failed run not stored correctly: %+v", got)
	}
	if got := byStatus["SUCCESS"]; got.Error != "" || !got.StartedAt.Equal(started) {
		t.Errorf("successful run not stored correctly: %+v", got)
	}

	if got := GetJobRunsCount(db, discardLogger()); got != 2 {
		t.Errorf("GetJobRunsCount() = %d, want 2", got)
	}
}

func TestCreateJobRunRequiresExistingJob(t *testing.T) {
	db := testDB(t)

	now := time.Now().UTC()
	run := model.JobRun{Job_id: missingID, Status: "SUCCESS", StartedAt: now, FinishedAt: now}

	if err := CreateJobRun(db, &run); err == nil {
		t.Fatal("expected a foreign key error for a job that does not exist")
	}
}

func TestDeleteJobRemovesNothingElse(t *testing.T) {
	db := testDB(t)
	keep := mustCreate(t, db, sampleJob("keep"))
	drop := mustCreate(t, db, sampleJob("drop"))

	if err := DeleteJob(db, drop.ID); err != nil {
		t.Fatalf("DeleteJob() function error: %v", err)
	}

	if _, err := fetchJob(db, keep.ID); err != nil {
		t.Errorf("the other job should still exist: %v", err)
	}
}

func TestGetDueJobs(t *testing.T) {
	db := testDB(t)

	mustCreate(t, db, dueJob("due", 0))
	mustCreate(t, db, sampleJob("not due yet"))

	rows, err := GetDueJobs(db)
	if err != nil {
		t.Fatalf("GetDueJobs() function error: %v", err)
	}
	defer rows.Close()

	var names []string
	for rows.Next() {
		var job model.Job
		if err := rows.Scan(&job.ID, &job.Name, &job.URL, &job.Method, &job.Cron, &job.Status,
			&job.RetryLimit, &job.Timeout, &job.NextRun, &job.CreatedAt, &job.UpdatedAt); err != nil {
			t.Fatalf("scanning job: %v", err)
		}
		names = append(names, job.Name)
	}

	if len(names) != 1 || names[0] != "due" {
		t.Fatalf("expected only the due job, got %v", names)
	}
}

func TestUpdateJobNextRun(t *testing.T) {
	db := testDB(t)

	job := sampleJob("cyclical job")
	job.Cron = "0 12 * * *"
	job.NextRun = time.Date(2027, time.March, 1, 8, 0, 0, 0, time.UTC)
	job = mustCreate(t, db, job)

	if err := UpdateJobNextRun(db, &job); err != nil {
		t.Fatalf("UpdateJobNextRun() function error: %v", err)
	}

	want := time.Date(2027, time.March, 1, 12, 0, 0, 0, time.UTC)
	if got := mustFetch(t, db, job.ID).NextRun; !got.Equal(want) {
		t.Errorf("next run expected %v - gotten %v", want, got)
	}
}

func TestUpdateJobNextRunWithInvalidCron(t *testing.T) {
	db := testDB(t)

	job := sampleJob("broken cron")
	job.Cron = "definitely not cron"
	job.NextRun = time.Date(2027, time.March, 1, 8, 0, 0, 0, time.UTC)
	job = mustCreate(t, db, job)

	if err := UpdateJobNextRun(db, &job); err == nil {
		t.Fatal("expected an error for an invalid cron expression")
	}

	if got := mustFetch(t, db, job.ID).NextRun; !got.Equal(job.NextRun) {
		t.Errorf("next run must stay untouched, got %v", got)
	}
}

func TestUpdateJobNextRunNotFound(t *testing.T) {
	db := testDB(t)

	job := sampleJob("ghost")
	job.ID = missingID

	if err := UpdateJobNextRun(db, &job); err != sql.ErrNoRows {
		t.Fatalf("expected sql.ErrNoRows, got %v", err)
	}
}
