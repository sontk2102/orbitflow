package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"time"
)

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
