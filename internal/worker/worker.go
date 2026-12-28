// Package worker runs jobs: it performs the HTTP request, retries transient
// failures with exponential backoff and records the outcome.
//
// The package depends only on small interfaces (Executor, Store) and on the
// standard library, so it can be tested without a network or a database.
package worker

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/Charon6000/Task-Scheduler-API.git/internal/model"
)

// Statuses written by the pool.
const (
	RunSuccess   = "SUCCESS"
	RunFailed    = "FAILED"
	JobCompleted = "COMPLETED" // a one-off job (no cron) that finished successfully
	JobFailed    = "FAILED"    // a one-off job that failed, or a job with an invalid cron
)

const (
	// DefaultWorkers is the pool size used when Config.Workers is not positive.
	DefaultWorkers = 5

	// persistTimeout bounds the time spent writing a result to the store.
	persistTimeout = 10 * time.Second
)

// Store is the persistence the pool needs. It is implemented by
// repository.Store.
type Store interface {
	// SaveRun records one execution of a job.
	SaveRun(ctx context.Context, run *model.JobRun) error
	// Reschedule sets the next execution time of a recurring job.
	Reschedule(ctx context.Context, jobID string, next time.Time) error
	// Complete sets the final status of a job that will not run again.
	Complete(ctx context.Context, jobID, status string) error
}

// NextRunFunc returns the first execution time after from for a cron
// expression. scheduler.CalcNextRun has this shape.
type NextRunFunc func(cronExpr string, from time.Time) (time.Time, error)

// Config configures a Pool.
type Config struct {
	Workers  int
	Executor Executor
	Store    Store
	NextRun  NextRunFunc
	// Backoff returns the delay before the given (zero based) retry.
	// DefaultBackoff is used when nil.
	Backoff func(retry int) time.Duration
	Logger  *slog.Logger
}

// Pool is a fixed set of goroutines consuming jobs from a channel.
type Pool struct {
	cfg Config
	wg  sync.WaitGroup
}

// NewPool validates cfg and fills in defaults.
func NewPool(cfg Config) (*Pool, error) {
	if cfg.Executor == nil {
		return nil, errors.New("worker: Executor is required")
	}
	if cfg.Store == nil {
		return nil, errors.New("worker: Store is required")
	}
	if cfg.NextRun == nil {
		return nil, errors.New("worker: NextRun is required")
	}
	if cfg.Workers <= 0 {
		cfg.Workers = DefaultWorkers
	}
	if cfg.Backoff == nil {
		cfg.Backoff = DefaultBackoff
	}
	if cfg.Logger == nil {
		cfg.Logger = slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	return &Pool{cfg: cfg}, nil
}

// Start launches the workers. They exit when jobs is closed and drained, which
// is how a graceful shutdown works: the producer closes the channel and the
// caller uses Wait.
//
// Cancelling ctx is a hard stop: in-flight requests are aborted and the jobs
// still queued are skipped. Such jobs are not lost, because the scheduler
// leases a job when it claims it, so it becomes due again once the lease
// expires.
func (p *Pool) Start(ctx context.Context, jobs <-chan model.Job) {
	for i := 0; i < p.cfg.Workers; i++ {
		p.wg.Add(1)
		go p.work(ctx, jobs)
	}
}

// Wait blocks until every worker has exited.
func (p *Pool) Wait() {
	p.wg.Wait()
}

func (p *Pool) work(ctx context.Context, jobs <-chan model.Job) {
	defer p.wg.Done()

	for {
		select {
		case <-ctx.Done():
			return
		case job, ok := <-jobs:
			if !ok {
				return
			}
			// select picks randomly when both cases are ready.
			if ctx.Err() != nil {
				p.cfg.Logger.Warn("pool is stopping, job skipped", slog.String("job_id", job.ID))
				return
			}
			p.process(ctx, job)
		}
	}
}

// process executes one job, with retries, and stores the outcome.
func (p *Pool) process(ctx context.Context, job model.Job) {
	logger := p.cfg.Logger.With(slog.String("job_id", job.ID), slog.String("job_name", job.Name))

	// A panic in one job must not take the whole worker down.
	defer func() {
		if r := recover(); r != nil {
			logger.Error("panic while processing job", slog.Any("panic", r))
		}
	}()

	startedAt := time.Now()
	res, attempts := p.runWithRetries(ctx, job, logger)
	finishedAt := time.Now()

	if errors.Is(res.Err, context.Canceled) {
		logger.Warn("job interrupted by shutdown, it will run again after its lease expires")
		return
	}

	// Write the result even if ctx was cancelled a moment ago.
	persistCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), persistTimeout)
	defer cancel()

	run := model.JobRun{
		Job_id:     job.ID,
		Status:     RunSuccess,
		StartedAt:  startedAt.UTC(),
		FinishedAt: finishedAt.UTC(),
		DurationMS: int(finishedAt.Sub(startedAt).Milliseconds()),
	}
	if !res.Success() {
		run.Status = RunFailed
		run.Error = fmt.Sprintf("%s (attempts: %d)", res.Message(), attempts)
	}

	if err := p.cfg.Store.SaveRun(persistCtx, &run); err != nil {
		logger.Error("failed to save job run", slog.Any("error", err))
	}
	p.reschedule(persistCtx, job, res.Success(), logger)

	logger.Info("job finished",
		slog.String("status", run.Status),
		slog.Int("attempts", attempts),
		slog.Int("status_code", res.StatusCode),
		slog.Int("duration_ms", run.DurationMS),
	)
}

// runWithRetries performs the job up to RetryLimit+1 times. It returns the
// last result and the number of attempts made.
func (p *Pool) runWithRetries(ctx context.Context, job model.Job, logger *slog.Logger) (Result, int) {
	maxAttempts := job.RetryLimit + 1
	if maxAttempts < 1 {
		maxAttempts = 1
	}

	for attempt := 1; ; attempt++ {
		res := p.cfg.Executor.Execute(ctx, job)
		if res.Success() || attempt >= maxAttempts || !Retryable(res) {
			return res, attempt
		}

		delay := p.cfg.Backoff(attempt - 1)
		logger.Warn("attempt failed, will retry",
			slog.Int("attempt", attempt),
			slog.Int("status_code", res.StatusCode),
			slog.String("error", res.Message()),
			slog.Duration("retry_in", delay),
		)
		if !sleep(ctx, delay) {
			return Result{Err: ctx.Err(), Duration: res.Duration}, attempt
		}
	}
}

// reschedule decides what happens to the job after an execution.
func (p *Pool) reschedule(ctx context.Context, job model.Job, success bool, logger *slog.Logger) {
	if strings.TrimSpace(job.Cron) == "" {
		status := JobCompleted
		if !success {
			status = JobFailed
		}
		if err := p.cfg.Store.Complete(ctx, job.ID, status); err != nil {
			logger.Error("failed to update job status", slog.Any("error", err))
		}
		return
	}

	// Compute from now, not from the old next_run, so a job that was overdue
	// does not fire repeatedly to catch up.
	next, err := p.cfg.NextRun(job.Cron, time.Now())
	if err != nil {
		logger.Error("invalid cron expression, marking job as failed",
			slog.String("cron", job.Cron), slog.Any("error", err))
		if err := p.cfg.Store.Complete(ctx, job.ID, JobFailed); err != nil {
			logger.Error("failed to update job status", slog.Any("error", err))
		}
		return
	}

	if err := p.cfg.Store.Reschedule(ctx, job.ID, next.UTC()); err != nil {
		logger.Error("failed to schedule next run", slog.Any("error", err))
	}
}
