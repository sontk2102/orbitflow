// Package engine contains the scheduler loop, the worker loop and the
// built-in task handlers. Handlers are a fixed allow-list of safe
// operations — there is intentionally no shell/exec handler, so a workflow
// definition can never run arbitrary code on a worker.
package engine

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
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

func handleDelay(ctx context.Context, config json.RawMessage, _ int) (any, error) {
	var cfg struct {
		MS int `json:"ms"`
	}
	if err := parseConfig(config, &cfg); err != nil {
		return nil, err
	}
	if cfg.MS < 0 {
		cfg.MS = 0
	}
	if cfg.MS > 120000 {
		cfg.MS = 120000
	}
	select {
	case <-time.After(time.Duration(cfg.MS) * time.Millisecond):
		return map[string]any{"delayed_ms": cfg.MS}, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func handleComputeHash(ctx context.Context, config json.RawMessage, _ int) (any, error) {
	var cfg struct {
		Input      string `json:"input"`
		Iterations int    `json:"iterations"`
	}
	if err := parseConfig(config, &cfg); err != nil {
		return nil, err
	}
	if cfg.Iterations <= 0 {
		cfg.Iterations = 1000
	}
	if cfg.Iterations > 5_000_000 {
		cfg.Iterations = 5_000_000
	}
	start := time.Now()
	sum := sha256.Sum256([]byte(cfg.Input))
	for i := 1; i < cfg.Iterations; i++ {
		if i%20000 == 0 {
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			default:
			}
		}
		sum = sha256.Sum256(sum[:])
	}
	return map[string]any{
		"sha256":     hex.EncodeToString(sum[:]),
		"iterations": cfg.Iterations,
		"elapsed_ms": time.Since(start).Milliseconds(),
	}, nil
}

func handleTransformJSON(_ context.Context, config json.RawMessage, _ int) (any, error) {
	var cfg struct {
		Input json.RawMessage            `json:"input"`
		Pick  []string                   `json:"pick"`
		Set   map[string]json.RawMessage `json:"set"`
	}
	if err := parseConfig(config, &cfg); err != nil {
		return nil, err
	}
	result := map[string]json.RawMessage{}
	if len(cfg.Input) > 0 {
		var input map[string]json.RawMessage
		if err := json.Unmarshal(cfg.Input, &input); err != nil {
			// Non-object input passes through unless pick/set need an object.
			if len(cfg.Pick) == 0 && len(cfg.Set) == 0 {
				var v any
				_ = json.Unmarshal(cfg.Input, &v)
				return map[string]any{"result": v}, nil
			}
			return nil, fmt.Errorf("transform_json input must be a JSON object when pick/set are used")
		}
		if len(cfg.Pick) > 0 {
			for _, k := range cfg.Pick {
				if v, ok := input[k]; ok {
					result[k] = v
				}
			}
		} else {
			result = input
		}
	}
	for k, v := range cfg.Set {
		result[k] = v
	}
	return map[string]any{"result": result}, nil
}

func handleFlaky(_ context.Context, config json.RawMessage, attempt int) (any, error) {
	var cfg struct {
		FailTimes int `json:"fail_times"`
	}
	if err := parseConfig(config, &cfg); err != nil {
		return nil, err
	}
	if cfg.FailTimes < 0 {
		cfg.FailTimes = 0
	}
	if attempt <= cfg.FailTimes {
		return nil, fmt.Errorf("flaky failure on attempt %d (will succeed after %d failures)", attempt, cfg.FailTimes)
	}
	return map[string]any{"recovered_on_attempt": attempt, "fail_times": cfg.FailTimes}, nil
}

func handleAlwaysFail(_ context.Context, config json.RawMessage, attempt int) (any, error) {
	var cfg struct {
		Message string `json:"message"`
	}
	_ = parseConfig(config, &cfg)
	if cfg.Message == "" {
		cfg.Message = "always_fail handler"
	}
	return nil, fmt.Errorf("%s (attempt %d)", cfg.Message, attempt)
}

func handleEcho(_ context.Context, config json.RawMessage, attempt int) (any, error) {
	var cfg struct {
		Message string `json:"message"`
	}
	_ = parseConfig(config, &cfg)
	return map[string]any{"message": cfg.Message, "attempt": attempt}, nil
}

func handleWebhookMock(_ context.Context, config json.RawMessage, _ int) (any, error) {
	var cfg struct {
		Payload json.RawMessage `json:"payload"`
		URL     string          `json:"url"`
	}
	_ = parseConfig(config, &cfg)
	var payload any
	if len(cfg.Payload) > 0 {
		_ = json.Unmarshal(cfg.Payload, &payload)
	}
	// Simulated delivery: no network call is made, ever.
	return map[string]any{
		"delivered":    true,
		"mock":         true,
		"url":          cfg.URL,
		"payload":      payload,
		"delivered_at": time.Now().UTC().Format(time.RFC3339),
	}, nil
}

func handleHTTPProbe(ctx context.Context, config json.RawMessage, _ int) (any, error) {
	var cfg struct {
		URL string `json:"url"`
	}
	if err := parseConfig(config, &cfg); err != nil {
		return nil, err
	}
	if strings.TrimSpace(cfg.URL) == "" {
		return nil, fmt.Errorf("http_probe requires config.url")
	}
	u, _, err := ValidateProbeURL(ctx, cfg.URL, defaultResolver)
	if err != nil {
		return nil, err
	}
	transport := &http.Transport{
		DialContext:           guardedDialContext(defaultResolver),
		TLSClientConfig:       &tls.Config{MinVersion: tls.VersionTLS12},
		ResponseHeaderTimeout: 5 * time.Second,
		DisableKeepAlives:     true,
	}
	client := &http.Client{
		Transport: transport,
		Timeout:   5 * time.Second,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 3 {
				return fmt.Errorf("too many redirects")
			}
			// Re-validate every hop; the guarded dialer also re-checks
			// at connect time, so a redirect to a private IP is blocked
			// twice.
			if _, _, err := ValidateProbeURL(req.Context(), req.URL.String(), defaultResolver); err != nil {
				return fmt.Errorf("redirect blocked: %w", err)
			}
			return nil
		},
	}
	reqCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "OrbitFlow-Probe/1.0")
	start := time.Now()
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("probe failed: %w", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 64*1024))
	preview := string(body)
	if len(preview) > 1024 {
		preview = preview[:1024]
	}
	out := map[string]any{
		"url":          u.String(),
		"final_url":    resp.Request.URL.String(),
		"status_code":  resp.StatusCode,
		"latency_ms":   time.Since(start).Milliseconds(),
		"body_preview": preview,
	}
	if resp.StatusCode >= 400 {
		return out, fmt.Errorf("probe got HTTP %d", resp.StatusCode)
	}
	return out, nil
}
