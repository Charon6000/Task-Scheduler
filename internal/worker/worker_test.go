package worker

import (
	"context"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Charon6000/Task-Scheduler-API.git/internal/model"
)

// ---- test doubles -----------------------------------------------------------

// scriptedExecutor returns the given results one by one; the last one repeats.
type scriptedExecutor struct {
	mu      sync.Mutex
	calls   int
	results []Result
}

func (e *scriptedExecutor) Execute(ctx context.Context, job model.Job) Result {
	e.mu.Lock()
	defer e.mu.Unlock()

	i := e.calls
	e.calls++
	if len(e.results) == 0 {
		return Result{StatusCode: 200}
	}
	if i >= len(e.results) {
		i = len(e.results) - 1
	}
	return e.results[i]
}

func (e *scriptedExecutor) Calls() int {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.calls
}

type funcExecutor func(ctx context.Context, job model.Job) Result

func (f funcExecutor) Execute(ctx context.Context, job model.Job) Result { return f(ctx, job) }

type fakeStore struct {
	mu          sync.Mutex
	runs        []model.JobRun
	rescheduled map[string]time.Time
	completed   map[string]string
	saveErr     error
}

func newFakeStore() *fakeStore {
	return &fakeStore{rescheduled: map[string]time.Time{}, completed: map[string]string{}}
}

func (s *fakeStore) SaveRun(ctx context.Context, run *model.JobRun) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.saveErr != nil {
		return s.saveErr
	}
	s.runs = append(s.runs, *run)
	return nil
}

func (s *fakeStore) Reschedule(ctx context.Context, jobID string, next time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.rescheduled[jobID] = next
	return nil
}

func (s *fakeStore) Complete(ctx context.Context, jobID, status string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.completed[jobID] = status
	return nil
}

func (s *fakeStore) Runs() []model.JobRun {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]model.JobRun(nil), s.runs...)
}

// ---- helpers ----------------------------------------------------------------

var fixedNext = time.Date(2030, 1, 2, 3, 4, 0, 0, time.UTC)

func fixedNextRun(string, time.Time) (time.Time, error) { return fixedNext, nil }

func noBackoff(int) time.Duration { return 0 }

func cronJob(id string, retryLimit int) model.Job {
	return model.Job{ID: id, Name: "job-" + id, URL: "http://example.test", Method: "GET",
		Cron: "* * * * *", Status: "ACTIVE", RetryLimit: retryLimit, Timeout: 5}
}

func newTestPool(t *testing.T, exec Executor, store Store, workers int) *Pool {
	t.Helper()
	p, err := NewPool(Config{
		Workers:  workers,
		Executor: exec,
		Store:    store,
		NextRun:  fixedNextRun,
		Backoff:  noBackoff,
	})
	if err != nil {
		t.Fatalf("NewPool: %v", err)
	}
	return p
}

// waitFor fails the test if the pool does not stop within a few seconds.
func waitFor(t *testing.T, p *Pool) {
	t.Helper()
	done := make(chan struct{})
	go func() {
		p.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("pool did not stop in time")
	}
}

// runJobs queues the jobs, closes the channel (graceful shutdown) and waits.
func runJobs(t *testing.T, p *Pool, jobs ...model.Job) {
	t.Helper()
	ch := make(chan model.Job, len(jobs))
	for _, j := range jobs {
		ch <- j
	}
	close(ch)

	p.Start(context.Background(), ch)
	waitFor(t, p)
}

// ---- NewPool ----------------------------------------------------------------

func TestNewPoolValidatesConfig(t *testing.T) {
	good := Config{Executor: &scriptedExecutor{}, Store: newFakeStore(), NextRun: fixedNextRun}

	tests := map[string]func(c *Config){
		"missing executor": func(c *Config) { c.Executor = nil },
		"missing store":    func(c *Config) { c.Store = nil },
		"missing next run": func(c *Config) { c.NextRun = nil },
	}
	for name, mutate := range tests {
		t.Run(name, func(t *testing.T) {
			cfg := good
			mutate(&cfg)
			if _, err := NewPool(cfg); err == nil {
				t.Fatal("expected an error")
			}
		})
	}

	p, err := NewPool(good)
	if err != nil {
		t.Fatalf("valid config rejected: %v", err)
	}
	if p.cfg.Workers != DefaultWorkers {
		t.Errorf("Workers = %d, want the default %d", p.cfg.Workers, DefaultWorkers)
	}
	if p.cfg.Backoff == nil || p.cfg.Logger == nil {
		t.Error("defaults for Backoff and Logger were not filled in")
	}
}

