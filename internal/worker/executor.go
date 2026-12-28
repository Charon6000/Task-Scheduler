package worker

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/Charon6000/Task-Scheduler-API.git/internal/model"
)

const (
	// defaultTimeout is used when a job has no (or a non-positive) timeout.
	defaultTimeout = 10 * time.Second

	// maxDrainBytes limits how much of the response body is read. The body is
	// read only so the underlying connection can be reused.
	maxDrainBytes = 1 << 20

	userAgent = "task-scheduler/1.0"
)

// ErrPermanent marks errors that will never succeed on retry, for example an
// unsupported HTTP method or a malformed URL.
var ErrPermanent = errors.New("permanent error")

var allowedMethods = map[string]bool{
	http.MethodGet:    true,
	http.MethodPost:   true,
	http.MethodPut:    true,
	http.MethodPatch:  true,
	http.MethodDelete: true,
	http.MethodHead:   true,
}

// Result describes the outcome of a single HTTP attempt.
type Result struct {
	StatusCode int
	Duration   time.Duration
	Err        error
}

// Success reports whether the attempt finished with a 2xx or 3xx status code.
func (r Result) Success() bool {
	return r.Err == nil && r.StatusCode >= 200 && r.StatusCode < 400
}

// Message returns a short human readable description of a failed attempt.
// It is empty for a successful one.
func (r Result) Message() string {
	switch {
	case r.Err != nil:
		return r.Err.Error()
	case !r.Success():
		return fmt.Sprintf("unexpected status code %d", r.StatusCode)
	default:
		return ""
	}
}

// Executor performs one attempt of a job. It is an interface so the worker
// pool can be tested without any network access.
type Executor interface {
	Execute(ctx context.Context, job model.Job) Result
}

// HTTPExecutor executes jobs by sending real HTTP requests.
type HTTPExecutor struct {
	// Client is used to send requests. http.DefaultClient is used when nil.
	// The per-job timeout is applied through the request context, so the
	// client itself does not need a timeout.
	Client *http.Client
}

// NewHTTPExecutor returns an executor with a dedicated http.Client.
func NewHTTPExecutor() *HTTPExecutor {
	return &HTTPExecutor{Client: &http.Client{}}
}

// Execute sends the request described by job and reports what happened.
// job.Timeout is treated as a number of seconds.
func (e *HTTPExecutor) Execute(ctx context.Context, job model.Job) Result {
	method := strings.ToUpper(strings.TrimSpace(job.Method))
	if method == "" {
		method = http.MethodGet
	}
	if !allowedMethods[method] {
		return Result{Err: fmt.Errorf("%w: unsupported HTTP method %q", ErrPermanent, job.Method)}
	}

	target, err := url.Parse(job.URL)
	if err != nil || (target.Scheme != "http" && target.Scheme != "https") || target.Host == "" {
		return Result{Err: fmt.Errorf("%w: invalid URL %q", ErrPermanent, job.URL)}
	}

	timeout := time.Duration(job.Timeout) * time.Second
	if timeout <= 0 {
		timeout = defaultTimeout
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, method, target.String(), nil)
	if err != nil {
		return Result{Err: fmt.Errorf("%w: %v", ErrPermanent, err)}
	}
	req.Header.Set("User-Agent", userAgent)

	client := e.Client
	if client == nil {
		client = http.DefaultClient
	}

	start := time.Now()
	resp, err := client.Do(req)
	if err != nil {
		return Result{Duration: time.Since(start), Err: err}
	}
	defer resp.Body.Close()

	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, maxDrainBytes))

	return Result{StatusCode: resp.StatusCode, Duration: time.Since(start)}
}
