package api

import (
	"net/http"
	"strconv"

	"orbitflow/internal/store"
)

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
