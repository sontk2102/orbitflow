package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"runtime"
	"strconv"
	"strings"
	"time"

	"golang.org/x/crypto/bcrypt"

	"orbitflow/internal/auth"
	"orbitflow/internal/domain"
	"orbitflow/internal/store"
)

func (s *Server) handleHealthz(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

// handleMetrics emits Prometheus text. DB counts are included when the DB
// answers; process metrics are always present so scraping never hard-fails.
func (s *Server) handleMetrics(w http.ResponseWriter, r *http.Request) {
	var b strings.Builder
	gauge := func(name, help string, value float64) {
		fmt.Fprintf(&b, "# HELP %s %s\n# TYPE %s gauge\n%s %v\n", name, help, name, name, value)
	}
	gauge("orbitflow_uptime_seconds", "Process uptime in seconds", time.Since(s.startedAt).Seconds())
	gauge("orbitflow_goroutines", "Number of goroutines", float64(runtime.NumGoroutine()))

	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
	defer cancel()
	counts, err := s.st.GlobalCounts(ctx)
	if err != nil {
		gauge("orbitflow_db_up", "Whether the database answered", 0)
	} else {
		gauge("orbitflow_db_up", "Whether the database answered", 1)
		for _, k := range []string{"workflows", "runs", "runs_running", "runs_succeeded",
			"runs_failed", "tasks_ready", "tasks_running", "tasks_dead_letter", "workers_online"} {
			gauge("orbitflow_"+k, "Current count of "+k, float64(counts[k]))
		}
	}
	w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
	_, _ = w.Write([]byte(b.String()))
}

// --- auth ---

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

func (s *Server) handleOverview(w http.ResponseWriter, r *http.Request) {
	p := principalFrom(r.Context())
	ov, err := s.st.Overview(r.Context(), p.User.TenantID)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, ov)
}

// handleEvents streams overview snapshots over SSE every 2 seconds.
// Auth via ?token=JWT (EventSource cannot set headers) or normal headers.
func (s *Server) handleEvents(w http.ResponseWriter, r *http.Request) {
	p, err := s.authenticate(r)
	if err != nil {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeError(w, http.StatusInternalServerError, "streaming unsupported")
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.WriteHeader(http.StatusOK)

	send := func() bool {
		ov, err := s.st.Overview(r.Context(), p.User.TenantID)
		if err != nil {
			return false
		}
		raw, _ := json.Marshal(ov)
		if _, err := fmt.Fprintf(w, "event: overview\ndata: %s\n\n", raw); err != nil {
			return false
		}
		flusher.Flush()
		return true
	}
	if !send() {
		return
	}
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case <-ticker.C:
			if !send() {
				return
			}
		}
	}
}

// --- workflows ---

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

func (s *Server) handleListRuns(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	workflowID := q.Get("workflow_id")
	if workflowID != "" && !uuidRe.MatchString(workflowID) {
		writeError(w, http.StatusBadRequest, "invalid workflow_id")
		return
	}
	limit, _ := strconv.Atoi(q.Get("limit"))
	p := principalFrom(r.Context())
	items, err := s.st.ListRuns(r.Context(), p.User.TenantID, q.Get("status"), workflowID, limit)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeList(w, items)
}

func (s *Server) handleGetRun(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	p := principalFrom(r.Context())
	detail, err := s.st.GetRunDetail(r.Context(), p.User.TenantID, id)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, detail)
}

func (s *Server) handleCancelRun(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	p := principalFrom(r.Context())
	run, err := s.st.CancelRun(r.Context(), p.User.TenantID, id)
	if err != nil {
		s.fail(w, err)
		return
	}
	s.audit(r, "run.cancel", "run", run.ID, run.WorkflowName)
	writeJSON(w, http.StatusOK, run)
}

func (s *Server) handleRetryFailed(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	p := principalFrom(r.Context())
	run, count, err := s.st.RetryFailed(r.Context(), p.User.TenantID, id)
	if err != nil {
		s.fail(w, err)
		return
	}
	s.audit(r, "run.retry_failed", "run", run.ID,
		fmt.Sprintf("%s: replayed %d dead-letter task(s)", run.WorkflowName, count))
	writeJSON(w, http.StatusOK, run)
}

func (s *Server) handleListWorkers(w http.ResponseWriter, r *http.Request) {
	items, err := s.st.ListWorkers(r.Context())
	if err != nil {
		s.fail(w, err)
		return
	}
	writeList(w, items)
}

func (s *Server) handleListDLQ(w http.ResponseWriter, r *http.Request) {
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	p := principalFrom(r.Context())
	items, err := s.st.ListDLQ(r.Context(), p.User.TenantID, limit)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeList(w, items)
}

func (s *Server) taskIDParam(w http.ResponseWriter, r *http.Request) (string, bool) {
	name := "taskId"
	if r.PathValue(name) == "" {
		name = "id"
	}
	return pathID(w, r, name)
}

func (s *Server) handleReplayTask(w http.ResponseWriter, r *http.Request) {
	id, ok := s.taskIDParam(w, r)
	if !ok {
		return
	}
	p := principalFrom(r.Context())
	task, err := s.st.ReplayTask(r.Context(), p.User.TenantID, id)
	if err != nil {
		if err == store.ErrNotFound || err == store.ErrRunCancelled {
			s.fail(w, err)
		} else {
			writeError(w, http.StatusConflict, err.Error())
		}
		return
	}
	s.audit(r, "task.replay", "task", task.ID, task.NodeID)
	writeJSON(w, http.StatusOK, task)
}

func (s *Server) handleDiscardTask(w http.ResponseWriter, r *http.Request) {
	id, ok := s.taskIDParam(w, r)
	if !ok {
		return
	}
	p := principalFrom(r.Context())
	task, err := s.st.DiscardTask(r.Context(), p.User.TenantID, id)
	if err != nil {
		if err == store.ErrNotFound {
			s.fail(w, err)
		} else {
			writeError(w, http.StatusConflict, err.Error())
		}
		return
	}
	s.audit(r, "task.discard", "task", task.ID, task.NodeID)
	writeJSON(w, http.StatusOK, task)
}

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
