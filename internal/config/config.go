// Package config reads the application settings from environment variables.
package config

import (
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
)

// Defaults used when a variable is not set.
const (
	DefaultPort         = "8080"
	DefaultWorkerCount  = 5
	DefaultQueueSize    = 100
	DefaultPollInterval = time.Second
)

// Config holds the runtime settings of the application. Database connection
// strings are read by the database package.
type Config struct {
	// Port is the TCP port of the HTTP server (PORT).
	Port string
	// WorkerCount is the number of jobs executed in parallel (WORKER_COUNT).
	WorkerCount int
	// QueueSize is the capacity of the channel between the scheduler and the
	// workers (QUEUE_SIZE).
	QueueSize int
	// PollInterval says how often the scheduler looks for due jobs
	// (POLL_INTERVAL, a Go duration such as "500ms" or "2s").
	PollInterval time.Duration
}

// LookupFunc has the same shape as os.LookupEnv.
type LookupFunc func(key string) (string, bool)

// Load reads the configuration from the process environment.
func Load() (Config, error) {
	return LoadFrom(os.LookupEnv)
}

// LoadFrom reads the configuration using lookup. Unset or blank variables keep
// their defaults. Every invalid value is reported, not only the first one.
func LoadFrom(lookup LookupFunc) (Config, error) {
	cfg := Config{
		Port:         DefaultPort,
		WorkerCount:  DefaultWorkerCount,
		QueueSize:    DefaultQueueSize,
		PollInterval: DefaultPollInterval,
	}

	var errs []error

	if v, ok := value(lookup, "PORT"); ok {
		port, err := strconv.Atoi(v)
		if err != nil || port < 1 || port > 65535 {
			errs = append(errs, fmt.Errorf("PORT must be a number between 1 and 65535, got %q", v))
		} else {
			cfg.Port = v
		}
	}

	if v, ok := value(lookup, "WORKER_COUNT"); ok {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 {
			errs = append(errs, fmt.Errorf("WORKER_COUNT must be a positive integer, got %q", v))
		} else {
			cfg.WorkerCount = n
		}
	}

	if v, ok := value(lookup, "QUEUE_SIZE"); ok {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 {
			errs = append(errs, fmt.Errorf("QUEUE_SIZE must be a positive integer, got %q", v))
		} else {
			cfg.QueueSize = n
		}
	}

	if v, ok := value(lookup, "POLL_INTERVAL"); ok {
		d, err := time.ParseDuration(v)
		if err != nil || d <= 0 {
			errs = append(errs, fmt.Errorf("POLL_INTERVAL must be a positive duration like \"1s\", got %q", v))
		} else {
			cfg.PollInterval = d
		}
	}

	if err := errors.Join(errs...); err != nil {
		return Config{}, err
	}
	return cfg, nil
}

// value returns the trimmed value of key and whether it is set and not blank.
func value(lookup LookupFunc, key string) (string, bool) {
	v, ok := lookup(key)
	v = strings.TrimSpace(v)
	return v, ok && v != ""
}
