package repository

import (
	"context"
	"database/sql"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/Charon6000/Task-Scheduler-API.git/internal/model"
)

func TestClaimDueJobsReturnsOnlyDueActiveJobs(t *testing.T) {
	db := testDB(t)
	store := NewStore(db)

	due := mustCreate(t, db, dueJob("due and active", 0))
	mustCreate(t, db, sampleJob("not due yet"))

	paused := dueJob("due but paused", 0)
	paused.Status = "PAUSED"
	mustCreate(t, db, paused)

	finished := dueJob("due but completed", 0)
	finished.Status = "COMPLETED"
	mustCreate(t, db, finished)

	jobs, err := store.ClaimDueJobs(context.Background(), 10)
	if err != nil {
		t.Fatalf("ClaimDueJobs() error: %v", err)
	}

	if len(jobs) != 1 {
		t.Fatalf("expected exactly the due active job, got %d jobs: %+v", len(jobs), jobs)
	}
	got := jobs[0]
	if got.ID != due.ID || got.Name != due.Name || got.URL != due.URL ||
		got.Method != due.Method || got.Cron != due.Cron || got.Status != "ACTIVE" ||
		got.RetryLimit != due.RetryLimit || got.Timeout != due.Timeout {
		t.Errorf("claimed job differs from the stored one: %+v vs %+v", got, due)
	}
}

func TestClaimedJobIsNotClaimedTwice(t *testing.T) {
	db := testDB(t)
	store := NewStore(db)
	mustCreate(t, db, dueJob("only once", 0))

	first, err := store.ClaimDueJobs(context.Background(), 10)
	if err != nil || len(first) != 1 {
		t.Fatalf("first claim: %d jobs, error %v", len(first), err)
	}

	second, err := store.ClaimDueJobs(context.Background(), 10)
	if err != nil {
		t.Fatalf("second claim error: %v", err)
	}
	if len(second) != 0 {
		t.Fatalf("a leased job must not be claimed again, got %+v", second)
	}
}

func TestClaimDueJobsLeasesJobLongEnoughForAllAttempts(t *testing.T) {
	db := testDB(t)
	store := NewStore(db)

	job := dueJob("lease", 0)
	job.Timeout = 10
	job.RetryLimit = 2 // 3 attempts: (10+30)*3 + 60 = 180 seconds
	job = mustCreate(t, db, job)

	jobs, err := store.ClaimDueJobs(context.Background(), 1)
	if err != nil || len(jobs) != 1 {
		t.Fatalf("claim: %d jobs, error %v", len(jobs), err)
	}

	now := time.Now().UTC()
	lease := mustFetch(t, db, job.ID).NextRun.Sub(now)
	if lease < 150*time.Second || lease > 210*time.Second {
		t.Errorf("lease is %v, expected about 180s", lease)
	}
	if !jobs[0].NextRun.Equal(mustFetch(t, db, job.ID).NextRun) {
		t.Error("the returned job should carry the lease deadline as NextRun")
	}
}

func TestExpiredLeaseMakesJobDueAgain(t *testing.T) {
	db := testDB(t)
	store := NewStore(db)
	job := mustCreate(t, db, dueJob("crash recovery", 0))

	if jobs, err := store.ClaimDueJobs(context.Background(), 1); err != nil || len(jobs) != 1 {
		t.Fatalf("claim: %d jobs, error %v", len(jobs), err)
	}

	// Simulate a worker that died: the lease runs out.
	claimed := mustFetch(t, db, job.ID)
	claimed.NextRun = time.Now().UTC().Add(-time.Hour)
	if err := UpdateJob(db, &claimed); err != nil {
		t.Fatalf("UpdateJob() error: %v", err)
	}

	jobs, err := store.ClaimDueJobs(context.Background(), 1)
	if err != nil || len(jobs) != 1 {
		t.Fatalf("a job whose lease expired must be claimable again: %d jobs, error %v", len(jobs), err)
	}
}

