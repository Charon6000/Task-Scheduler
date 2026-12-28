package handler

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
)

// These tests cover the paths that are decided before the database is touched,
// so they run without one (the db argument is nil). Handlers that read or write
// data are exercised against a real database in the repository package tests.

func quietLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

func TestIndexHandler(t *testing.T) {
	rec := httptest.NewRecorder()

	IndexHandler(rec)

	if rec.Code != http.StatusOK {
		t.Errorf("status = %d, want 200", rec.Code)
	}
	if rec.Body.Len() == 0 {
		t.Error("the main page should not be empty")
	}
}

func TestCreateJobHandlerRejectsInvalidJSON(t *testing.T) {
	for name, body := range map[string]string{
		"not json":       "this is not json",
		"empty body":     "",
		"truncated json": `{"name": "x", `,
		"wrong type":     `{"name": 42}`,
	} {
		t.Run(name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, "/createjob", strings.NewReader(body))
			rec := httptest.NewRecorder()

			CreateJobHandler(rec, nil, quietLogger(), req)

			if rec.Code != http.StatusBadRequest {
				t.Errorf("status = %d, want 400", rec.Code)
			}
		})
	}
}

func TestCreateJobRunHandlerRejectsInvalidJSON(t *testing.T) {
	req := httptest.NewRequest(http.MethodPost, "/createjobrun", strings.NewReader("{oops"))
	rec := httptest.NewRecorder()

	CreateJobRunHandler(rec, nil, quietLogger(), req)

	if rec.Code != http.StatusBadRequest {
		t.Errorf("status = %d, want 400", rec.Code)
	}
}

func TestUpdateJobHandlerRejectsInvalidJSON(t *testing.T) {
	// The handler reads the job ID from the URL, so it has to run behind a router.
	r := chi.NewRouter()
	r.Patch("/jobs/{id}", func(w http.ResponseWriter, r *http.Request) {
		UpdateJobHandler(w, nil, quietLogger(), r)
	})

	req := httptest.NewRequest(http.MethodPatch, "/jobs/some-id", strings.NewReader("{oops"))
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Errorf("status = %d, want 400", rec.Code)
	}
}
