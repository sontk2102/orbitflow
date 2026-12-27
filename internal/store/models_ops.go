package store

import "time"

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
