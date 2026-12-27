package engine

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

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
