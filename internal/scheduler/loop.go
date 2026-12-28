package scheduler

import (
	"context"
	"io"
	"log/slog"
	"time"

	"github.com/Charon6000/Task-Scheduler-API.git/internal/model"
)

const (
	defaultInterval  = time.Second
	defaultBatchSize = 50
)

// Claimer hands out jobs that are due. Claiming must be atomic: a job returned
// once is not returned again until its lease expires. It is implemented by
// repository.Store.
type Claimer interface {
	ClaimDueJobs(ctx context.Context, limit int) ([]model.Job, error)
}

// Config configures Run.
type Config struct {
	// Interval is the pause between two polls. Defaults to one second.
	Interval time.Duration
	// BatchSize is the maximum number of jobs claimed in one poll. Defaults to 50.
	BatchSize int
	Logger    *slog.Logger
}

// Run polls claimer for due jobs and sends them to out until ctx is cancelled.
// It is meant to run in its own coroutine.
//
// Run is the only sender on out and closes it when it returns. That is the
// signal for the worker pool to finish what is queued and stop.
//
// It never claims more jobs than the channel has free room for, so sending does
// not block and a slow pool cannot make claimed jobs pile up unprocessed.
func Run(ctx context.Context, claimer Claimer, out chan<- model.Job, cfg Config) {
	defer close(out)

	if cfg.Interval <= 0 {
		cfg.Interval = defaultInterval
	}
	if cfg.BatchSize <= 0 {
		cfg.BatchSize = defaultBatchSize
	}
	logger := cfg.Logger
	if logger == nil {
		logger = slog.New(slog.NewTextHandler(io.Discard, nil))
	}

	poll := func() {
		limit := cfg.BatchSize
		if capacity := cap(out); capacity > 0 {
			free := capacity - len(out)
			if free <= 0 {
				return
			}
			if free < limit {
				limit = free
			}
		}

		jobs, err := claimer.ClaimDueJobs(ctx, limit)
		if err != nil {
			if ctx.Err() == nil {
				logger.Error("failed to claim due jobs", slog.Any("error", err))
			}
			return
		}

		for _, job := range jobs {
			select {
			case out <- job:
			case <-ctx.Done():
				// The job stays leased in the database and becomes due
				// again once the lease expires.
				return
			}
		}
		if len(jobs) > 0 {
			logger.Debug("queued due jobs", slog.Int("count", len(jobs)))
		}
	}

	ticker := time.NewTicker(cfg.Interval)
	defer ticker.Stop()

	poll() // do not wait a whole interval for the first poll
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			poll()
		}
	}
}
