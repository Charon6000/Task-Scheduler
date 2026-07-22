package main

import (
	"database/sql"
	"fmt"
	"log/slog"

	_ "github.com/jackc/pgx/v5/stdlib"

	"os"

	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/httplog/v3"
	_ "github.com/lib/pq"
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
	db, err := sql.Open("postgres", connStr)
	if err != nil {
		logger.Error("Failed to connect to database", slog.Any("error", err))
		os.Exit(1)
	} else {
		logger.Info("Connected to database")
	}

	// Creates server router with "chi"
	r := chi.NewRouter()

	// Use already made logger for server feedback
	r.Use(httplog.RequestLogger(logger, &httplog.Options{
		Level: slog.LevelDebug,
	}))

	r.Get("/", func(w http.ResponseWriter, r *http.Request) {
		indexHandler(w)
	})

	// Get listening port from environment variables
	port := os.Getenv("PORT")
	if port == "" {
		logger.Warn("PORT environment variable haven't been found. Used port 8080 instead.")
		port = "8080"
	}
	addr := ":" + port

	// Listen on gotten port
	logger.Info(fmt.Sprintf("Listening on port %s", port))
	err = http.ListenAndServe(addr, r)
	if err != nil {
		logger.Error("Failed to start server", slog.Any("error", err))
	} else {
		logger.Info("Server started")
	}

	defer db.Close()

}

func indexHandler(w http.ResponseWriter) {
	w.Write([]byte("Main Page"))
}
