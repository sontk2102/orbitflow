// Package domain holds the pure, storage-independent core of OrbitFlow:
// workflow definitions, DAG validation, cron expressions, retry backoff and
// the fencing rule. Everything here is unit-testable without a database.
package domain

import (
	"encoding/json"
	"regexp"
)

// Task / run statuses (kept as plain strings; they are part of the API).
const (
	TaskPending    = "pending"
	TaskReady      = "ready"
	TaskRunning    = "running"
	TaskRetryWait  = "retry_wait"
	TaskSucceeded  = "succeeded"
	TaskDeadLetter = "dead_letter"
	TaskSkipped    = "skipped"
	TaskCancelled  = "cancelled"
	TaskDiscarded  = "discarded"

	RunPending   = "pending"
	RunRunning   = "running"
	RunSucceeded = "succeeded"
	RunFailed    = "failed"
	RunCancelled = "cancelled"
)

// Node is one step of a workflow DAG.
type Node struct {
	ID             string          `json:"id"`
	Type           string          `json:"type"`
	Label          string          `json:"label"`
	Config         json.RawMessage `json:"config"`
	DependsOn      []string        `json:"depends_on"`
	MaxAttempts    int             `json:"max_attempts"`
	TimeoutSeconds int             `json:"timeout_seconds"`
	Priority       int             `json:"priority"`
}

// Definition is the JSON document stored on a workflow (and snapshotted
// onto every run, so editing a workflow never rewrites history).
type Definition struct {
	Nodes []Node `json:"nodes"`
}

// HandlerTypes is the allow-list of task types a worker will execute.
// There is deliberately no shell/exec handler.
var HandlerTypes = map[string]bool{
	"delay":          true,
	"compute_hash":   true,
	"transform_json": true,
	"flaky":          true,
	"always_fail":    true,
	"http_probe":     true,
	"webhook_mock":   true,
	"echo":           true,
}

var nodeIDRe = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

const (
	MaxNodes        = 100
	DefaultAttempts = 3
	MaxAttemptsCap  = 10
	DefaultTimeout  = 30
	MaxTimeoutCap   = 3600
)
