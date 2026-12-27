package api

import (
	"net"
	"net/http"
	"strings"
	"time"

	"golang.org/x/crypto/bcrypt"

	"orbitflow/internal/auth"
)

func (s *Server) loginRateLimited(key string) bool {
	s.loginMu.Lock()
	defer s.loginMu.Unlock()
	cutoff := time.Now().Add(-5 * time.Minute)
	kept := s.loginFails[key][:0]
	for _, t := range s.loginFails[key] {
		if t.After(cutoff) {
			kept = append(kept, t)
		}
	}
	s.loginFails[key] = kept
	return len(kept) >= 10
}

func (s *Server) recordLoginFail(key string) {
	s.loginMu.Lock()
	defer s.loginMu.Unlock()
	s.loginFails[key] = append(s.loginFails[key], time.Now())
}

func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Email    string `json:"email"`
		Password string `json:"password"`
	}
	if !decodeBody(w, r, &body) {
		return
	}
	body.Email = strings.ToLower(strings.TrimSpace(body.Email))
	ip, _, _ := net.SplitHostPort(r.RemoteAddr)
	rateKey := ip + "|" + body.Email
	if s.loginRateLimited(rateKey) {
		writeError(w, http.StatusTooManyRequests, "too many failed login attempts, try again later")
		return
	}
	user, err := s.st.GetUserByEmail(r.Context(), body.Email)
	if err != nil || bcrypt.CompareHashAndPassword([]byte(user.PasswordHash), []byte(body.Password)) != nil {
		s.recordLoginFail(rateKey)
		writeError(w, http.StatusUnauthorized, "invalid email or password")
		return
	}
	token, err := auth.Issue(s.cfg.JWTSecret, auth.Claims{
		Subject: user.ID, Email: user.Email, Name: user.Name,
		TenantID: user.TenantID, Role: user.Role,
	}, 24*time.Hour)
	if err != nil {
		s.fail(w, err)
		return
	}
	s.st.Audit(r.Context(), user.TenantID, user.Email, "auth.login", "user", user.ID, "")
	writeJSON(w, http.StatusOK, map[string]any{"token": token, "user": user})
}

func (s *Server) handleMe(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, principalFrom(r.Context()).User)
}
