package api

import (
	"fmt"
	"net/http"
	"strings"
	"time"

	"orbitflow/internal/domain"
)

func nextRunFor(cronExpr string, enabled bool) (*time.Time, error) {
	parsed, err := domain.ParseCron(cronExpr)
	if err != nil {
		return nil, err
	}
	if !enabled {
		return nil, nil
	}
	next := parsed.Next(time.Now())
	if next.IsZero() {
		return nil, fmt.Errorf("cron expression never fires")
	}
	return &next, nil
}

func (s *Server) handleListSchedules(w http.ResponseWriter, r *http.Request) {
	p := principalFrom(r.Context())
	items, err := s.st.ListSchedules(r.Context(), p.User.TenantID)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeList(w, items)
}

func (s *Server) handleCreateSchedule(w http.ResponseWriter, r *http.Request) {
	var body struct {
		WorkflowID string `json:"workflow_id"`
		CronExpr   string `json:"cron_expr"`
		Enabled    *bool  `json:"enabled"`
	}
	if !decodeBody(w, r, &body) {
		return
	}
	if !uuidRe.MatchString(body.WorkflowID) {
		writeError(w, http.StatusBadRequest, "workflow_id is required")
		return
	}
	enabled := true
	if body.Enabled != nil {
		enabled = *body.Enabled
	}
	next, err := nextRunFor(body.CronExpr, enabled)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	p := principalFrom(r.Context())
	sc, err := s.st.CreateSchedule(r.Context(), p.User.TenantID, body.WorkflowID,
		strings.TrimSpace(body.CronExpr), enabled, next)
	if err != nil {
		s.fail(w, err)
		return
	}
	s.audit(r, "schedule.create", "schedule", sc.ID, sc.CronExpr+" → "+sc.WorkflowName)
	writeJSON(w, http.StatusCreated, sc)
}

func (s *Server) handleUpdateSchedule(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	var body struct {
		Enabled  *bool   `json:"enabled"`
		CronExpr *string `json:"cron_expr"`
	}
	if !decodeBody(w, r, &body) {
		return
	}
	p := principalFrom(r.Context())
	current, err := s.st.GetSchedule(r.Context(), p.User.TenantID, id)
	if err != nil {
		s.fail(w, err)
		return
	}
	enabled := current.Enabled
	if body.Enabled != nil {
		enabled = *body.Enabled
	}
	cronExpr := current.CronExpr
	if body.CronExpr != nil {
		cronExpr = strings.TrimSpace(*body.CronExpr)
	}
	next, err := nextRunFor(cronExpr, enabled)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	// Any change to enabled/cron recomputes next_run_at (nil when disabled).
	sc, err := s.st.UpdateSchedule(r.Context(), p.User.TenantID, id, body.Enabled, body.CronExpr, next, true)
	if err != nil {
		s.fail(w, err)
		return
	}
	s.audit(r, "schedule.update", "schedule", sc.ID,
		fmt.Sprintf("%s enabled=%v", sc.CronExpr, sc.Enabled))
	writeJSON(w, http.StatusOK, sc)
}

func (s *Server) handleDeleteSchedule(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	p := principalFrom(r.Context())
	if err := s.st.DeleteSchedule(r.Context(), p.User.TenantID, id); err != nil {
		s.fail(w, err)
		return
	}
	s.audit(r, "schedule.delete", "schedule", id, "")
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// --- runs / tasks ---
