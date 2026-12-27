package store

import (
	"encoding/json"
	"time"
)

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
