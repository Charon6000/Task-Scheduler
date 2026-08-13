package handler

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"

	"github.com/Charon6000/Task-Scheduler-API.git/internal/model"
	"github.com/Charon6000/Task-Scheduler-API.git/internal/repository"
	"github.com/go-chi/chi/v5"
)

// get "/"
func IndexHandler(w http.ResponseWriter) {
	fmt.Fprintf(w, "Main Page")
}

// get "/jobs"
func ListjobsHandler(w http.ResponseWriter, db *sql.DB, logger *slog.Logger) {
	count, err := repository.GetJobsCount(db)
	if err != nil {
		logger.Error("Failed to count jobs.", slog.Any("err", err))
		return
	}
	logger.Info("Jobs:", slog.Any("count", count))
	fmt.Fprintf(w, "Jobs %d:", count)

	// get list of the jobs
	rows, err := repository.ListJobs(db)
	if err != nil {
		logger.Error("Failed to get jobs from repository.", slog.Any("err", err))
		http.Error(w, "Internal server error", http.StatusInternalServerError)
		return
	}

	fmt.Fprintf(w, "\n ID\tName\tURL\tRetry Limit\tNext Run")

	// scan and show each job
	for rows.Next() {
		var job model.Job
		err := rows.Scan(
			&job.ID,
			&job.Name,
			&job.URL,
			&job.Method,
			&job.Cron,
			&job.Status,
			&job.RetryLimit,
			&job.Timeout,
			&job.NextRun,
			&job.CreatedAt,
			&job.UpdatedAt)

		if err != nil {
			logger.Error("Error while getting row from repository:", slog.Any("err", err))
			break
		}

		fmt.Fprintf(w, "\n %s\t%s\t%s\t%d\t%s", job.ID, job.Name, job.URL, job.RetryLimit, job.NextRun)
	}
}

// post "/createjob"
func CreateJobHandler(w http.ResponseWriter, db *sql.DB, logger *slog.Logger, r *http.Request) {
	var request model.Job
	if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
		http.Error(w, "Invalid JSON", http.StatusBadRequest)
		logger.Error("Failed to decode json.", slog.Any("err", err))
		return
	}

	err := repository.CreateJob(db, &request)
	if err != nil {
		http.Error(w, "Internal server error.", http.StatusInternalServerError)
		logger.Error("Failed to create a job.", slog.Any("err", err))
		return
	}

	logger.Info("Successfully created a job!")
	fmt.Fprintf(w, "Successfully created a job!")
}

// get "/jobs/{id}"
func GetJobHandler(w http.ResponseWriter, db *sql.DB, logger *slog.Logger, r *http.Request) {
	id := chi.URLParam(r, "id")

	var job model.Job

	err := repository.GetJob(db, id).Scan(
		&job.ID,
		&job.Name,
		&job.URL,
		&job.Method,
		&job.Cron,
		&job.Status,
		&job.RetryLimit,
		&job.Timeout,
		&job.NextRun,
		&job.CreatedAt,
		&job.UpdatedAt)

	if err != nil {
		logger.Error("Failed to get job from repository.", slog.Any("err", err))
		http.Error(w, "Internal server error. We can not find job with this id. ", http.StatusInternalServerError)
		return
	}

	fmt.Fprintf(w, "\n %s\t%s\t%d\t%s", job.Name, job.URL, job.RetryLimit, job.NextRun)
}

