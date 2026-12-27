// Package config loads runtime configuration from environment variables.
package config

import (
	"os"
	"strconv"
	"time"
)

type Config struct {
	DatabaseURL       string
	APIAddr           string
	JWTSecret         string
	WorkerConcurrency int
	WorkerName        string
	SchedulerInterval time.Duration
	LeaseDuration     time.Duration
}

func env(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

func envInt(key string, def int) int {
	if v := os.Getenv(key); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			return n
		}
	}
	return def
}

func Load() Config {
	host, _ := os.Hostname()
	if host == "" {
		host = "worker"
	}
	return Config{
		DatabaseURL: env("DATABASE_URL",
			"postgres://orbitflow:orbitflow@localhost:5432/orbitflow?sslmode=disable"),
		APIAddr: env("API_ADDR", ":8080"),
		// Dev-only default so the demo runs out of the box; override in any
		// real deployment. This is intentionally obvious, not a real secret.
		JWTSecret:         env("JWT_SECRET", "orbitflow-dev-secret-change-me"),
		WorkerConcurrency: envInt("WORKER_CONCURRENCY", 4),
		WorkerName:        env("WORKER_NAME", host),
		SchedulerInterval: time.Duration(envInt("SCHEDULER_INTERVAL_MS", 1000)) * time.Millisecond,
		LeaseDuration:     time.Duration(envInt("LEASE_SECONDS", 30)) * time.Second,
	}
}