func TestClaimDueJobsRespectsLimitAndOrder(t *testing.T) {
	db := testDB(t)
	store := NewStore(db)

	// "oldest" is the most overdue one, although it is created last.
	mustCreate(t, db, dueJob("newest", 3*time.Minute))
	mustCreate(t, db, dueJob("middle", 2*time.Minute))
	mustCreate(t, db, dueJob("older", time.Minute))
	mustCreate(t, db, dueJob("oldest", 0))

	first, err := store.ClaimDueJobs(context.Background(), 2)
	if err != nil {
		t.Fatalf("ClaimDueJobs() error: %v", err)
	}
	if len(first) != 2 || first[0].Name != "oldest" || first[1].Name != "older" {
		t.Fatalf("expected the two most overdue jobs first, got %+v", names(first))
	}

	rest, err := store.ClaimDueJobs(context.Background(), 10)
	if err != nil {
		t.Fatalf("ClaimDueJobs() error: %v", err)
	}
	if len(rest) != 2 {
		t.Fatalf("expected the remaining 2 jobs, got %+v", names(rest))
	}

	none, err := store.ClaimDueJobs(context.Background(), 10)
	if err != nil || len(none) != 0 {
		t.Fatalf("nothing should be left: %d jobs, error %v", len(none), err)
	}
}

func TestClaimDueJobsWithNonPositiveLimit(t *testing.T) {
	db := testDB(t)
	store := NewStore(db)
	mustCreate(t, db, dueJob("untouched", 0))

	for _, limit := range []int{0, -1} {
		jobs, err := store.ClaimDueJobs(context.Background(), limit)
		if err != nil || len(jobs) != 0 {
			t.Fatalf("limit %d: %d jobs, error %v", limit, len(jobs), err)
		}
	}

	if jobs, _ := store.ClaimDueJobs(context.Background(), 1); len(jobs) != 1 {
		t.Error("the job must still be claimable after the empty claims")
	}
}

// Several schedulers (or overlapping polls) must never receive the same job.
func TestConcurrentClaimersNeverGetTheSameJob(t *testing.T) {
	db := testDB(t)
	store := NewStore(db)

	const total = 24
	for i := 0; i < total; i++ {
		mustCreate(t, db, dueJob(fmt.Sprintf("job-%02d", i), time.Duration(i)*time.Second))
	}

	var (
		mu   sync.Mutex
		seen = map[string]int{}
		wg   sync.WaitGroup
	)
	for c := 0; c < 4; c++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				jobs, err := store.ClaimDueJobs(context.Background(), 3)
				if err != nil {
					t.Errorf("ClaimDueJobs() error: %v", err)
					return
				}
				if len(jobs) == 0 {
					return
				}
				mu.Lock()
				for _, job := range jobs {
					seen[job.ID]++
				}
				mu.Unlock()
			}
		}()
	}
	wg.Wait()

	if len(seen) != total {
		t.Errorf("claimed %d distinct jobs, want %d", len(seen), total)
	}
	for id, n := range seen {
		if n != 1 {
			t.Errorf("job %s was claimed %d times", id, n)
		}
	}
}

func TestClaimDueJobsStopsOnCancelledContext(t *testing.T) {
	db := testDB(t)
	store := NewStore(db)
	mustCreate(t, db, dueJob("never claimed", 0))

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	if _, err := store.ClaimDueJobs(ctx, 1); err == nil {
		t.Fatal("expected an error for a cancelled context")
	}
}

func TestSaveRun(t *testing.T) {
	db := testDB(t)
	store := NewStore(db)
	job := mustCreate(t, db, sampleJob("job to run"))

	started := time.Date(2027, time.January, 3, 18, 0, 0, 0, time.UTC)
	run := model.JobRun{
		Job_id:     job.ID,
		Status:     "FAILED",
		Error:      "unexpected status code 503 (attempts: 4)",
		StartedAt:  started,
		FinishedAt: started.Add(1500 * time.Millisecond),
		DurationMS: 1500,
	}
	if err := store.SaveRun(context.Background(), &run); err != nil {
		t.Fatalf("SaveRun() error: %v", err)
	}
	if run.ID == "" {
		t.Fatal("SaveRun() did not fill in the run ID")
	}

	runs := runsOf(t, db, job.ID)
	if len(runs) != 1 {
		t.Fatalf("expected 1 run, got %d", len(runs))
	}
	got := runs[0]
	if got.ID != run.ID || got.Status != run.Status || got.Error != run.Error || got.DurationMS != 1500 {
		t.Errorf("stored run differs: %+v vs %+v", got, run)
	}
	if !got.StartedAt.Equal(started) || !got.FinishedAt.Equal(run.FinishedAt) {
		t.Errorf("timestamps differ: %v - %v", got.StartedAt, got.FinishedAt)
	}
}

