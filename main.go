package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os/signal"
	"syscall"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"

	"os"

	"net/http"

	"github.com/Charon6000/Task-Scheduler-API.git/internal/config"
	"github.com/Charon6000/Task-Scheduler-API.git/internal/database"
	"github.com/Charon6000/Task-Scheduler-API.git/internal/handler"
	"github.com/Charon6000/Task-Scheduler-API.git/internal/model"
	"github.com/Charon6000/Task-Scheduler-API.git/internal/repository"
	"github.com/Charon6000/Task-Scheduler-API.git/internal/scheduler"
	"github.com/Charon6000/Task-Scheduler-API.git/internal/worker"
	"github.com/go-chi/chi/v5"
	"github.com/go-chi/httplog/v3"
	"github.com/joho/godotenv"
)

// shutdownTimeout is the time given to the workers and the HTTP server to
// finish after SIGINT/SIGTERM.
const shutdownTimeout = 30 * time.Second

func main() {

	// Creates logger for better feedback
	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{
		Level: slog.LevelDebug,
	}),
	).With(
		slog.String("app", "task-scheduler"),
	)

	// loading local environments
	if err := godotenv.Load(); err != nil {
		logger.Warn("Coudn't find the .env file. From this moment the deafult settings will be used.")
	}

	// reads PORT, WORKER_COUNT, QUEUE_SIZE and POLL_INTERVAL
	cfg, err := config.Load()
	if err != nil {
		logger.Error("Invalid configuration", slog.Any("error", err))
		os.Exit(1)
	}

	// Connects to postgres database
	db, err := database.NetPostgres()
	if err != nil {
		logger.Error("Failed to connect to database", slog.Any("error", err))
		os.Exit(1)
	}

	defer db.Close()
	logger.Info("Connected to database")

	// Creates server router with "chi"
	r := chi.NewRouter()

	// Use already made logger for server feedback
	r.Use(httplog.RequestLogger(logger, &httplog.Options{
		Level: slog.LevelDebug,
	}))

	//	Main Side
	r.Get("/", func(w http.ResponseWriter, r *http.Request) {
		handler.IndexHandler(w)
	})

	// see specific job
	r.Get("/jobs/{id}", func(w http.ResponseWriter, r *http.Request) {
		handler.GetJobHandler(w, db, logger, r)
	})

	// change specific job
	r.Patch("/jobs/{id}", func(w http.ResponseWriter, r *http.Request) {
		handler.UpdateJobHandler(w, db, logger, r)
	})

	// delete specific job
	r.Delete("/jobs/{id}", func(w http.ResponseWriter, r *http.Request) {
		handler.DeleteJobHandler(w, db, logger, r)
	})

	// create a new job
	r.Post("/createjob", func(w http.ResponseWriter, r *http.Request) {
		handler.CreateJobHandler(w, db, logger, r)
	})

	// create a new jobrun
	r.Post("/createjobrun", func(w http.ResponseWriter, r *http.Request) {
		handler.CreateJobRunHandler(w, db, logger, r)
	})

	// ---------------------------------TEMPORARY_START------------------------------------------------

	// Subside for jobs listing developement
	r.Get("/jobs", func(w http.ResponseWriter, r *http.Request) {
		handler.ListjobsHandler(w, db, logger)
	})

	// Subside for jobruns listing developement
	r.Get("/jobruns", func(w http.ResponseWriter, r *http.Request) {
		handler.ListJobRunsHandler(w, db, logger)
	})

	// see job to run
	r.Get("/duejobs", func(w http.ResponseWriter, r *http.Request) {
		handler.GetDueJobsHandler(w, db, logger)
	})

	// ---------------------------------TEMPORARY_END------------------------------------------------

	addr := ":" + cfg.Port

	// Creating server
	server := &http.Server{
		Addr:    addr,
		Handler: r,
	}

	// Context listening for shutdown
	ctx, stop := signal.NotifyContext(
		context.Background(),
		syscall.SIGINT,
		syscall.SIGTERM,
	)
	defer stop()

	// Scheduler -> jobsChan -> worker pool -> HTTP executor -> database
	store := repository.NewStore(db)
	jobsChan := make(chan model.Job, cfg.QueueSize)

	pool, err := worker.NewPool(worker.Config{
		Workers:  cfg.WorkerCount,
		Executor: worker.NewHTTPExecutor(),
		Store:    store,
		NextRun:  scheduler.CalcNextRun,
		Logger:   logger,
	})
	if err != nil {
		logger.Error("Failed to create worker pool", slog.Any("error", err))
		os.Exit(1)
	}

	// The workers have a context of their own. It is cancelled only when the
	// graceful shutdown takes too long, to abort jobs that are still running.
	poolCtx, abortWorkers := context.WithCancel(context.Background())
	defer abortWorkers()
	pool.Start(poolCtx, jobsChan)

	// The scheduler stops when ctx is cancelled (ctrl + c) and then closes
	// jobsChan, which tells the workers to finish the queue and exit.
	schedulerDone := make(chan struct{})
	go func() {
		defer close(schedulerDone)
		scheduler.Run(ctx, store, jobsChan, scheduler.Config{
			Interval: cfg.PollInterval,
			Logger:   logger,
		})
	}()
	logger.Info("Scheduler started",
		slog.Int("workers", cfg.WorkerCount),
		slog.Int("queue_size", cfg.QueueSize),
		slog.Duration("poll_interval", cfg.PollInterval),
	)

	// Listen on gotten port in goroutine
	go func() {
		logger.Info(fmt.Sprintf("Listening on port %s", cfg.Port))
		if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			logger.Error("Failed to start server", slog.Any("error", err))
			stop() // nothing to wait for, shut everything down
		}
	}()

	// Stop program after ctrl + c
	<-ctx.Done()

	logger.Info("Shuting down the program...")

	// 30 secs for the whole shutdown
	shutdownCtx, cancel := context.WithTimeout(
		context.Background(),
		shutdownTimeout,
	)
	defer cancel()

	// 1. the scheduler has seen the cancelled context, wait until it is gone
	<-schedulerDone
	logger.Info("Scheduler stopped")

	// 2. let the workers finish the queued and running jobs
	poolDone := make(chan struct{})
	go func() {
		pool.Wait()
		close(poolDone)
	}()
	select {
	case <-poolDone:
		logger.Info("Workers finished")
	case <-shutdownCtx.Done():
		logger.Warn("Workers did not finish in time, aborting running jobs")
		abortWorkers()
		<-poolDone
	}

	// 3. stop accepting HTTP requests
	if err := server.Shutdown(shutdownCtx); err != nil {
		logger.Error("Failed to shutdown server", slog.Any("error", err))
	} else {
		logger.Info("Server stopped")
	}

	// 4. the database is closed by the deferred db.Close() above
}
