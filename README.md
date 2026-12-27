# Task Scheduler API

A Go backend project for managing scheduled jobs and their execution history.
The application currently uses PostgreSQL for persistence and Chi for HTTP
routing. The scheduling and execution pipeline is under active development.

> **Project status:** Work in progress. The HTTP API and persistence layer are
> being developed; the complete scheduler/worker execution flow is not yet
> presented as production-ready.

## Tech stack

- Go (version declared in `go.mod`)
- PostgreSQL
- pgx
- Chi router
- `log/slog` and `chi/httplog`
- Docker / Docker Compose (if configured in this repository)

## Current capabilities

Based on the current application entry point:

- HTTP server built with Chi
- PostgreSQL connection through the internal database package
- JSON structured application logging with `slog`
- Request logging middleware
- Job read, update and delete routes
- Job creation and job-run creation routes
- Listing routes used during development
- Graceful HTTP server shutdown on SIGINT/SIGTERM

Some routes are explicitly marked temporary in `main.go`. Their contracts may
change as the API is consolidated.

## API routes

The routes currently registered in `main.go` are:

| Method | Path | Purpose |
|---|---|---|
| GET | `/` | Index / service response |
| GET | `/jobs` | List jobs (development route) |
| GET | `/jobs/{id}` | Get a job |
| PATCH | `/jobs/{id}` | Update a job |
| DELETE | `/jobs/{id}` | Delete a job |
| POST | `/createjob` | Create a job |
| POST | `/createjobrun` | Create a job run |
| GET | `/jobruns` | List job runs (development route) |
| GET | `/duejobs` | List jobs due to run (development route) |

The request and response schemas should be documented here once the handlers
and validation rules are finalized.

## Getting started

### Prerequisites

- Go version specified in `go.mod`
- PostgreSQL
- Git

### Configuration

The application attempts to load a local `.env` file. Create one using the
variables expected by `internal/database` and the server configuration.

At minimum, the HTTP server uses:

```env
PORT=8080
```

**Database variables:** check `internal/database` for the exact variable names
and connection-string format. They are intentionally not guessed here.

### Run locally

```bash
go mod download
go run .
```

The server listens on `:8080` when `PORT` is not set.

## Development

Format Go code:

```bash
gofmt -w .
```

Run static analysis:

```bash
go vet ./...
```

Run tests:

```bash
go test ./...
```

Run tests with the race detector:

```bash
go test -race ./...
```

Build:

```bash
go build ./...
```

## Continuous integration

GitHub Actions runs on pushes and pull requests targeting `main` or `master`.
The workflow checks:

1. Go formatting (`gofmt`)
2. `go vet`
3. Tests with the race detector
4. Compilation (`go build ./...`)

The workflow reads the Go version from `go.mod`, so the module file remains the
single source of truth.

## Planned work

- [ ] Consolidate the API into consistent REST resource paths
- [ ] Add request validation and a service layer
- [ ] Complete scheduler polling and safe due-job claiming
- [ ] Implement a bounded worker pool
- [ ] Execute configured HTTP requests with timeouts
- [ ] Add retry policy and backoff
- [ ] Persist complete execution results
- [ ] Add end-to-end tests for the scheduling lifecycle
- [ ] Document stable request/response examples

## License

Add the license used by this project before publishing or distributing it.