// get "/jobs"
func GetDueJobsHandler(w http.ResponseWriter, db *sql.DB, logger *slog.Logger) {
	fmt.Fprintf(w, "Jobs to run: ")

	// get list of the jobs
	rows, err := repository.GetDueJobs(db)
	if err != nil {
		logger.Error("Failed to get jobs from repository.", slog.Any("err", err))
		http.Error(w, "Internal server error", http.StatusInternalServerError)
		return
	}

	fmt.Fprintf(w, "\n ID\tName\tURL\tRetry Limit\tNext Run")

	// scan and show each job
	for rows.Next() {
		var job model.Job
		err := rows.Scan(
			&job.ID,
			&job.Name,
			&job.URL,
			&job.Method,
			&job.Cron,
			&job.Status,
			&job.RetryLimit,
			&job.Timeout,
			&job.NextRun,
			&job.CreatedAt,
			&job.UpdatedAt)

		if err != nil {
			logger.Error("Error while getting row from repository:", slog.Any("err", err))
			break
		}

		fmt.Fprintf(w, "\n %s\t%s\t%s\t%d\t%s", job.ID, job.Name, job.URL, job.RetryLimit, job.NextRun)
	}
}

// patch "/jobs/{id}"
func UpdateJobHandler(w http.ResponseWriter, db *sql.DB, logger *slog.Logger, r *http.Request) {
	var request model.Job
	id := chi.URLParam(r, "id")
	request.ID = id

	if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
		http.Error(w, "Invalid JSON", http.StatusBadRequest)
		logger.Error("Failed to decode json.", slog.Any("err", err))
		return
	}

	err := repository.UpdateJob(db, &request)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			http.Error(w, "Job not found", http.StatusNotFound)
			return
		}
		http.Error(w, "Internal server error.", http.StatusInternalServerError)
		logger.Error("Failed to update a job.", slog.Any("err", err))
		return
	}

	logger.Info("Successfully updated a job!")
	fmt.Fprintf(w, "Successfully updated a job!")
	w.WriteHeader(http.StatusOK)
}

// delete "/jobs/{id}"
func DeleteJobHandler(w http.ResponseWriter, db *sql.DB, logger *slog.Logger, r *http.Request) {
	id := chi.URLParam(r, "id")
	err := repository.DeleteJob(db, id)

	if err != nil {
		http.Error(w, "Internal server error.", http.StatusInternalServerError)
		logger.Error("Failed to delete the job.", slog.Any("err", err))
		return
	}

	logger.Info(fmt.Sprintf("Successfully deleted job: %s", id))
	w.WriteHeader(http.StatusNoContent)
}

// post "/createjobrun"
func CreateJobRunHandler(w http.ResponseWriter, db *sql.DB, logger *slog.Logger, r *http.Request) {
	var request model.JobRun
	if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
		http.Error(w, "Invalid JSON", http.StatusBadRequest)
		logger.Error("Failed to decode json.", slog.Any("err", err))
		return
	}

	err := repository.CreateJobRun(db, &request)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		logger.Error("Failed to create a jobrun.", slog.String("err", err.Error()))
		return
	}

	w.WriteHeader(http.StatusCreated)
}

// get "/jobruns"
func ListJobRunsHandler(w http.ResponseWriter, db *sql.DB, logger *slog.Logger) {
	fmt.Fprintf(w, "Jobruns %d:", repository.GetJobRunsCount(db, logger))

	// get list of the jobs
	rows, err := repository.ListJobRuns(db)
	if err != nil {
		logger.Error("Failed to get jobruns from repository.", slog.Any("err", err))
		http.Error(w, "Internal server error", http.StatusInternalServerError)
		return
	}

	fmt.Fprintf(w, "\n ID\tJob ID\tStatus\tStarted at\tError")

	// scan and show each job
	for rows.Next() {
		var jobrun model.JobRun
		err := rows.Scan(
			&jobrun.ID,
			&jobrun.Job_id,
			&jobrun.Status,
			&jobrun.StartedAt,
			&jobrun.FinishedAt,
			&jobrun.Error,
			&jobrun.DurationMS,
		)

		if err != nil {
			logger.Error("Error while getting row from repository:", slog.Any("err", err))
			break
		}

		fmt.Fprintf(w, "\n %s\t%s\t%s\t%s\t%s", jobrun.ID, jobrun.Job_id, jobrun.Status, jobrun.StartedAt, jobrun.Error)
	}
}
