package api

import "net/http"

func (s *Server) handleOverview(w http.ResponseWriter, r *http.Request) {
	p := principalFrom(r.Context())
	ov, err := s.st.Overview(r.Context(), p.User.TenantID)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, ov)
}
