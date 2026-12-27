package api

import (
	"net/http"
	"strconv"
	"strings"

	"orbitflow/internal/auth"
)

func (s *Server) handleListAudit(w http.ResponseWriter, r *http.Request) {
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	p := principalFrom(r.Context())
	items, err := s.st.ListAudit(r.Context(), p.User.TenantID, limit)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeList(w, items)
}

// --- api keys ---

func (s *Server) handleListAPIKeys(w http.ResponseWriter, r *http.Request) {
	p := principalFrom(r.Context())
	items, err := s.st.ListAPIKeys(r.Context(), p.User.TenantID)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeList(w, items)
}

func (s *Server) handleCreateAPIKey(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Name string `json:"name"`
	}
	if !decodeBody(w, r, &body) {
		return
	}
	body.Name = strings.TrimSpace(body.Name)
	if body.Name == "" {
		writeError(w, http.StatusBadRequest, "name is required")
		return
	}
	key, prefix, hash, err := auth.GenerateAPIKey()
	if err != nil {
		s.fail(w, err)
		return
	}
	p := principalFrom(r.Context())
	created, err := s.st.CreateAPIKey(r.Context(), p.User.TenantID, p.User.ID, body.Name, prefix, hash)
	if err != nil {
		s.fail(w, err)
		return
	}
	s.audit(r, "api_key.create", "api_key", created.ID, created.Name+" ("+prefix+"…)")
	// The plaintext key is returned exactly once; only its hash is stored.
	writeJSON(w, http.StatusCreated, map[string]any{
		"id": created.ID, "name": created.Name, "prefix": created.Prefix,
		"key": key, "created_at": created.CreatedAt,
	})
}

func (s *Server) handleDeleteAPIKey(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	p := principalFrom(r.Context())
	if err := s.st.DeleteAPIKey(r.Context(), p.User.TenantID, id); err != nil {
		s.fail(w, err)
		return
	}
	s.audit(r, "api_key.delete", "api_key", id, "")
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}
