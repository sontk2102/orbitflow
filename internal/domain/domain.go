// Package domain holds the pure, storage-independent core of OrbitFlow:
// workflow definitions, DAG validation, cron expressions, retry backoff and
// the fencing rule. Everything here is unit-testable without a database.
package domain

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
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

// ValidateDefinition checks a definition and returns a normalized copy
// (defaults filled in, empty slices instead of nulls). It rejects duplicate
// node ids, unknown/self dependencies, unknown handler types, out-of-range
// retry/timeout settings and dependency cycles.
func ValidateDefinition(def Definition) (Definition, error) {
	if len(def.Nodes) == 0 {
		return def, fmt.Errorf("workflow must have at least one node")
	}
	if len(def.Nodes) > MaxNodes {
		return def, fmt.Errorf("workflow has too many nodes (max %d)", MaxNodes)
	}
	seen := make(map[string]bool, len(def.Nodes))
	for i := range def.Nodes {
		n := &def.Nodes[i]
		n.ID = strings.TrimSpace(n.ID)
		n.Type = strings.TrimSpace(n.Type)
		if !nodeIDRe.MatchString(n.ID) {
			return def, fmt.Errorf("node id %q is invalid (letters, digits, _ and -, max 64 chars)", n.ID)
		}
		if seen[n.ID] {
			return def, fmt.Errorf("duplicate node id %q", n.ID)
		}
		seen[n.ID] = true
		if !HandlerTypes[n.Type] {
			return def, fmt.Errorf("node %q has unknown type %q", n.ID, n.Type)
		}
		if n.Label == "" {
			n.Label = n.ID
		}
		if len(n.Config) == 0 || string(n.Config) == "null" {
			n.Config = json.RawMessage(`{}`)
		}
		var cfg map[string]json.RawMessage
		if err := json.Unmarshal(n.Config, &cfg); err != nil {
			return def, fmt.Errorf("node %q config must be a JSON object", n.ID)
		}
		if n.MaxAttempts == 0 {
			n.MaxAttempts = DefaultAttempts
		}
		if n.MaxAttempts < 1 || n.MaxAttempts > MaxAttemptsCap {
			return def, fmt.Errorf("node %q max_attempts must be 1..%d", n.ID, MaxAttemptsCap)
		}
		if n.TimeoutSeconds == 0 {
			n.TimeoutSeconds = DefaultTimeout
		}
		if n.TimeoutSeconds < 1 || n.TimeoutSeconds > MaxTimeoutCap {
			return def, fmt.Errorf("node %q timeout_seconds must be 1..%d", n.ID, MaxTimeoutCap)
		}
		if n.Priority < -100 || n.Priority > 100 {
			return def, fmt.Errorf("node %q priority must be -100..100", n.ID)
		}
		if n.DependsOn == nil {
			n.DependsOn = []string{}
		}
		depSeen := make(map[string]bool)
		for _, d := range n.DependsOn {
			if d == n.ID {
				return def, fmt.Errorf("node %q cannot depend on itself", n.ID)
			}
			if depSeen[d] {
				return def, fmt.Errorf("node %q lists dependency %q twice", n.ID, d)
			}
			depSeen[d] = true
		}
	}
	for _, n := range def.Nodes {
		for _, d := range n.DependsOn {
			if !seen[d] {
				return def, fmt.Errorf("node %q depends on unknown node %q", n.ID, d)
			}
		}
	}
	if err := checkAcyclic(def); err != nil {
		return def, err
	}
	return def, nil
}

// checkAcyclic runs Kahn's algorithm; leftover nodes mean a cycle.
func checkAcyclic(def Definition) error {
	indeg := make(map[string]int, len(def.Nodes))
	children := make(map[string][]string)
	for _, n := range def.Nodes {
		indeg[n.ID] = len(n.DependsOn)
		for _, d := range n.DependsOn {
			children[d] = append(children[d], n.ID)
		}
	}
	queue := make([]string, 0)
	for id, d := range indeg {
		if d == 0 {
			queue = append(queue, id)
		}
	}
	done := 0
	for len(queue) > 0 {
		id := queue[0]
		queue = queue[1:]
		done++
		for _, c := range children[id] {
			indeg[c]--
			if indeg[c] == 0 {
				queue = append(queue, c)
			}
		}
	}
	if done != len(def.Nodes) {
		return fmt.Errorf("workflow definition contains a dependency cycle")
	}
	return nil
}
