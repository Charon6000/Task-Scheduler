package worker

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Charon6000/Task-Scheduler-API.git/internal/model"
)

func TestExecuteSendsConfiguredMethod(t *testing.T) {
	tests := []struct{ configured, sent string }{
		{"GET", "GET"},
		{"POST", "POST"},
		{"PUT", "PUT"},
		{"PATCH", "PATCH"},
		{"DELETE", "DELETE"},
		{"post", "POST"},       // case is normalised
		{" Delete ", "DELETE"}, // and so is surrounding whitespace
	}

	for _, tt := range tests {
		t.Run(tt.configured, func(t *testing.T) {
			seen := make(chan [2]string, 1)
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				seen <- [2]string{r.Method, r.Header.Get("User-Agent")}
			}))
			defer srv.Close()

			res := NewHTTPExecutor().Execute(context.Background(), model.Job{URL: srv.URL, Method: tt.configured, Timeout: 5})

			if !res.Success() {
				t.Fatalf("expected success, got %+v", res)
			}
			if got := <-seen; got[0] != tt.sent || got[1] != userAgent {
				t.Errorf("server saw method %q and User-Agent %q, want %q and %q", got[0], got[1], tt.sent, userAgent)
			}
		})
	}
}

func TestExecuteEmptyMethodDefaultsToGet(t *testing.T) {
	seen := make(chan string, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen <- r.Method
	}))
	defer srv.Close()

	res := NewHTTPExecutor().Execute(context.Background(), model.Job{URL: srv.URL, Timeout: 5})

	if !res.Success() {
		t.Fatalf("unexpected result %+v", res)
	}
	if got := <-seen; got != http.MethodGet {
		t.Fatalf("server saw method %q, want GET", got)
	}
}

func TestExecuteReportsStatusCodes(t *testing.T) {
	tests := []struct {
		status      int
		wantSuccess bool
	}{
		{http.StatusOK, true},
		{http.StatusNoContent, true},
		{http.StatusNotModified, true},
		{http.StatusBadRequest, false},
		{http.StatusNotFound, false},
		{http.StatusInternalServerError, false},
		{http.StatusServiceUnavailable, false},
	}

	for _, tt := range tests {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(tt.status)
		}))

		res := NewHTTPExecutor().Execute(context.Background(), model.Job{URL: srv.URL, Method: "GET", Timeout: 5})
		srv.Close()

		if res.StatusCode != tt.status {
			t.Errorf("status %d: result reports %d", tt.status, res.StatusCode)
		}
		if res.Success() != tt.wantSuccess {
			t.Errorf("status %d: Success() = %v, want %v", tt.status, res.Success(), tt.wantSuccess)
		}
		if !tt.wantSuccess && res.Message() == "" {
			t.Errorf("status %d: failed result has an empty message", tt.status)
		}
		if res.Duration <= 0 {
			t.Errorf("status %d: duration was not measured", tt.status)
		}
	}
}

func TestExecuteTimesOut(t *testing.T) {
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-release:
		case <-r.Context().Done():
		}
	}))
	defer srv.Close()
	defer close(release)

	start := time.Now()
	res := NewHTTPExecutor().Execute(context.Background(), model.Job{URL: srv.URL, Method: "GET", Timeout: 1})
	elapsed := time.Since(start)

	if res.Err == nil {
		t.Fatalf("expected a timeout error, got %+v", res)
	}
	if !errors.Is(res.Err, context.DeadlineExceeded) {
		t.Errorf("error %v should wrap context.DeadlineExceeded", res.Err)
	}
	if elapsed > 5*time.Second {
		t.Errorf("timeout was not enforced, call took %v", elapsed)
	}
	if !Retryable(res) {
		t.Error("a timeout should be retryable")
	}
}

func TestExecuteConnectionRefusedIsRetryable(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	url := srv.URL
	srv.Close() // nothing listens on this address any more

	res := NewHTTPExecutor().Execute(context.Background(), model.Job{URL: url, Method: "GET", Timeout: 5})

	if res.Err == nil {
		t.Fatalf("expected a connection error, got %+v", res)
	}
	if !Retryable(res) {
		t.Errorf("connection refused should be retryable: %v", res.Err)
	}
}

func TestExecutePermanentErrors(t *testing.T) {
	var requests atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
	}))
	defer srv.Close()

	tests := []struct {
		name string
		job  model.Job
	}{
		{"unsupported method", model.Job{URL: srv.URL, Method: "TRACE"}},
		{"garbage method", model.Job{URL: srv.URL, Method: "GE T"}},
		{"unsupported scheme", model.Job{URL: "ftp://example.com/file", Method: "GET"}},
		{"missing host", model.Job{URL: "http://", Method: "GET"}},
		{"not a url", model.Job{URL: "://nope", Method: "GET"}},
		{"empty url", model.Job{URL: "", Method: "GET"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			res := NewHTTPExecutor().Execute(context.Background(), tt.job)

			if !errors.Is(res.Err, ErrPermanent) {
				t.Fatalf("expected ErrPermanent, got %+v", res)
			}
			if Retryable(res) {
				t.Error("a permanent error must not be retried")
			}
		})
	}

	if n := requests.Load(); n != 0 {
		t.Errorf("no request should have been sent, server received %d", n)
	}
}

func TestExecuteCancelledContextIsNotRetryable(t *testing.T) {
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-release:
		case <-r.Context().Done():
		}
	}))
	defer srv.Close()
	defer close(release)

	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(50*time.Millisecond, cancel)

	res := NewHTTPExecutor().Execute(ctx, model.Job{URL: srv.URL, Method: "GET", Timeout: 30})

	if !errors.Is(res.Err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %+v", res)
	}
	if Retryable(res) {
		t.Error("an attempt aborted by shutdown must not be retried")
	}
}

func TestExecuteUsesDefaultTimeoutWhenNotSet(t *testing.T) {
	var sawDeadline atomic.Bool
	exec := &HTTPExecutor{Client: &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		_, ok := r.Context().Deadline()
		sawDeadline.Store(ok)
		return &http.Response{StatusCode: 200, Body: http.NoBody, Header: http.Header{}}, nil
	})}}

	res := exec.Execute(context.Background(), model.Job{URL: "http://example.com", Method: "GET", Timeout: 0})

	if !res.Success() {
		t.Fatalf("unexpected result %+v", res)
	}
	if !sawDeadline.Load() {
		t.Error("a request without a configured timeout should still get a deadline")
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
