package database

import (
	"database/sql"
	"errors"
	"os"

	_ "github.com/jackc/pgx/v5/stdlib"
)

// connection with production database
func NetPostgres() (*sql.DB, error) {
	connStr := os.Getenv("DATABASE_URL")
	if connStr == "" {
		return nil, errors.New("No DATABASE_URL variable in environment.")
	}
	db, err := sql.Open("pgx", connStr)
	if err != nil {
		return nil, err
	}

	if err := db.Ping(); err != nil {
		db.Close()
		return nil, err
	}
	return db, nil
}

// connection with test database
func NetTestPostgres() (*sql.DB, error) {
	connStr := os.Getenv("TEST_DATABASE_URL")
	if connStr == "" {
		return nil, errors.New("No TEST_DATABASE_URL variable in environment.")
	}
	db, err := sql.Open("pgx", connStr)
	if err != nil {
		return nil, err
	}
	if err := db.Ping(); err != nil {
		db.Close()
		return nil, err
	}
	return db, nil
}
