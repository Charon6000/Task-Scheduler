package worker

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"
)

func TestDefaultBackoff(t *testing.T) {
	tests := []struct {
		retry int
		want  time.Duration
	}{
		{-3, 1 * time.Second},
		{0, 1 * time.Second},
		{1, 2 * time.Second},
		{2, 4 * time.Second},
		{3, 8 * time.Second},
		{4, 16 * time.Second},
		{5, 30 * time.Second}, // capped
		{10, 30 * time.Second},
		{1000, 30 * time.Second},
	}

	for _, tt := range tests {
		if got := DefaultBackoff(tt.retry); got != tt.want {
			t.Errorf("DefaultBackoff(%d) = %v, want %v", tt.retry, got, tt.want)
		}
	}
}

func TestRetryable(t *testing.T) {
	tests := []struct {
		name string
		res  Result
		want bool
	}{
		{"200", Result{StatusCode: 200}, false},
		{"204", Result{StatusCode: 204}, false},
		{"301 without redirect target", Result{StatusCode: 301}, false},
		{"400", Result{StatusCode: 400}, false},
		{"401", Result{StatusCode: 401}, false},
		{"404", Result{StatusCode: 404}, false},
		{"408 request timeout", Result{StatusCode: 408}, true},
		{"429 too many requests", Result{StatusCode: 429}, true},
		{"500", Result{StatusCode: 500}, true},
		{"502", Result{StatusCode: 502}, true},
		{"503", Result{StatusCode: 503}, true},
		{"network error", Result{Err: errors.New("connection refused")}, true},
		{"deadline exceeded", Result{Err: context.DeadlineExceeded}, true},
		{"wrapped deadline exceeded", Result{Err: fmt.Errorf("Get: %w", context.DeadlineExceeded)}, true},
		{"permanent error", Result{Err: fmt.Errorf("%w: bad method", ErrPermanent)}, false},
		{"cancelled", Result{Err: context.Canceled}, false},
		{"wrapped cancelled", Result{Err: fmt.Errorf("Get: %w", context.Canceled)}, false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := Retryable(tt.res); got != tt.want {
				t.Errorf("Retryable(%+v) = %v, want %v", tt.res, got, tt.want)
			}
		})
	}
}

func TestResultMessage(t *testing.T) {
	if got := (Result{StatusCode: 200}).Message(); got != "" {
		t.Errorf("successful result should have no message, got %q", got)
	}
	if got := (Result{StatusCode: 503}).Message(); got != "unexpected status code 503" {
		t.Errorf("unexpected message %q", got)
	}
	if got := (Result{Err: errors.New("boom")}).Message(); got != "boom" {
		t.Errorf("unexpected message %q", got)
	}
}

func TestSleepCompletes(t *testing.T) {
	if !sleep(context.Background(), 5*time.Millisecond) {
		t.Fatal("sleep should report that the delay elapsed")
	}
}

func TestSleepStopsWhenContextIsCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(20*time.Millisecond, cancel)

	start := time.Now()
	if sleep(ctx, time.Hour) {
		t.Fatal("sleep should report that it was interrupted")
	}
	if time.Since(start) > 5*time.Second {
		t.Fatal("sleep did not return promptly after cancellation")
	}
}
