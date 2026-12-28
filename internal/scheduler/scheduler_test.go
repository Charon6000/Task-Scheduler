package scheduler

import (
	"testing"
	"time"
)

func TestCalcNextRun(t *testing.T) {
	utc := time.UTC
	tests := []struct {
		name string
		cron string
		from time.Time
		want time.Time
	}{
		{
			"every minute",
			"* * * * *",
			time.Date(2027, 1, 10, 12, 3, 30, 0, utc),
			time.Date(2027, 1, 10, 12, 4, 0, 0, utc),
		},
		{
			"every five minutes",
			"*/5 * * * *",
			time.Date(2027, 1, 10, 12, 3, 30, 0, utc),
			time.Date(2027, 1, 10, 12, 5, 0, 0, utc),
		},
		{
			"result is strictly after the start time",
			"*/5 * * * *",
			time.Date(2027, 1, 10, 12, 5, 0, 0, utc),
			time.Date(2027, 1, 10, 12, 10, 0, 0, utc),
		},
		{
			"daily rolls over to the next day",
			"0 9 * * *",
			time.Date(2027, 1, 10, 10, 0, 0, 0, utc),
			time.Date(2027, 1, 11, 9, 0, 0, 0, utc),
		},
		{
			"monthly rolls over to the next month",
			"0 0 1 * *",
			time.Date(2027, 1, 15, 8, 0, 0, 0, utc),
			time.Date(2027, 2, 1, 0, 0, 0, 0, utc),
		},
		{
			"evaluated in the location of the start time",
			"0 9 * * *",
			time.Date(2027, 1, 1, 10, 0, 0, 0, time.FixedZone("UTC+1", 3600)),
			time.Date(2027, 1, 2, 9, 0, 0, 0, time.FixedZone("UTC+1", 3600)),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := CalcNextRun(tt.cron, tt.from)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if !got.Equal(tt.want) {
				t.Errorf("CalcNextRun(%q, %v) = %v, want %v", tt.cron, tt.from, got, tt.want)
			}
		})
	}
}

func TestCalcNextRunRejectsInvalidExpressions(t *testing.T) {
	for _, expr := range []string{
		"",
		"not a cron",
		"* * * *",       // too few fields
		"* * * * * *",   // seconds are not supported
		"61 * * * *",    // minute out of range
		"* 25 * * *",    // hour out of range
		"@every banana", // bad descriptor
	} {
		t.Run(expr, func(t *testing.T) {
			if _, err := CalcNextRun(expr, time.Now()); err == nil {
				t.Errorf("CalcNextRun(%q) should fail", expr)
			}
		})
	}
}
