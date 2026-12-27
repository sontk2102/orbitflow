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
