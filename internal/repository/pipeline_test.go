package repository

import (
	"context"
	"database/sql"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Charon6000/Task-Scheduler-API.git/internal/model"
	"github.com/Charon6000/Task-Scheduler-API.git/internal/scheduler"
	"github.com/Charon6000/Task-Scheduler-API.git/internal/worker"
)

// These tests wire the real scheduler, worker pool, HTTP executor and Store
// together, with a local httptest server playing the role of the external
// service a job calls.

// runPipeline starts the scheduler and the worker pool, waits until jobID has
// wantRuns recorded runs and then shuts both down the way main does: the
// scheduler stops and closes the channel, the pool drains it.
func runPipeline(t *testing.T, db *sql.DB, jobID string, wantRuns int) {
	t.Helper()

	store := NewStore(db)
	jobs := make(chan model.Job, 10)

	pool, err := worker.NewPool(worker.Config{
		Workers:  2,
		Executor: worker.NewHTTPExecutor(),
		Store:    store,
		NextRun:  scheduler.CalcNextRun,
		Backoff:  func(int) time.Duration { return 10 * time.Millisecond },
		Logger:   discardLogger(),
	})
	if err != nil {
		t.Fatalf("worker.NewPool: %v", err)
	}
	pool.Start(context.Background(), jobs)

	ctx, cancel := context.WithCancel(context.Background())
	schedulerDone := make(chan struct{})
	go func() {
		defer close(schedulerDone)
		scheduler.Run(ctx, store, jobs, scheduler.Config{
			Interval: 20 * time.Millisecond,
			Logger:   discardLogger(),
		})
	}()

	deadline := time.Now().Add(15 * time.Second)
	for len(runsOf(t, db, jobID)) < wantRuns && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}

	cancel()
	<-schedulerDone
	pool.Wait()

	if got := len(runsOf(t, db, jobID)); got < wantRuns {
		t.Fatalf("expected %d recorded runs, got %d", wantRuns, got)
	}
}

func countingServer(status int) (*httptest.Server, *atomic.Int32) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.WriteHeader(status)
	}))
	return srv, &hits
}

// yearlyCron fires on January 1st only, so a recurring job does not become due
// a second time while a test is running.
const yearlyCron = "0 0 1 1 *"

func TestPipelineExecutesDueJobAndSchedulesNextRun(t *testing.T) {
	db := testDB(t)
	srv, hits := countingServer(http.StatusOK)
	defer srv.Close()

	job := dueJob("end to end", 0)
	job.URL = srv.URL
	job.Cron = yearlyCron
	job.RetryLimit = 0
	job = mustCreate(t, db, job)

	runPipeline(t, db, job.ID, 1)

	if got := hits.Load(); got != 1 {
		t.Errorf("the external service was called %d times, want 1", got)
	}

	runs := runsOf(t, db, job.ID)
	if len(runs) != 1 {
		t.Fatalf("expected 1 run, got %d", len(runs))
	}
	if runs[0].Status != "SUCCESS" || runs[0].Error != "" {
		t.Errorf("unexpected run: %+v", runs[0])
	}
	if runs[0].FinishedAt.Before(runs[0].StartedAt) || runs[0].DurationMS < 0 {
		t.Errorf("inconsistent timing: %+v", runs[0])
	}

	after := mustFetch(t, db, job.ID)
	if after.Status != "ACTIVE" {
		t.Errorf("a recurring job stays ACTIVE, got %q", after.Status)
	}
	want, err := scheduler.CalcNextRun(job.Cron, time.Now())
	if err != nil {
		t.Fatalf("CalcNextRun: %v", err)
	}
	if !after.NextRun.Equal(want.UTC()) {
		t.Errorf("next run = %v, want the next January 1st: %v", after.NextRun, want.UTC())
	}
}

