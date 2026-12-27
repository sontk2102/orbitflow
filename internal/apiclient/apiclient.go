// Package apiclient is a tiny HTTP client for the OrbitFlow API, shared by
// the loadtest and chaos tools. It only talks to the public REST API, the
// same surface the dashboard uses, so measurements include auth, tenant
// scoping and JSON encoding — not just raw SQL.
package apiclient

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"
)

type Client struct {
	Base  string
	Token string
	HTTP  *http.Client
}

func New(base string) *Client {
	return &Client{
		Base: strings.TrimRight(base, "/"),
		HTTP: &http.Client{
			Timeout: 30 * time.Second,
			Transport: &http.Transport{
				MaxIdleConns:        128,
				MaxIdleConnsPerHost: 128,
			},
		},
	}
}

// Credentials resolves email/password from flags, falling back to
// ORBITFLOW_EMAIL / ORBITFLOW_PASSWORD so scripts never hardcode secrets.
func Credentials(email, password string) (string, string, error) {
	if email == "" {
		email = os.Getenv("ORBITFLOW_EMAIL")
	}
	if email == "" {
		email = "demo@orbitflow.local"
	}
	if password == "" {
		password = os.Getenv("ORBITFLOW_PASSWORD")
	}
	if password == "" {
		return "", "", fmt.Errorf("thiếu mật khẩu: truyền -password hoặc đặt ORBITFLOW_PASSWORD (tài khoản demo local xem README)")
	}
	return email, password, nil
}

func (c *Client) Login(email, password string) error {
	var out struct {
		Token string `json:"token"`
	}
	status, err := c.DoJSON(http.MethodPost, "/api/auth/login",
		map[string]string{"email": email, "password": password}, nil, &out)
	if err != nil {
		return err
	}
	if status != http.StatusOK || out.Token == "" {
		return fmt.Errorf("login failed: HTTP %d", status)
	}
	c.Token = out.Token
	return nil
}

// DoJSON performs one request and decodes the JSON response into out
// (when non-nil). It returns the HTTP status even on API errors so
// callers can count 201 vs 200 (idempotent trigger) themselves.
func (c *Client) DoJSON(method, path string, body any, headers map[string]string, out any) (int, error) {
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return 0, err
		}
		reader = bytes.NewReader(raw)
	}
	req, err := http.NewRequest(method, c.Base+path, reader)
	if err != nil {
		return 0, err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.Token != "" {
		req.Header.Set("Authorization", "Bearer "+c.Token)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return resp.StatusCode, err
	}
	if out != nil && len(raw) > 0 {
		if err := json.Unmarshal(raw, out); err != nil {
			return resp.StatusCode, fmt.Errorf("decode %s %s: %w (body: %.200s)", method, path, err, raw)
		}
	}
	return resp.StatusCode, nil
}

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

// Node builds one workflow definition node in the API's JSON shape.
func Node(id, typ string, config map[string]any, dependsOn []string, maxAttempts, timeoutSeconds int) map[string]any {
	if dependsOn == nil {
		dependsOn = []string{}
	}
	return map[string]any{
		"id": id, "type": typ, "label": id, "config": config,
		"depends_on": dependsOn, "max_attempts": maxAttempts,
		"timeout_seconds": timeoutSeconds, "priority": 5,
	}
}

func (c *Client) CreateWorkflow(name string, nodes []map[string]any) (Workflow, error) {
	var wf Workflow
	status, err := c.DoJSON(http.MethodPost, "/api/workflows", map[string]any{
		"name": name, "description": "created by loadtest/chaos tool",
		"definition": map[string]any{"nodes": nodes},
	}, nil, &wf)
	if err != nil {
		return wf, err
	}
	if status != http.StatusCreated {
		return wf, fmt.Errorf("create workflow: HTTP %d", status)
	}
	return wf, nil
}

func (c *Client) Trigger(workflowID, idempotencyKey string) (Run, int, error) {
	var run Run
	headers := map[string]string{}
	if idempotencyKey != "" {
		headers["Idempotency-Key"] = idempotencyKey
	}
	status, err := c.DoJSON(http.MethodPost,
		"/api/workflows/"+workflowID+"/trigger", map[string]any{}, headers, &run)
	return run, status, err
}

func (c *Client) ListRuns(workflowID string, limit int) ([]Run, error) {
	var out struct {
		Items []Run `json:"items"`
	}
	path := fmt.Sprintf("/api/runs?workflow_id=%s&limit=%d", workflowID, limit)
	status, err := c.DoJSON(http.MethodGet, path, nil, nil, &out)
	if err != nil {
		return nil, err
	}
	if status != http.StatusOK {
		return nil, fmt.Errorf("list runs: HTTP %d", status)
	}
	return out.Items, nil
}

func (c *Client) GetRunDetail(runID string) (RunDetail, error) {
	var detail RunDetail
	status, err := c.DoJSON(http.MethodGet, "/api/runs/"+runID, nil, nil, &detail)
	if err != nil {
		return detail, err
	}
	if status != http.StatusOK {
		return detail, fmt.Errorf("get run: HTTP %d", status)
	}
	return detail, nil
}