// ---- processing -------------------------------------------------------------

func TestSuccessfulJobIsRecordedAndRescheduled(t *testing.T) {
	exec := &scriptedExecutor{results: []Result{{StatusCode: 200}}}
	store := newFakeStore()

	runJobs(t, newTestPool(t, exec, store, 1), cronJob("a", 3))

	runs := store.Runs()
	if len(runs) != 1 {
		t.Fatalf("expected 1 run, got %d", len(runs))
	}
	run := runs[0]
	if run.Job_id != "a" || run.Status != RunSuccess || run.Error != "" {
		t.Errorf("unexpected run: %+v", run)
	}
	if run.StartedAt.IsZero() || run.FinishedAt.Before(run.StartedAt) {
		t.Errorf("bad timestamps: started %v finished %v", run.StartedAt, run.FinishedAt)
	}
	if got := store.rescheduled["a"]; !got.Equal(fixedNext) {
		t.Errorf("next run = %v, want %v", got, fixedNext)
	}
	if len(store.completed) != 0 {
		t.Errorf("a recurring job must not be completed: %v", store.completed)
	}
	if exec.Calls() != 1 {
		t.Errorf("executor called %d times, want 1", exec.Calls())
	}
}

func TestTransientFailureIsRetriedUntilSuccess(t *testing.T) {
	exec := &scriptedExecutor{results: []Result{{StatusCode: 500}, {StatusCode: 503}, {StatusCode: 200}}}
	store := newFakeStore()

	var mu sync.Mutex
	var delays []int
	p, err := NewPool(Config{
		Workers: 1, Executor: exec, Store: store, NextRun: fixedNextRun,
		Backoff: func(retry int) time.Duration {
			mu.Lock()
			defer mu.Unlock()
			delays = append(delays, retry)
			return 0
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	runJobs(t, p, cronJob("a", 3))

	if exec.Calls() != 3 {
		t.Fatalf("executor called %d times, want 3", exec.Calls())
	}
	runs := store.Runs()
	if len(runs) != 1 || runs[0].Status != RunSuccess {
		t.Fatalf("expected one successful run, got %+v", runs)
	}
	if len(delays) != 2 || delays[0] != 0 || delays[1] != 1 {
		t.Errorf("backoff was asked for retries %v, want [0 1]", delays)
	}
}

func TestJobFailsAfterRetryLimit(t *testing.T) {
	exec := &scriptedExecutor{results: []Result{{StatusCode: 503}}}
	store := newFakeStore()

	runJobs(t, newTestPool(t, exec, store, 1), cronJob("a", 2))

	if exec.Calls() != 3 { // 1 attempt + 2 retries
		t.Fatalf("executor called %d times, want 3", exec.Calls())
	}
	runs := store.Runs()
	if len(runs) != 1 {
		t.Fatalf("expected 1 run, got %d", len(runs))
	}
	if runs[0].Status != RunFailed {
		t.Errorf("status = %q, want FAILED", runs[0].Status)
	}
	if !strings.Contains(runs[0].Error, "503") || !strings.Contains(runs[0].Error, "attempts: 3") {
		t.Errorf("error should mention the status and attempts, got %q", runs[0].Error)
	}
	// A failed run of a recurring job does not disable the job.
	if _, ok := store.rescheduled["a"]; !ok {
		t.Error("recurring job should still be rescheduled after a failed run")
	}
	if len(store.completed) != 0 {
		t.Errorf("recurring job must not be completed: %v", store.completed)
	}
}

func TestClientErrorIsNotRetried(t *testing.T) {
	exec := &scriptedExecutor{results: []Result{{StatusCode: 404}}}
	store := newFakeStore()

	runJobs(t, newTestPool(t, exec, store, 1), cronJob("a", 5))

	if exec.Calls() != 1 {
		t.Errorf("a 404 must not be retried, executor called %d times", exec.Calls())
	}
	if runs := store.Runs(); len(runs) != 1 || runs[0].Status != RunFailed {
		t.Errorf("unexpected runs: %+v", runs)
	}
}

func TestPermanentErrorIsNotRetried(t *testing.T) {
	exec := &scriptedExecutor{results: []Result{{Err: errors.Join(ErrPermanent, errors.New("bad url"))}}}
	store := newFakeStore()

	runJobs(t, newTestPool(t, exec, store, 1), cronJob("a", 5))

	if exec.Calls() != 1 {
		t.Errorf("a permanent error must not be retried, executor called %d times", exec.Calls())
	}
}

func TestRetryLimitZeroMeansSingleAttempt(t *testing.T) {
	exec := &scriptedExecutor{results: []Result{{StatusCode: 500}}}
	store := newFakeStore()

	runJobs(t, newTestPool(t, exec, store, 1), cronJob("a", 0))

	if exec.Calls() != 1 {
		t.Errorf("executor called %d times, want 1", exec.Calls())
	}
}

func TestNegativeRetryLimitMeansSingleAttempt(t *testing.T) {
	exec := &scriptedExecutor{results: []Result{{StatusCode: 500}}}

	runJobs(t, newTestPool(t, exec, newFakeStore(), 1), cronJob("a", -4))

	if exec.Calls() != 1 {
		t.Errorf("executor called %d times, want 1", exec.Calls())
	}
}

func TestOneOffJobIsCompleted(t *testing.T) {
	oneOff := cronJob("a", 0)
	oneOff.Cron = ""

	t.Run("success", func(t *testing.T) {
		store := newFakeStore()
		runJobs(t, newTestPool(t, &scriptedExecutor{}, store, 1), oneOff)

		if got := store.completed["a"]; got != JobCompleted {
			t.Errorf("job status = %q, want %q", got, JobCompleted)
		}
		if len(store.rescheduled) != 0 {
			t.Errorf("a one-off job must not be rescheduled: %v", store.rescheduled)
		}
	})

	t.Run("failure", func(t *testing.T) {
		store := newFakeStore()
		exec := &scriptedExecutor{results: []Result{{StatusCode: 500}}}
		runJobs(t, newTestPool(t, exec, store, 1), oneOff)

		if got := store.completed["a"]; got != JobFailed {
			t.Errorf("job status = %q, want %q", got, JobFailed)
		}
	})
}

func TestInvalidCronMarksJobFailed(t *testing.T) {
	store := newFakeStore()
	p, err := NewPool(Config{
		Workers: 1, Executor: &scriptedExecutor{}, Store: store, Backoff: noBackoff,
		NextRun: func(string, time.Time) (time.Time, error) { return time.Time{}, errors.New("bad cron") },
	})
	if err != nil {
		t.Fatal(err)
	}

	runJobs(t, p, cronJob("a", 0))

	if got := store.completed["a"]; got != JobFailed {
		t.Errorf("job status = %q, want %q", got, JobFailed)
	}
	if len(store.rescheduled) != 0 {
		t.Errorf("job with invalid cron must not be rescheduled: %v", store.rescheduled)
	}
	if len(store.Runs()) != 1 {
		t.Error("the run itself should still be recorded")
	}
}

func TestStoreFailureDoesNotStopTheWorker(t *testing.T) {
	store := newFakeStore()
	store.saveErr = errors.New("database is down")

	runJobs(t, newTestPool(t, &scriptedExecutor{}, store, 1), cronJob("a", 0), cronJob("b", 0))

	// Saving failed for both, but both jobs were still moved forward.
	if len(store.rescheduled) != 2 {
		t.Errorf("both jobs should be rescheduled, got %v", store.rescheduled)
	}
}

func TestWorkerSurvivesPanic(t *testing.T) {
	var calls atomic.Int32
	exec := funcExecutor(func(ctx context.Context, job model.Job) Result {
		if calls.Add(1) == 1 {
			panic("boom")
		}
		return Result{StatusCode: 200}
	})
	store := newFakeStore()

	// One worker: the second job is only processed if the worker survived.
	runJobs(t, newTestPool(t, exec, store, 1), cronJob("a", 0), cronJob("b", 0))

	runs := store.Runs()
	if len(runs) != 1 || runs[0].Job_id != "b" {
		t.Errorf("expected only job b to be recorded, got %+v", runs)
	}
}

// ---- concurrency and shutdown -----------------------------------------------

func TestJobsRunInParallel(t *testing.T) {
	const workers = 4

	var started atomic.Int32
	allStarted := make(chan struct{})
	var timedOut atomic.Bool

	exec := funcExecutor(func(ctx context.Context, job model.Job) Result {
		if started.Add(1) == workers {
			close(allStarted)
		}
		select {
		case <-allStarted:
		case <-time.After(3 * time.Second):
			timedOut.Store(true)
		}
		return Result{StatusCode: 200}
	})
	store := newFakeStore()

	jobs := make([]model.Job, workers)
	for i := range jobs {
		jobs[i] = cronJob(string(rune('a'+i)), 0)
	}
	runJobs(t, newTestPool(t, exec, store, workers), jobs...)

	if timedOut.Load() {
		t.Fatal("jobs did not run concurrently: they never overlapped")
	}
	if len(store.Runs()) != workers {
		t.Errorf("expected %d runs, got %d", workers, len(store.Runs()))
	}
}

func TestGracefulShutdownDrainsQueue(t *testing.T) {
	store := newFakeStore()
	jobs := make([]model.Job, 25)
	for i := range jobs {
		jobs[i] = cronJob(string(rune('A'+i)), 0)
	}

	runJobs(t, newTestPool(t, &scriptedExecutor{}, store, 3), jobs...)

	if got := len(store.Runs()); got != len(jobs) {
		t.Errorf("every queued job must be processed before Wait returns: got %d of %d", got, len(jobs))
	}
}

func TestCancellingContextAbortsRunningJob(t *testing.T) {
	started := make(chan struct{})
	exec := funcExecutor(func(ctx context.Context, job model.Job) Result {
		close(started)
		<-ctx.Done()
		return Result{Err: ctx.Err()}
	})
	store := newFakeStore()
	p := newTestPool(t, exec, store, 1)

	ctx, cancel := context.WithCancel(context.Background())
	jobs := make(chan model.Job, 1) // never closed: only cancellation stops the pool
	jobs <- cronJob("a", 3)
	p.Start(ctx, jobs)

	<-started
	cancel()
	waitFor(t, p)

	if runs := store.Runs(); len(runs) != 0 {
		t.Errorf("an interrupted job must not be recorded as finished: %+v", runs)
	}
	if len(store.rescheduled) != 0 || len(store.completed) != 0 {
		t.Error("an interrupted job must keep its lease, not be rescheduled")
	}
}

func TestCancellingContextInterruptsBackoff(t *testing.T) {
	attempted := make(chan struct{})
	var once sync.Once
	exec := funcExecutor(func(ctx context.Context, job model.Job) Result {
		once.Do(func() { close(attempted) })
		return Result{StatusCode: 500}
	})
	store := newFakeStore()
	p, err := NewPool(Config{
		Workers: 1, Executor: exec, Store: store, NextRun: fixedNextRun,
		Backoff: func(int) time.Duration { return time.Hour },
	})
	if err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	jobs := make(chan model.Job, 1)
	jobs <- cronJob("a", 5)
	p.Start(ctx, jobs)

	<-attempted
	cancel()
	waitFor(t, p) // would hang for an hour if the backoff ignored the context

	if len(store.Runs()) != 0 {
		t.Errorf("an interrupted job must not be recorded: %+v", store.Runs())
	}
}

func TestQueuedJobsAreSkippedAfterHardStop(t *testing.T) {
	var calls atomic.Int32
	exec := funcExecutor(func(ctx context.Context, job model.Job) Result {
		calls.Add(1)
		return Result{StatusCode: 200}
	})
	store := newFakeStore()
	p := newTestPool(t, exec, store, 2)

	ctx, cancel := context.WithCancel(context.Background())
	cancel() // already cancelled before the workers start

	jobs := make(chan model.Job, 3)
	for _, id := range []string{"a", "b", "c"} {
		jobs <- cronJob(id, 0)
	}
	p.Start(ctx, jobs)
	waitFor(t, p)

	if calls.Load() != 0 {
		t.Errorf("no job should start after a hard stop, %d did", calls.Load())
	}
}
