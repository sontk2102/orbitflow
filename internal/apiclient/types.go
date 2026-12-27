package apiclient

import "time"

type Workflow struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type Run struct {
	ID         string     `json:"id"`
	WorkflowID string     `json:"workflow_id"`
	Status     string     `json:"status"`
	CreatedAt  time.Time  `json:"created_at"`
	StartedAt  *time.Time `json:"started_at"`
	FinishedAt *time.Time `json:"finished_at"`
}

type Task struct {
	ID             string     `json:"id"`
	NodeID         string     `json:"node_id"`
	Type           string     `json:"type"`
	Status         string     `json:"status"`
	Attempt        int        `json:"attempt"`
	MaxAttempts    int        `json:"max_attempts"`
	LeaseOwner     *string    `json:"lease_owner"`
	LeaseExpiresAt *time.Time `json:"lease_expires_at"`
	FencingToken   int64      `json:"fencing_token"`
	StartedAt      *time.Time `json:"started_at"`
	FinishedAt     *time.Time `json:"finished_at"`
	Error          *string    `json:"error"`
}

type TaskLog struct {
	TaskID  string `json:"task_id"`
	Level   string `json:"level"`
	Message string `json:"message"`
}

type RunDetail struct {
	Run   Run       `json:"run"`
	Tasks []Task    `json:"tasks"`
	Logs  []TaskLog `json:"logs"`
}

type Schedule struct {
	ID          string     `json:"id"`
	WorkflowID  string     `json:"workflow_id"`
	CronExpr    string     `json:"cron_expr"`
	Enabled     bool       `json:"enabled"`
	NextRunAt   *time.Time `json:"next_run_at"`
	LastFiredAt *time.Time `json:"last_fired_at"`
}
