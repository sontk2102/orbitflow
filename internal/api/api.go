// Package api exposes the HTTP contract consumed by the frontend.
// Auth: Bearer JWT or X-API-Key. Tenant scope always comes from the
// authenticated principal, never from request input.
package api

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"

	"orbitflow/internal/auth"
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

func (s *Server) recover(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if rec := recover(); rec != nil {
				s.log.Error("panic in handler", "path", r.URL.Path, "panic", rec)
				writeError(w, http.StatusInternalServerError, "internal error")
			}
		}()
		next.ServeHTTP(w, r)
	})
}

var allowedOrigins = map[string]bool{
	"http://localhost:5173": true,
	"http://127.0.0.1:5173": true,
	"http://localhost:4173": true,
	"http://127.0.0.1:4173": true,
}

func (s *Server) cors(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if origin := r.Header.Get("Origin"); allowedOrigins[origin] {
			w.Header().Set("Access-Control-Allow-Origin", origin)
			w.Header().Set("Vary", "Origin")
			w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE, OPTIONS")
			w.Header().Set("Access-Control-Allow-Headers", "Authorization, Content-Type, Idempotency-Key, X-API-Key")
			w.Header().Set("Access-Control-Max-Age", "600")
		}
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// authenticate resolves JWT or API key to a principal.
func (s *Server) authenticate(r *http.Request) (principal, error) {
	if key := strings.TrimSpace(r.Header.Get("X-API-Key")); key != "" {
		user, keyName, err := s.st.AuthenticateAPIKey(r.Context(), auth.HashAPIKey(key))
		if err != nil {
			return principal{}, errors.New("invalid api key")
		}
		return principal{User: user, Actor: "api-key:" + keyName}, nil
	}
	token := ""
	if h := r.Header.Get("Authorization"); strings.HasPrefix(h, "Bearer ") {
		token = strings.TrimSpace(strings.TrimPrefix(h, "Bearer "))
	}
	if token == "" {
		token = r.URL.Query().Get("token") // SSE: EventSource cannot set headers
	}
	if token == "" {
		return principal{}, errors.New("missing credentials")
	}
	claims, err := auth.Verify(s.cfg.JWTSecret, token)
	if err != nil {
		return principal{}, err
	}
	user, err := s.st.GetUserByID(r.Context(), claims.Subject)
	if err != nil {
		return principal{}, errors.New("user no longer exists")
	}
	// Trust the DB row for tenant/role, not stale token claims.
	return principal{User: user, Actor: user.Email}, nil
}

func (s *Server) requireAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p, err := s.authenticate(r)
		if err != nil {
			writeError(w, http.StatusUnauthorized, "unauthorized")
			return
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), ctxKey{}, p)))
	})
}

// --- helpers ---

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

func writeList[T any](w http.ResponseWriter, items []T) {
	if items == nil {
		items = []T{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func decodeBody(w http.ResponseWriter, r *http.Request, dst any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	dec := json.NewDecoder(r.Body)
	if err := dec.Decode(dst); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return false
	}
	return true
}

// decodeOptionalBody tolerates an empty body (e.g. trigger with only a
// header idempotency key).
func decodeOptionalBody(r *http.Request, dst any) {
	if r.Body == nil || r.ContentLength == 0 {
		return
	}
	_ = json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(dst)
}

var uuidRe = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

// pathID validates a UUID path parameter; invalid ids are simply not found
// (and never reach Postgres as a failing ::uuid cast).
func pathID(w http.ResponseWriter, r *http.Request, name string) (string, bool) {
	id := r.PathValue(name)
	if !uuidRe.MatchString(id) {
		writeError(w, http.StatusNotFound, "not found")
		return "", false
	}
	return id, true
}

func (s *Server) fail(w http.ResponseWriter, err error) {
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "not found")
		return
	}
	if errors.Is(err, store.ErrRunCancelled) {
		writeError(w, http.StatusConflict, "run is cancelled")
		return
	}
	s.log.Error("request failed", "err", err)
	writeError(w, http.StatusInternalServerError, "internal error")
}

func (s *Server) audit(r *http.Request, action, entity, entityID, detail string) {
	p := principalFrom(r.Context())
	s.st.Audit(r.Context(), p.User.TenantID, p.Actor, action, entity, entityID, detail)
}
