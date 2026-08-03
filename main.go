package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os/signal"
	"syscall"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"

	"os"

	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/httplog/v3"
)

type Job struct {
	ID         string    `json:"id"`
	Name       string    `json:"name"`
	URL        string    `json:"url"`
	Method     string    `json:"method"`
	Cron       string    `json:"cron"`
	Status     string    `json:"status"`
	RetryLimit int       `json:"retry_limit"`
	Timeout    int       `json:"timeout"`
	NextRun    time.Time `json:"next_run"`
}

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
		indexHandler(w)
	})

	// ---------------------------------TEMPORARY_START------------------------------------------------

	// Subside for jobs listing developement
	r.Get("/listjobs", func(w http.ResponseWriter, r *http.Request) {
		listjobsHandler(w, db, logger)
	})

	r.Post("/createjob", func(w http.ResponseWriter, r *http.Request) {
		createJobHandler(w, db, logger, r)
	})

	// ---------------------------------TEMPORARY_END------------------------------------------------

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

func indexHandler(w http.ResponseWriter) {
	w.Write([]byte("Main Page"))
}

func listjobsHandler(w http.ResponseWriter, db *sql.DB, logger *slog.Logger) {
	fmt.Fprintf(w, "Jobs %d:", getJobsCount(db, logger))

	// get list of the jobs
	rows, err := listJobs(db)
	if err != nil {
		logger.Error("Failed to get jobs from database.", slog.Any("err", err))
		http.Error(w, "Internal server error", http.StatusInternalServerError)
		return
	}

	// show each job
	for rows.Next() {
		var name string
		err := rows.Scan(&name)
		if err != nil {
			logger.Error("Error while getting rows from database:", slog.Any("err", err))
			break
		}
		w.Write([]byte("\n" + name))
	}
}

func createJobHandler(w http.ResponseWriter, db *sql.DB, logger *slog.Logger, r *http.Request) {
	var request Job
	if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
		http.Error(w, "Invalid JSON", http.StatusBadRequest)
		logger.Error("Failed to decode json.", slog.Any("err", err))
		return
	}

	err := createJob(db, &request)
	if err != nil {
		http.Error(w, "Internal server error.", http.StatusInternalServerError)
		logger.Error("Failed to create a job.", slog.Any("err", err))
		return
	}

	logger.Info("Successfully created a job!")
	w.Write([]byte("Successfully created a job!"))
}

func createJob(
	db *sql.DB,
	job *Job) error {

	query := `
		INSERT INTO jobs (
			name,
			url,
			method,
			cron,
			status,
			retry_limit,
			timeout,
			next_run
		)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8)
		RETURNING id;
		`

	return db.QueryRow(
		query,
		job.Name,
		job.URL,
		job.Method,
		job.Cron,
		job.Status,
		job.RetryLimit,
		job.Timeout,
		job.NextRun,
	).Scan(&job.ID)
}

func listJobs(db *sql.DB) (*sql.Rows, error) {
	query := "SELECT name FROM jobs;"
	return db.Query(query)
}

func getJobsCount(db *sql.DB, logger *slog.Logger) int {
	var count int
	err := db.QueryRow("SELECT count(*) FROM jobs").Scan(&count)
	if err != nil {
		logger.Error("Failed to count jobs.", slog.Any("err", err))
		return 0
	}
	logger.Info("Jobs:", slog.Any("count", count))
	return count
}
