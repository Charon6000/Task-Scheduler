package config

import (
	"strings"
	"testing"
	"time"
)

func env(vars map[string]string) LookupFunc {
	return func(key string) (string, bool) {
		v, ok := vars[key]
		return v, ok
	}
}

func TestLoadFromDefaults(t *testing.T) {
	cfg, err := LoadFrom(env(nil))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	want := Config{Port: "8080", WorkerCount: 5, QueueSize: 100, PollInterval: time.Second}
	if cfg != want {
		t.Errorf("got %+v, want %+v", cfg, want)
	}
}

func TestLoadFromOverrides(t *testing.T) {
	cfg, err := LoadFrom(env(map[string]string{
		"PORT":          "9090",
		"WORKER_COUNT":  "12",
		"QUEUE_SIZE":    "7",
		"POLL_INTERVAL": "250ms",
	}))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	want := Config{Port: "9090", WorkerCount: 12, QueueSize: 7, PollInterval: 250 * time.Millisecond}
	if cfg != want {
		t.Errorf("got %+v, want %+v", cfg, want)
	}
}

func TestLoadFromIgnoresBlankValues(t *testing.T) {
	cfg, err := LoadFrom(env(map[string]string{"PORT": "", "WORKER_COUNT": "   "}))
	if err != nil {
		t.Fatalf("blank values should fall back to defaults, got error: %v", err)
	}
	if cfg.Port != DefaultPort || cfg.WorkerCount != DefaultWorkerCount {
		t.Errorf("defaults not applied: %+v", cfg)
	}
}

func TestLoadFromTrimsWhitespace(t *testing.T) {
	cfg, err := LoadFrom(env(map[string]string{"WORKER_COUNT": " 3 "}))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cfg.WorkerCount != 3 {
		t.Errorf("WorkerCount = %d, want 3", cfg.WorkerCount)
	}
}

func TestLoadFromRejectsInvalidValues(t *testing.T) {
	tests := []struct {
		name    string
		vars    map[string]string
		wantErr string
	}{
		{"port not a number", map[string]string{"PORT": "http"}, "PORT"},
		{"port zero", map[string]string{"PORT": "0"}, "PORT"},
		{"port too large", map[string]string{"PORT": "70000"}, "PORT"},
		{"workers zero", map[string]string{"WORKER_COUNT": "0"}, "WORKER_COUNT"},
		{"workers negative", map[string]string{"WORKER_COUNT": "-2"}, "WORKER_COUNT"},
		{"workers text", map[string]string{"WORKER_COUNT": "many"}, "WORKER_COUNT"},
		{"queue zero", map[string]string{"QUEUE_SIZE": "0"}, "QUEUE_SIZE"},
		{"interval without unit", map[string]string{"POLL_INTERVAL": "5"}, "POLL_INTERVAL"},
		{"interval zero", map[string]string{"POLL_INTERVAL": "0s"}, "POLL_INTERVAL"},
		{"interval negative", map[string]string{"POLL_INTERVAL": "-1s"}, "POLL_INTERVAL"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := LoadFrom(env(tt.vars))
			if err == nil {
				t.Fatal("expected an error")
			}
			if !strings.Contains(err.Error(), tt.wantErr) {
				t.Errorf("error %q should mention %s", err, tt.wantErr)
			}
		})
	}
}

func TestLoadFromReportsEveryInvalidValue(t *testing.T) {
	_, err := LoadFrom(env(map[string]string{"PORT": "x", "WORKER_COUNT": "y"}))
	if err == nil {
		t.Fatal("expected an error")
	}
	for _, name := range []string{"PORT", "WORKER_COUNT"} {
		if !strings.Contains(err.Error(), name) {
			t.Errorf("error %q should mention %s", err, name)
		}
	}
}

func TestLoadReadsProcessEnvironment(t *testing.T) {
	t.Setenv("PORT", "8181")
	t.Setenv("WORKER_COUNT", "2")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cfg.Port != "8181" || cfg.WorkerCount != 2 {
		t.Errorf("unexpected config %+v", cfg)
	}
}
