// Package engine contains the scheduler loop, the worker loop and the
// built-in task handlers. Handlers are a fixed allow-list of safe
// operations — there is intentionally no shell/exec handler, so a workflow
// definition can never run arbitrary code on a worker.
package engine

import (
	"context"
	"encoding/json"
	"fmt"
)

// Handler executes one task attempt. attempt is 1-based. The returned
// value is stored as the task output JSON.
type Handler func(ctx context.Context, config json.RawMessage, attempt int) (any, error)

var handlers = map[string]Handler{
	"delay":          handleDelay,
	"compute_hash":   handleComputeHash,
	"transform_json": handleTransformJSON,
	"flaky":          handleFlaky,
	"always_fail":    handleAlwaysFail,
	"http_probe":     handleHTTPProbe,
	"webhook_mock":   handleWebhookMock,
	"echo":           handleEcho,
}

// Execute dispatches by task type.
func Execute(ctx context.Context, taskType string, config json.RawMessage, attempt int) (any, error) {
	h, ok := handlers[taskType]
	if !ok {
		return nil, fmt.Errorf("unknown task type %q", taskType)
	}
	return h(ctx, config, attempt)
}

func parseConfig(config json.RawMessage, dst any) error {
	if len(config) == 0 {
		return nil
	}
	if err := json.Unmarshal(config, dst); err != nil {
		return fmt.Errorf("invalid config: %w", err)
	}
	return nil
}
