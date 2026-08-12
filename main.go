package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"os/signal"
	"syscall"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"

	"os"

	"net/http"

	"github.com/Charon6000/Task-Scheduler-API.git/internal/handler"
	"github.com/go-chi/chi/v5"
	"github.com/go-chi/httplog/v3"
	"github.com/joho/godotenv"
)

func main() {

	// Creates logger for better feedback
	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{
		Level: slog.LevelDebug,
	}),
	).With(
		slog.String("app", "task-scheduler"),
	)

	// Connects to postgres database
	connStr := os.Getenv("DATABASE_URL")
	db, err := sql.Open("pgx", connStr)
	if err != nil {
		logger.Error("Failed to connect to database", slog.Any("error", err))
		os.Exit(1)
	} else {
		logger.Info("Connected to database", slog.Any("db", db))
	}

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

	// loading local environments
	if err := godotenv.Load(); err != nil {
		logger.Warn("Coudn't find the .env file. From this moment the deafult settings will be used.")
	}

	// Get listening port from environment variables
	port := os.Getenv("PORT")
	if port == "" {
		logger.Warn("PORT environment variable haven't been found. Used port 8080 instead.")
		port = "8080"
	}
	addr := ":" + port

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

	// Listen on gotten port in goroutine
	go func() {
		logger.Info(fmt.Sprintf("Listening on port %s", port))
		if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			logger.Error("Failed to start server", slog.Any("error", err))
		}
	}()

	// Stop program after ctrl + c
	<-ctx.Done()

	logger.Info("Shuting down the program...")

	// 30 secs for shutdown
	shutdownCtx, cancel := context.WithTimeout(
		context.Background(),
		30*time.Second,
	)
	defer cancel()

	if err := server.Shutdown(shutdownCtx); err != nil {
		logger.Error("Failed to shutdown server", slog.Any("error", err))
	} else {
		logger.Info("Server stopped")
	}

	defer db.Close()

}
