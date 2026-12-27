package main

import (
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"sort"
	"time"

	"orbitflow/internal/apiclient"
)

type summary struct {
	Label             string  `json:"label,omitempty"`
	Scenario          string  `json:"scenario"`
	Task              string  `json:"task"`
	RunsRequested     int     `json:"runs_requested"`
	ClientConcurrency int     `json:"client_concurrency"`
	Fanout            int     `json:"fanout,omitempty"`
	TasksPerRun       int     `json:"tasks_per_run"`
	TriggerOK         int     `json:"trigger_ok"`
	TriggerCreated    int     `json:"trigger_created_201"`
	TriggerDuplicate  int     `json:"trigger_duplicate_200"`
	TriggerErrors     int     `json:"trigger_errors"`
	DistinctRuns      int     `json:"distinct_runs"`
	TriggerSeconds    float64 `json:"trigger_wall_seconds"`
	TriggerReqPerSec  float64 `json:"trigger_req_per_sec"`
	TriggerP50MS      float64 `json:"trigger_p50_ms"`
	TriggerP95MS      float64 `json:"trigger_p95_ms"`
	TriggerP99MS      float64 `json:"trigger_p99_ms"`
	TriggerMaxMS      float64 `json:"trigger_max_ms"`
	RunsSucceeded     int     `json:"runs_succeeded"`
	RunsFailed        int     `json:"runs_failed"`
	RunsMissing       int     `json:"runs_missing_or_unfinished"`
	TasksExpected     int     `json:"tasks_expected"`
	TotalWallSeconds  float64 `json:"total_wall_seconds_first_trigger_to_last_finish"`
	TasksPerSec       float64 `json:"tasks_per_sec_total_wall"`
	E2EP50MS          float64 `json:"e2e_p50_ms_trigger_start_to_run_finished"`
	E2EP95MS          float64 `json:"e2e_p95_ms"`
	E2EP99MS          float64 `json:"e2e_p99_ms"`
	E2EMaxMS          float64 `json:"e2e_max_ms"`
	WorkflowID        string  `json:"workflow_id"`
	StartedAt         string  `json:"started_at_rfc3339"`
}

func percentile(sortedMS []float64, p float64) float64 {
	if len(sortedMS) == 0 {
		return 0
	}
	// Nearest-rank method.
	rank := int(math.Ceil(p / 100 * float64(len(sortedMS))))
	if rank < 1 {
		rank = 1
	}
	if rank > len(sortedMS) {
		rank = len(sortedMS)
	}
	return sortedMS[rank-1]
}

// summarizeTriggers folds trigger results into the summary and returns the
// distinct run IDs mapped to their earliest trigger start.
func summarizeTriggers(o options, workflowID string, triggerStart time.Time,
	triggerWall time.Duration, results []triggerResult) (summary, map[string]time.Time) {
	sum := summary{
		Label: o.label, Scenario: o.scenario, Task: o.task,
		RunsRequested: o.runs, ClientConcurrency: o.concurrency,
		WorkflowID: workflowID, StartedAt: triggerStart.UTC().Format(time.RFC3339),
		TriggerSeconds: triggerWall.Seconds(),
	}
	if o.scenario == "fanout" {
		sum.Fanout = o.fanout
		sum.TasksPerRun = o.fanout + 2
	} else {
		sum.TasksPerRun = 1
	}
	var latMS []float64
	distinct := map[string]time.Time{} // runID -> earliest trigger start
	for _, r := range results {
		latMS = append(latMS, float64(r.latency)/float64(time.Millisecond))
		switch {
		case r.err != nil || (r.status != http.StatusCreated && r.status != http.StatusOK):
			sum.TriggerErrors++
		case r.status == http.StatusCreated:
			sum.TriggerOK++
			sum.TriggerCreated++
		default:
			sum.TriggerOK++
			sum.TriggerDuplicate++
		}
		if r.runID != "" {
			if prev, ok := distinct[r.runID]; !ok || r.start.Before(prev) {
				distinct[r.runID] = r.start
			}
		}
	}
	sort.Float64s(latMS)
	sum.DistinctRuns = len(distinct)
	sum.TriggerReqPerSec = float64(o.runs) / triggerWall.Seconds()
	sum.TriggerP50MS = percentile(latMS, 50)
	sum.TriggerP95MS = percentile(latMS, 95)
	sum.TriggerP99MS = percentile(latMS, 99)
	if len(latMS) > 0 {
		sum.TriggerMaxMS = latMS[len(latMS)-1]
	}
	sum.TasksExpected = sum.DistinctRuns * sum.TasksPerRun
	return sum, distinct
}

// finalizeSummary folds finished runs into the summary (success/failure
// counts and end-to-end latency percentiles).
func finalizeSummary(sum *summary, distinct map[string]time.Time,
	finished map[string]apiclient.Run, triggerStart time.Time) {
	var e2eMS []float64
	var lastFinish time.Time
	for id, run := range finished {
		if run.Status == "succeeded" {
			sum.RunsSucceeded++
		} else {
			sum.RunsFailed++
		}
		if run.FinishedAt != nil {
			e2eMS = append(e2eMS,
				float64(run.FinishedAt.Sub(distinct[id]))/float64(time.Millisecond))
			if run.FinishedAt.After(lastFinish) {
				lastFinish = *run.FinishedAt
			}
		}
	}
	sum.RunsMissing = len(distinct) - len(finished)
	sort.Float64s(e2eMS)
	sum.E2EP50MS = percentile(e2eMS, 50)
	sum.E2EP95MS = percentile(e2eMS, 95)
	sum.E2EP99MS = percentile(e2eMS, 99)
	if len(e2eMS) > 0 {
		sum.E2EMaxMS = e2eMS[len(e2eMS)-1]
	}
	if !lastFinish.IsZero() {
		sum.TotalWallSeconds = lastFinish.Sub(triggerStart).Seconds()
		if sum.TotalWallSeconds > 0 {
			sum.TasksPerSec = float64(sum.TasksExpected) / sum.TotalWallSeconds
		}
	}
}

func printSummary(sum summary) {
	raw, _ := json.MarshalIndent(sum, "", "  ")
	fmt.Println(string(raw))
}

// assertSummary exits non-zero when correctness assertions fail, so
// scripts/CI notice.
func assertSummary(o options, sum summary) {
	switch {
	case sum.TriggerErrors > 0:
		fatalf("%d trigger lỗi", sum.TriggerErrors)
	case sum.RunsMissing > 0:
		fatalf("%d run chưa hoàn thành trong timeout", sum.RunsMissing)
	case sum.RunsFailed > 0:
		fatalf("%d run failed", sum.RunsFailed)
	case o.scenario == "idem" && sum.DistinctRuns != 1:
		fatalf("idem: kỳ vọng đúng 1 run, thực tế %d", sum.DistinctRuns)
	case o.scenario != "idem" && sum.TriggerDuplicate > 0:
		fatalf("%d trigger trả run trùng (200) ngoài kịch bản idem — idempotency key bị tái sử dụng?", sum.TriggerDuplicate)
	case o.scenario != "idem" && sum.DistinctRuns != o.runs:
		fatalf("kỳ vọng %d run phân biệt, thực tế %d", o.runs, sum.DistinctRuns)
	}
}
