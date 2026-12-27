package store

import (
	"encoding/json"
	"time"
)

// JSON shapes below are the API contract shared with the frontend.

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

type Run struct {
	ID            string     `json:"id"`
	WorkflowID    string     `json:"workflow_id"`
	WorkflowName  string     `json:"workflow_name"`
	Status        string     `json:"status"`
	TriggerSource string     `json:"trigger_source"`
	CreatedAt     time.Time  `json:"created_at"`
	StartedAt     *time.Time `json:"started_at"`
	FinishedAt    *time.Time `json:"finished_at"`

	TenantID   string          `json:"-"`
	Definition json.RawMessage `json:"-"`
}

type Task struct {
	ID             string          `json:"id"`
	RunID          string          `json:"run_id"`
	NodeID         string          `json:"node_id"`
	Type           string          `json:"type"`
	Label          string          `json:"label"`
	Status         string          `json:"status"`
	Attempt        int             `json:"attempt"`
	MaxAttempts    int             `json:"max_attempts"`
	Priority       int             `json:"priority"`
	DependsOn      []string        `json:"depends_on"`
	Config         json.RawMessage `json:"config"`
	AvailableAt    time.Time       `json:"available_at"`
	LeaseOwner     *string         `json:"lease_owner"`
	LeaseExpiresAt *time.Time      `json:"lease_expires_at"`
	FencingToken   int64           `json:"fencing_token"`
	StartedAt      *time.Time      `json:"started_at"`
	FinishedAt     *time.Time      `json:"finished_at"`
	Output         json.RawMessage `json:"output"`
	Error          *string         `json:"error"`

	TenantID       string `json:"-"`
	TimeoutSeconds int    `json:"-"`
	WorkflowName   string `json:"workflow_name,omitempty"` // DLQ listing only
}

type TaskLog struct {
	ID        int64     `json:"id"`
	TaskID    string    `json:"task_id"`
	Level     string    `json:"level"`
	Message   string    `json:"message"`
	CreatedAt time.Time `json:"created_at"`
}

type RunDetail struct {
	Run        Run             `json:"run"`
	Definition json.RawMessage `json:"definition"`
	Tasks      []Task          `json:"tasks"`
	Logs       []TaskLog       `json:"logs"`
}

type Worker struct {
	ID              string    `json:"id"`
	Name            string    `json:"name"`
	Hostname        string    `json:"hostname"`
	Status          string    `json:"status"`
	Concurrency     int       `json:"concurrency"`
	RunningTasks    int       `json:"running_tasks"`
	LastHeartbeatAt time.Time `json:"last_heartbeat_at"`
	StartedAt       time.Time `json:"started_at"`
}

type AuditEntry struct {
	ID        int64     `json:"id"`
	Actor     string    `json:"actor"`
	Action    string    `json:"action"`
	Entity    string    `json:"entity"`
	EntityID  string    `json:"entity_id"`
	Detail    string    `json:"detail"`
	CreatedAt time.Time `json:"created_at"`
}

type APIKey struct {
	ID         string     `json:"id"`
	Name       string     `json:"name"`
	Prefix     string     `json:"prefix"`
	CreatedAt  time.Time  `json:"created_at"`
	LastUsedAt *time.Time `json:"last_used_at"`
}

type OverviewCounts struct {
	Workflows     int `json:"workflows"`
	RunsTotal     int `json:"runs_total"`
	RunsRunning   int `json:"runs_running"`
	RunsSucceeded int `json:"runs_succeeded"`
	RunsFailed    int `json:"runs_failed"`
	TasksReady    int `json:"tasks_ready"`
	TasksRunning  int `json:"tasks_running"`
	DLQ           int `json:"dlq"`
	WorkersOnline int `json:"workers_online"`
	WorkersTotal  int `json:"workers_total"`
}

type SeriesPoint struct {
	Hour      string `json:"hour"`
	Succeeded int    `json:"succeeded"`
	Failed    int    `json:"failed"`
}

type QueueCount struct {
	Status string `json:"status"`
	Count  int    `json:"count"`
}

type Overview struct {
	Counts         OverviewCounts `json:"counts"`
	SuccessRate    float64        `json:"success_rate"`
	AvgRunSeconds  float64        `json:"avg_run_seconds"`
	Series         []SeriesPoint  `json:"series"`
	RecentFailures []Run          `json:"recent_failures"`
	Queue          []QueueCount   `json:"queue"`
}
