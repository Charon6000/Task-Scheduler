package main

import (
	"database/sql"
	"log"
	"os"

	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	_ "github.com/lib/pq"
)

func main() {
	// Connects to postgres database
	connStr := os.Getenv("DATABASE_URL")
	db, err := sql.Open("postgres", connStr)
	if err != nil {
		log.Fatal(err)
	}

	// Creates server router with "chi"
	r := chi.NewRouter()
	r.Use(middleware.Logger)
	r.Get("/", func(w http.ResponseWriter, r *http.Request) {
		indexHandler(w, db)
	})

	// Get listening port from environment variables
	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}
	addr := ":" + port

	// Listen on gotten port
	log.Printf("Listening on port %s", port)
	err = http.ListenAndServe(addr, r)
	if err != nil {
		log.Fatal(err)
	}

}

func indexHandler(w http.ResponseWriter, db *sql.DB) {
	w.Write([]byte("Main Page"))
}