func TestSaveRunConvertsTimesToUTC(t *testing.T) {
	db := testDB(t)
	store := NewStore(db)
	job := mustCreate(t, db, sampleJob("time zones"))

	warsaw := time.FixedZone("UTC+1", 3600)
	started := time.Date(2027, time.January, 3, 19, 0, 0, 0, warsaw) // 18:00 UTC
	run := model.JobRun{Job_id: job.ID, Status: "SUCCESS", StartedAt: started, FinishedAt: started.Add(time.Second)}

	if err := store.SaveRun(context.Background(), &run); err != nil {
		t.Fatalf("SaveRun() error: %v", err)
	}

	got := runsOf(t, db, job.ID)[0]
	if want := time.Date(2027, time.January, 3, 18, 0, 0, 0, time.UTC); !got.StartedAt.Equal(want) {
		t.Errorf("started_at = %v, want %v (stored as UTC)", got.StartedAt, want)
	}
}

func TestSaveRunRequiresExistingJob(t *testing.T) {
	db := testDB(t)
	store := NewStore(db)

	now := time.Now().UTC()
	run := model.JobRun{Job_id: missingID, Status: "SUCCESS", StartedAt: now, FinishedAt: now}

	if err := store.SaveRun(context.Background(), &run); err == nil {
		t.Fatal("expected a foreign key error")
	}
}

func TestReschedule(t *testing.T) {
	db := testDB(t)
	store := NewStore(db)
	job := mustCreate(t, db, sampleJob("reschedule me"))

	// A zone other than UTC proves the value is converted before it is stored.
	next := time.Date(2027, time.June, 1, 14, 30, 0, 0, time.FixedZone("UTC+2", 2*3600))
	if err := store.Reschedule(context.Background(), job.ID, next); err != nil {
		t.Fatalf("Reschedule() error: %v", err)
	}

	got := mustFetch(t, db, job.ID)
	if want := time.Date(2027, time.June, 1, 12, 30, 0, 0, time.UTC); !got.NextRun.Equal(want) {
		t.Errorf("next run = %v, want %v", got.NextRun, want)
	}
	if got.Status != "ACTIVE" {
		t.Errorf("rescheduling must not change the status, got %q", got.Status)
	}
}

func TestRescheduleMissingJob(t *testing.T) {
	db := testDB(t)

	err := NewStore(db).Reschedule(context.Background(), missingID, time.Now())
	if err != sql.ErrNoRows {
		t.Fatalf("expected sql.ErrNoRows, got %v", err)
	}
}

func TestComplete(t *testing.T) {
	db := testDB(t)
	store := NewStore(db)
	job := mustCreate(t, db, dueJob("one-off", 0))

	if err := store.Complete(context.Background(), job.ID, "COMPLETED"); err != nil {
		t.Fatalf("Complete() error: %v", err)
	}

	if got := mustFetch(t, db, job.ID).Status; got != "COMPLETED" {
		t.Errorf("status = %q, want COMPLETED", got)
	}

	// A completed job must never be picked up again, even though it is overdue.
	jobs, err := store.ClaimDueJobs(context.Background(), 10)
	if err != nil || len(jobs) != 0 {
		t.Fatalf("completed job was claimed: %d jobs, error %v", len(jobs), err)
	}
}

func TestCompleteMissingJob(t *testing.T) {
	db := testDB(t)

	err := NewStore(db).Complete(context.Background(), missingID, "COMPLETED")
	if err != sql.ErrNoRows {
		t.Fatalf("expected sql.ErrNoRows, got %v", err)
	}
}

func names(jobs []model.Job) []string {
	out := make([]string, len(jobs))
	for i, job := range jobs {
		out[i] = job.Name
	}
	return out
}
