package store

// JSON shapes below are the API contract shared with the frontend.

import (
	"encoding/json"
	"time"
)

type User struct {
	ID         string `json:"id"`
	Email      string `json:"email"`
	Name       string `json:"name"`
	TenantID   string `json:"tenant_id"`
	TenantName string `json:"tenant_name"`
	Role       string `json:"role"`

	PasswordHash string `json:"-"`
}

type Workflow struct {
	ID            string          `json:"id"`
	Name          string          `json:"name"`
	Description   string          `json:"description"`
	Version       int             `json:"version"`
	Definition    json.RawMessage `json:"definition"`
	CreatedAt     time.Time       `json:"created_at"`
	UpdatedAt     time.Time       `json:"updated_at"`
	LastRunStatus *string         `json:"last_run_status"`
	LastRunAt     *time.Time      `json:"last_run_at"`
}

type Schedule struct {
	ID           string     `json:"id"`
	WorkflowID   string     `json:"workflow_id"`
	WorkflowName string     `json:"workflow_name"`
	CronExpr     string     `json:"cron_expr"`
	NextRunAt    *time.Time `json:"next_run_at"`
	LastFiredAt  *time.Time `json:"last_fired_at"`
	Enabled      bool       `json:"enabled"`
	CreatedAt    time.Time  `json:"created_at"`
}
