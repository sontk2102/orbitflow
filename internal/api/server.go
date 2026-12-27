// Package api exposes the HTTP contract consumed by the frontend.
// Auth: Bearer JWT or X-API-Key. Tenant scope always comes from the
// authenticated principal, never from request input.
package api

import (
	"context"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"orbitflow/internal/config"
	"orbitflow/internal/store"
)

type Server struct {
	st        *store.Store
	cfg       config.Config
	log       *slog.Logger
	startedAt time.Time

	loginMu    sync.Mutex
	loginFails map[string][]time.Time
}

func New(st *store.Store, cfg config.Config, log *slog.Logger) *Server {
	return &Server{st: st, cfg: cfg, log: log, startedAt: time.Now(),
		loginFails: make(map[string][]time.Time)}
}

type principal struct {
	User  store.User
	Actor string // audit actor: email, or "api-key:<name>"
}

type ctxKey struct{}

func principalFrom(ctx context.Context) principal {
	p, _ := ctx.Value(ctxKey{}).(principal)
	return p
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", s.handleHealthz)
	mux.HandleFunc("GET /metrics", s.handleMetrics)
	mux.HandleFunc("POST /api/auth/login", s.handleLogin)
	mux.HandleFunc("GET /api/events", s.handleEvents) // auth inside (query token)

	auth := s.requireAuth
	mux.Handle("GET /api/me", auth(http.HandlerFunc(s.handleMe)))
	mux.Handle("GET /api/overview", auth(http.HandlerFunc(s.handleOverview)))
	mux.Handle("GET /api/workflows", auth(http.HandlerFunc(s.handleListWorkflows)))
	mux.Handle("POST /api/workflows", auth(http.HandlerFunc(s.handleCreateWorkflow)))
	mux.Handle("GET /api/workflows/{id}", auth(http.HandlerFunc(s.handleGetWorkflow)))
	mux.Handle("PUT /api/workflows/{id}", auth(http.HandlerFunc(s.handleUpdateWorkflow)))
	mux.Handle("DELETE /api/workflows/{id}", auth(http.HandlerFunc(s.handleDeleteWorkflow)))
	mux.Handle("POST /api/workflows/{id}/trigger", auth(http.HandlerFunc(s.handleTrigger)))
	mux.Handle("GET /api/schedules", auth(http.HandlerFunc(s.handleListSchedules)))
	mux.Handle("POST /api/schedules", auth(http.HandlerFunc(s.handleCreateSchedule)))
	mux.Handle("PATCH /api/schedules/{id}", auth(http.HandlerFunc(s.handleUpdateSchedule)))
	mux.Handle("DELETE /api/schedules/{id}", auth(http.HandlerFunc(s.handleDeleteSchedule)))
	mux.Handle("GET /api/runs", auth(http.HandlerFunc(s.handleListRuns)))
	mux.Handle("GET /api/runs/{id}", auth(http.HandlerFunc(s.handleGetRun)))
	mux.Handle("POST /api/runs/{id}/cancel", auth(http.HandlerFunc(s.handleCancelRun)))
	mux.Handle("POST /api/runs/{id}/retry-failed", auth(http.HandlerFunc(s.handleRetryFailed)))
	mux.Handle("GET /api/workers", auth(http.HandlerFunc(s.handleListWorkers)))
	mux.Handle("GET /api/dlq", auth(http.HandlerFunc(s.handleListDLQ)))
	mux.Handle("POST /api/dlq/{taskId}/replay", auth(http.HandlerFunc(s.handleReplayTask)))
	mux.Handle("POST /api/dlq/{taskId}/discard", auth(http.HandlerFunc(s.handleDiscardTask)))
	mux.Handle("POST /api/tasks/{id}/retry", auth(http.HandlerFunc(s.handleReplayTask)))
	mux.Handle("GET /api/audit", auth(http.HandlerFunc(s.handleListAudit)))
	mux.Handle("GET /api/api-keys", auth(http.HandlerFunc(s.handleListAPIKeys)))
	mux.Handle("POST /api/api-keys", auth(http.HandlerFunc(s.handleCreateAPIKey)))
	mux.Handle("DELETE /api/api-keys/{id}", auth(http.HandlerFunc(s.handleDeleteAPIKey)))

	return s.cors(s.recover(mux))
}
