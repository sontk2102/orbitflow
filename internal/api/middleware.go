package api

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"orbitflow/internal/auth"
)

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
