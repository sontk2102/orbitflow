package apiclient

import (
	"fmt"
	"net/http"
)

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
