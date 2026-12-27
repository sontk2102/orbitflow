package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"orbitflow/internal/domain"
)

type workflowBody struct {
	Name        string            `json:"name"`
	Description string            `json:"description"`
	Definition  domain.Definition `json:"definition"`
}

func (b *workflowBody) normalized() (json.RawMessage, error) {
	b.Name = strings.TrimSpace(b.Name)
	if b.Name == "" {
		return nil, fmt.Errorf("name is required")
	}
	if len(b.Name) > 200 {
		return nil, fmt.Errorf("name is too long")
	}
	def, err := domain.ValidateDefinition(b.Definition)
	if err != nil {
		return nil, err
	}
	return json.Marshal(def)
}

func (s *Server) handleListWorkflows(w http.ResponseWriter, r *http.Request) {
	p := principalFrom(r.Context())
	items, err := s.st.ListWorkflows(r.Context(), p.User.TenantID)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeList(w, items)
}

func (s *Server) handleCreateWorkflow(w http.ResponseWriter, r *http.Request) {
	var body workflowBody
	if !decodeBody(w, r, &body) {
		return
	}
	raw, err := body.normalized()
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	p := principalFrom(r.Context())
	wf, err := s.st.CreateWorkflow(r.Context(), p.User.TenantID, body.Name, body.Description, raw)
	if err != nil {
		s.fail(w, err)
		return
	}
	s.audit(r, "workflow.create", "workflow", wf.ID, wf.Name)
	writeJSON(w, http.StatusCreated, wf)
}

func (s *Server) handleGetWorkflow(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	p := principalFrom(r.Context())
	wf, err := s.st.GetWorkflow(r.Context(), p.User.TenantID, id)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, wf)
}

func (s *Server) handleUpdateWorkflow(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	var body workflowBody
	if !decodeBody(w, r, &body) {
		return
	}
	raw, err := body.normalized()
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	p := principalFrom(r.Context())
	wf, err := s.st.UpdateWorkflow(r.Context(), p.User.TenantID, id, body.Name, body.Description, raw)
	if err != nil {
		s.fail(w, err)
		return
	}
	s.audit(r, "workflow.update", "workflow", wf.ID, fmt.Sprintf("%s (version %d)", wf.Name, wf.Version))
	writeJSON(w, http.StatusOK, wf)
}

func (s *Server) handleDeleteWorkflow(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	p := principalFrom(r.Context())
	if err := s.st.DeleteWorkflow(r.Context(), p.User.TenantID, id); err != nil {
		s.fail(w, err)
		return
	}
	s.audit(r, "workflow.delete", "workflow", id, "")
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleTrigger(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	var body struct {
		IdempotencyKey string `json:"idempotency_key"`
	}
	decodeOptionalBody(r, &body)
	key := strings.TrimSpace(r.Header.Get("Idempotency-Key"))
	if key == "" {
		key = strings.TrimSpace(body.IdempotencyKey)
	}
	var keyPtr *string
	if key != "" {
		if len(key) > 200 {
			writeError(w, http.StatusBadRequest, "idempotency key too long")
			return
		}
		keyPtr = &key
	}
	p := principalFrom(r.Context())
	source := "manual"
	if strings.HasPrefix(p.Actor, "api-key:") {
		source = "api"
	}
	run, created, err := s.st.TriggerRun(r.Context(), p.User.TenantID, id, source, keyPtr)
	if err != nil {
		s.fail(w, err)
		return
	}
	if created {
		s.audit(r, "workflow.trigger", "run", run.ID, run.WorkflowName)
		writeJSON(w, http.StatusCreated, run)
	} else {
		// Duplicate idempotency key: return the original run.
		writeJSON(w, http.StatusOK, run)
	}
}

// --- schedules ---
