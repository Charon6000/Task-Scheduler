package model

import "time"

type Job struct {
	ID         string    `json:"id"`
	Name       string    `json:"name"`
	URL        string    `json:"url"`
	Method     string    `json:"method"`
	Cron       string    `json:"cron"`
	Status     string    `json:"status"`
	RetryLimit int       `json:"retry_limit"`
	Timeout    int       `json:"timeout"`
	NextRun    time.Time `json:"next_run"`
	CreatedAt  time.Time `json:"created_at"`
	UpdatedAt  time.Time `json:"updated_at"`
}
