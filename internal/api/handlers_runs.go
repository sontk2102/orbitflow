package api

import (
	"fmt"
	"net/http"
	"strconv"
)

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
