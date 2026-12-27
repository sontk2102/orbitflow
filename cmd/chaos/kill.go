package main

import (
	"os"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
	"time"

	"orbitflow/internal/apiclient"
)

// waitClaimed polls until a worker claims the single task of the run.
func waitClaimed(client *apiclient.Client, runID string, deadline time.Time) apiclient.Task {
	var claimed apiclient.Task
	for time.Now().Before(deadline) {
		detail, err := client.GetRunDetail(runID)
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
	return claimed
}

// killWorker hard-kills exactly the worker that owns the lease, by PID or
// by container name.
func killWorker(owner string, o options) {
	if pidStr, ok := matchOwner(owner, o.pidMap); ok {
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
	} else if container, ok := matchOwner(owner, o.containerMap); ok {
		out, err := exec.Command("docker", "kill", container).CombinedOutput()
		if err != nil {
			fatalf("docker kill %s: %v (%s)", container, err, out)
		}
	} else {
		fatalf("lease_owner %q không khớp map nào đã truyền", owner)
	}
}

// observeRecovery polls until the run reaches a terminal state, recording
// when the lease was reclaimed and which worker recovered the task.
func observeRecovery(client *apiclient.Client, runID string, deadline, killAt time.Time, rep *report) {
	var reclaimAt, succeededAt time.Time
	var final apiclient.RunDetail
	for time.Now().Before(deadline) {
		detail, err := client.GetRunDetail(runID)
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
}
