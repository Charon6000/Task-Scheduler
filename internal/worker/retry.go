package worker

import (
	"context"
	"errors"
	"net/http"
	"time"
)

// maxBackoff caps the delay between two attempts.
const maxBackoff = 30 * time.Second

// DefaultBackoff returns how long to wait before the given retry. The retry
// number is zero based, so the delays are 1s, 2s, 4s, 8s, 16s and then 30s.
func DefaultBackoff(retry int) time.Duration {
	retry = min(max(retry, 0), 5) // 1<<5 s already exceeds the cap
	return min(time.Second<<retry, maxBackoff)
}

// Retryable reports whether a failed attempt is worth repeating.
//
// Retried: network errors (connection refused, timeout), 5xx, 429 and 408.
// Not retried: other 4xx (the job itself is misconfigured), permanent errors
// and attempts aborted because the application is shutting down.
func Retryable(r Result) bool {
	if r.Success() {
		return false
	}
	if r.Err != nil {
		return !errors.Is(r.Err, ErrPermanent) && !errors.Is(r.Err, context.Canceled)
	}
	return r.StatusCode >= 500 ||
		r.StatusCode == http.StatusTooManyRequests ||
		r.StatusCode == http.StatusRequestTimeout
}

// sleep waits for d or until ctx is done. It reports whether the full delay
// elapsed.
func sleep(ctx context.Context, d time.Duration) bool {
	timer := time.NewTimer(d)
	defer timer.Stop()

	select {
	case <-timer.C:
		return true
	case <-ctx.Done():
		return false
	}
}
