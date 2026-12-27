package api

import "net/http"

func (s *Server) handleListWorkers(w http.ResponseWriter, r *http.Request) {
	items, err := s.st.ListWorkers(r.Context())
	if err != nil {
		s.fail(w, err)
		return
	}
	writeList(w, items)
}
