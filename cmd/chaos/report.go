package main

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
)

type report struct {
	RunID              string  `json:"run_id"`
	TaskID             string  `json:"task_id"`
	KilledWorker       string  `json:"killed_worker_lease_owner"`
	RecoveredBy        string  `json:"recovered_by_lease_owner,omitempty"`
	DelayMS            int     `json:"delay_ms"`
	AttemptBeforeKill  int     `json:"attempt_before_kill"`
	AttemptFinal       int     `json:"attempt_final"`
	FencingBeforeKill  int64   `json:"fencing_token_before_kill"`
	FencingFinal       int64   `json:"fencing_token_final"`
	KillToReclaimSec   float64 `json:"kill_to_reclaim_seconds"`
	KillToSucceededSec float64 `json:"kill_to_run_succeeded_seconds"`
	CompletionLogCount int     `json:"completion_log_count"`
	FinalRunStatus     string  `json:"final_run_status"`
	FinalTaskStatus    string  `json:"final_task_status"`
}

func parseMap(s string) map[string]string {
	out := map[string]string{}
	for _, part := range strings.Split(s, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		k, v, ok := strings.Cut(part, "=")
		if ok {
			out[strings.TrimSpace(k)] = strings.TrimSpace(v)
		}
	}
	return out
}

// matchOwner finds the map entry whose key is a prefix of lease_owner
// (worker ID is "<WORKER_NAME>-<random>" or "<hostname>-<random>").
func matchOwner(owner string, m map[string]string) (string, bool) {
	best := ""
	for k := range m {
		if strings.HasPrefix(owner, k) && len(k) > len(best) {
			best = k
		}
	}
	if best == "" {
		return "", false
	}
	return m[best], true
}

func printReport(rep report) {
	raw, _ := json.MarshalIndent(rep, "", "  ")
	fmt.Println(string(raw))
}

// assertReport exits non-zero unless the killed worker's task was reclaimed
// and completed exactly once by another worker.
func assertReport(rep report) {
	switch {
	case rep.FinalRunStatus != "succeeded":
		fatalf("run cuối phải succeeded, thực tế %s", rep.FinalRunStatus)
	case rep.FencingFinal <= rep.FencingBeforeKill:
		fatalf("fencing token không tăng: %d -> %d", rep.FencingBeforeKill, rep.FencingFinal)
	case rep.AttemptFinal <= rep.AttemptBeforeKill:
		fatalf("attempt không tăng: %d -> %d", rep.AttemptBeforeKill, rep.AttemptFinal)
	case rep.CompletionLogCount != 1:
		fatalf("kỳ vọng đúng 1 lần complete ghi nhận, thực tế %d", rep.CompletionLogCount)
	case rep.RecoveredBy == "" || rep.RecoveredBy == rep.KilledWorker:
		fatalf("không xác nhận được worker khác nhận lại task (recovered_by=%q)", rep.RecoveredBy)
	}
	fmt.Fprintln(os.Stderr, "chaos: PASS — worker bị kill giữa task, lease được thu hồi, worker khác hoàn thành đúng một lần")
}