func TestPipelineRetriesServerErrorsAndRecordsFailure(t *testing.T) {
	db := testDB(t)
	srv, hits := countingServer(http.StatusInternalServerError)
	defer srv.Close()

	job := dueJob("always failing", 0)
	job.URL = srv.URL
	job.Cron = yearlyCron
	job.RetryLimit = 2
	job = mustCreate(t, db, job)

	runPipeline(t, db, job.ID, 1)

	if got := hits.Load(); got != 3 {
		t.Errorf("the service was called %d times, want 3 (1 attempt + 2 retries)", got)
	}

	runs := runsOf(t, db, job.ID)
	if len(runs) != 1 {
		t.Fatalf("all attempts belong to one run, got %d runs", len(runs))
	}
	if runs[0].Status != "FAILED" {
		t.Errorf("status = %q, want FAILED", runs[0].Status)
	}
	if !strings.Contains(runs[0].Error, "500") || !strings.Contains(runs[0].Error, "attempts: 3") {
		t.Errorf("error should mention the status code and attempts, got %q", runs[0].Error)
	}

	// A failed run does not switch a recurring job off.
	if got := mustFetch(t, db, job.ID).Status; got != "ACTIVE" {
		t.Errorf("job status = %q, want ACTIVE", got)
	}
}

func TestPipelineDoesNotRetryClientErrors(t *testing.T) {
	db := testDB(t)
	srv, hits := countingServer(http.StatusNotFound)
	defer srv.Close()

	job := dueJob("missing endpoint", 0)
	job.URL = srv.URL
	job.Cron = yearlyCron
	job.RetryLimit = 5
	job = mustCreate(t, db, job)

	runPipeline(t, db, job.ID, 1)

	if got := hits.Load(); got != 1 {
		t.Errorf("a 404 must not be retried, the service was called %d times", got)
	}
	if runs := runsOf(t, db, job.ID); len(runs) != 1 || runs[0].Status != "FAILED" {
		t.Errorf("unexpected runs: %+v", runs)
	}
}

func TestPipelineCompletesOneOffJob(t *testing.T) {
	db := testDB(t)
	srv, hits := countingServer(http.StatusOK)
	defer srv.Close()

	job := dueJob("one-off", 0)
	job.URL = srv.URL
	job.Cron = "" // no schedule: run once
	job = mustCreate(t, db, job)

	runPipeline(t, db, job.ID, 1)

	if got := mustFetch(t, db, job.ID).Status; got != "COMPLETED" {
		t.Errorf("status = %q, want COMPLETED", got)
	}
	if got := hits.Load(); got != 1 {
		t.Errorf("the service was called %d times, want 1", got)
	}
}

func TestPipelineMarksJobWithInvalidCronAsFailed(t *testing.T) {
	db := testDB(t)
	srv, _ := countingServer(http.StatusOK)
	defer srv.Close()

	job := dueJob("broken schedule", 0)
	job.URL = srv.URL
	job.Cron = "this is not cron"
	job = mustCreate(t, db, job)

	runPipeline(t, db, job.ID, 1)

	if got := mustFetch(t, db, job.ID).Status; got != "FAILED" {
		t.Errorf("status = %q, want FAILED so the job is not claimed again", got)
	}
}

func TestPipelineIgnoresJobsThatAreNotDue(t *testing.T) {
	db := testDB(t)
	srv, hits := countingServer(http.StatusOK)
	defer srv.Close()

	job := sampleJob("later")
	job.URL = srv.URL
	job = mustCreate(t, db, job)

	store := NewStore(db)
	jobs := make(chan model.Job, 10)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		scheduler.Run(ctx, store, jobs, scheduler.Config{Interval: 20 * time.Millisecond, Logger: discardLogger()})
	}()

	time.Sleep(200 * time.Millisecond)
	cancel()
	<-done

	if len(jobs) != 0 || hits.Load() != 0 || len(runsOf(t, db, job.ID)) != 0 {
		t.Errorf("a job that is not due must be left alone (queued %d, hits %d)", len(jobs), hits.Load())
	}
}
