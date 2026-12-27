package engine

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"time"
)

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
