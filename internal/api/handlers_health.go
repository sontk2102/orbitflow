package api

import (
	"context"
	"fmt"
	"net/http"
	"runtime"
	"strings"
	"time"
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
