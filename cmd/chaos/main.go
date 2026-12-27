// Command chaos proves worker-crash recovery against a running stack:
// it triggers a long delay task, waits until a worker claims it, kills
// that worker hard (SIGKILL by PID, or `docker kill` by container), then
// measures lease reclaim + completion by another worker and asserts the
// fencing token increased and exactly one completion was recorded.
//
// Local processes (worker names come from WORKER_NAME, lease_owner is
// "<name>-<random>"):
//
//	WORKER_NAME=chaos-a ./worker &  WORKER_NAME=chaos-b ./worker &
//	go run ./cmd/chaos -pid-map chaos-a=$!,chaos-b=$!
//
// Docker Compose (see scripts/chaos-kill-worker.sh for the wrapper that
// builds the container map automatically):
//
//	docker compose up -d --scale worker=2
//	go run ./cmd/chaos -container-map <hostname-prefix>=<container>,...
//
// Needs at least 2 workers and LEASE_SECONDS small enough to observe
// reclaim quickly (compose default 15s; the benchmark used 6s).
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
	"time"

	"orbitflow/internal/apiclient"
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

func main() {
	base := flag.String("base", "http://localhost:8080", "API base URL")
	email := flag.String("email", "", "login email (default ORBITFLOW_EMAIL or demo)")
	password := flag.String("password", "", "login password (default ORBITFLOW_PASSWORD)")
	delayMS := flag.Int("delay-ms", 12000, "delay task duration; must exceed lease reclaim time")
	pidMapFlag := flag.String("pid-map", "", "worker-name-prefix=pid,... to SIGKILL")
	containerMapFlag := flag.String("container-map", "", "hostname-prefix=container,... to docker kill")
	timeout := flag.Duration("timeout", 3*time.Minute, "overall timeout")
	flag.Parse()

	pidMap := parseMap(*pidMapFlag)
	containerMap := parseMap(*containerMapFlag)
	if len(pidMap) == 0 && len(containerMap) == 0 {
		fatalf("cần -pid-map hoặc -container-map để biết giết worker nào")
	}

	em, pw, err := apiclient.Credentials(*email, *password)
	if err != nil {
		fatalf("%v", err)
	}
	client := apiclient.New(*base)
	if err := client.Login(em, pw); err != nil {
		fatalf("login: %v", err)
	}

	// Nanosecond stamp: two loadtest invocations in the same second must
	// never reuse idempotency keys (that would return the other run).
	stamp := fmt.Sprintf("%s-%d", time.Now().UTC().Format("20060102-150405"), time.Now().UnixNano()%1_000_000_000)
	wf, err := client.CreateWorkflow("chaos-kill-worker-"+stamp,
		[]map[string]any{apiclient.Node("slow", "delay",
			map[string]any{"ms": *delayMS}, nil, 3, 300)})
	if err != nil {
		fatalf("create workflow: %v", err)
	}
	run, status, err := client.Trigger(wf.ID, "chaos-"+stamp)
	if err != nil || status != http.StatusCreated {
		fatalf("trigger: HTTP %d err %v", status, err)
	}
	rep := report{RunID: run.ID, DelayMS: *delayMS}
	deadline := time.Now().Add(*timeout)

	// 1. Wait until a worker claims the task.
	var claimed apiclient.Task
	for time.Now().Before(deadline) {
		detail, err := client.GetRunDetail(run.ID)
		if err != nil {
			fatalf("get run: %v", err)
		}
		if len(detail.Tasks) == 1 && detail.Tasks[0].Status == "running" &&
			detail.Tasks[0].LeaseOwner != nil {
			claimed = detail.Tasks[0]
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if claimed.ID == "" {
		fatalf("task không được worker nào claim trong timeout (có worker đang chạy không?)")
	}
	rep.TaskID = claimed.ID
	rep.KilledWorker = *claimed.LeaseOwner
	rep.AttemptBeforeKill = claimed.Attempt
	rep.FencingBeforeKill = claimed.FencingToken
	fmt.Fprintf(os.Stderr, "chaos: task claimed by %s (attempt %d, fencing %d), killing it\n",
		rep.KilledWorker, claimed.Attempt, claimed.FencingToken)

	// 2. Kill exactly that worker, hard.
	killAt := time.Now()
	if pidStr, ok := matchOwner(rep.KilledWorker, pidMap); ok {
		pid, err := strconv.Atoi(pidStr)
		if err != nil {
			fatalf("pid không hợp lệ %q", pidStr)
		}
		proc, err := os.FindProcess(pid)
		if err != nil {
			fatalf("find process %d: %v", pid, err)
		}
		if err := proc.Signal(syscall.SIGKILL); err != nil {
			fatalf("kill -9 %d: %v", pid, err)
		}
	} else if container, ok := matchOwner(rep.KilledWorker, containerMap); ok {
		out, err := exec.Command("docker", "kill", container).CombinedOutput()
		if err != nil {
			fatalf("docker kill %s: %v (%s)", container, err, out)
		}
	} else {
		fatalf("lease_owner %q không khớp map nào đã truyền", rep.KilledWorker)
	}

	// 3. Observe reclaim (ready again, or re-claimed by someone else with a
	// higher fencing token) and final completion.
	var reclaimAt, succeededAt time.Time
	var final apiclient.RunDetail
	for time.Now().Before(deadline) {
		detail, err := client.GetRunDetail(run.ID)
		if err != nil {
			fatalf("get run: %v", err)
		}
		final = detail
		if len(detail.Tasks) == 1 {
			task := detail.Tasks[0]
			reclaimed := task.Status == "ready" || task.Status == "retry_wait" ||
				(task.LeaseOwner != nil && *task.LeaseOwner != rep.KilledWorker) ||
				task.FencingToken > rep.FencingBeforeKill
			if reclaimAt.IsZero() && reclaimed {
				reclaimAt = time.Now()
				if task.LeaseOwner != nil {
					rep.RecoveredBy = *task.LeaseOwner
				}
			}
			if rep.RecoveredBy == "" && task.LeaseOwner != nil &&
				*task.LeaseOwner != rep.KilledWorker {
				rep.RecoveredBy = *task.LeaseOwner
			}
		}
		if detail.Run.Status == "succeeded" || detail.Run.Status == "failed" ||
			detail.Run.Status == "cancelled" {
			succeededAt = time.Now()
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if succeededAt.IsZero() {
		fatalf("run không hoàn thành trong timeout; trạng thái cuối: %s", final.Run.Status)
	}
	if reclaimAt.IsZero() {
		reclaimAt = succeededAt
	}
	rep.KillToReclaimSec = reclaimAt.Sub(killAt).Seconds()
	rep.KillToSucceededSec = succeededAt.Sub(killAt).Seconds()
	rep.FinalRunStatus = final.Run.Status
	if len(final.Tasks) == 1 {
		rep.FinalTaskStatus = final.Tasks[0].Status
		rep.AttemptFinal = final.Tasks[0].Attempt
		rep.FencingFinal = final.Tasks[0].FencingToken
	}
	for _, log := range final.Logs {
		if strings.Contains(log.Message, "succeeded in") {
			rep.CompletionLogCount++
		}
	}

	raw, _ := json.MarshalIndent(rep, "", "  ")
	fmt.Println(string(raw))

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

func fatalf(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "chaos: "+format+"\n", args...)
	os.Exit(1)
}
