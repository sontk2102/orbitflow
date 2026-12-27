// Command loadtest drives OrbitFlow through its public REST API and
// reports trigger throughput/latency, completion throughput and
// end-to-end latency. It is the reproducible harness behind
// BENCHMARKS.md; run it against Docker Compose or a dev stack:
//
//	go run ./cmd/loadtest -scenario single -runs 600 -concurrency 32
//	docker compose exec -e ORBITFLOW_PASSWORD=... api /app/loadtest -base http://localhost:8080
//
// Scenarios:
//
//	single  one light task per run (echo/compute_hash/delay) — trigger path
//	fanout  root -> N parallel tasks -> join — DAG promotion path
//	idem    N concurrent triggers with the SAME Idempotency-Key — must
//	        create exactly one run
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"math"
	"net/http"
	"os"
	"sort"
	"sync"
	"time"

	"orbitflow/internal/apiclient"
)

type options struct {
	base        string
	email       string
	password    string
	scenario    string
	runs        int
	concurrency int
	fanout      int
	task        string
	delayMS     int
	iterations  int
	timeout     time.Duration
	label       string
}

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

func taskNode(id string, o options, dependsOn []string) map[string]any {
	var cfg map[string]any
	switch o.task {
	case "delay":
		cfg = map[string]any{"ms": o.delayMS}
	case "compute_hash":
		cfg = map[string]any{"input": "orbitflow-loadtest", "iterations": o.iterations}
	default:
		cfg = map[string]any{"message": "loadtest"}
	}
	return apiclient.Node(id, o.task, cfg, dependsOn, 3, 120)
}

func buildNodes(o options) []map[string]any {
	if o.scenario == "fanout" {
		nodes := []map[string]any{apiclient.Node("root", "echo",
			map[string]any{"message": "root"}, nil, 3, 60)}
		branches := make([]string, 0, o.fanout)
		for i := 0; i < o.fanout; i++ {
			id := fmt.Sprintf("branch-%02d", i)
			branches = append(branches, id)
			nodes = append(nodes, taskNode(id, o, []string{"root"}))
		}
		nodes = append(nodes, apiclient.Node("join", "echo",
			map[string]any{"message": "join"}, branches, 3, 60))
		return nodes
	}
	return []map[string]any{taskNode("only", o, nil)}
}

func main() {
	var o options
	flag.StringVar(&o.base, "base", "http://localhost:8080", "API base URL")
	flag.StringVar(&o.email, "email", "", "login email (default ORBITFLOW_EMAIL or demo)")
	flag.StringVar(&o.password, "password", "", "login password (default ORBITFLOW_PASSWORD)")
	flag.StringVar(&o.scenario, "scenario", "single", "single | fanout | idem")
	flag.IntVar(&o.runs, "runs", 200, "number of trigger requests")
	flag.IntVar(&o.concurrency, "concurrency", 16, "concurrent trigger clients")
	flag.IntVar(&o.fanout, "fanout", 8, "parallel branches for fanout scenario")
	flag.StringVar(&o.task, "task", "echo", "echo | compute_hash | delay")
	flag.IntVar(&o.delayMS, "delay-ms", 100, "delay task duration")
	flag.IntVar(&o.iterations, "iterations", 50000, "compute_hash iterations")
	flag.DurationVar(&o.timeout, "timeout", 5*time.Minute, "wait-for-completion timeout")
	flag.StringVar(&o.label, "label", "", "free-form label copied into the JSON summary")
	flag.Parse()

	if o.scenario != "single" && o.scenario != "fanout" && o.scenario != "idem" {
		fatalf("scenario không hợp lệ: %s", o.scenario)
	}
	if o.runs < 1 || o.runs > 2000 {
		fatalf("-runs phải trong 1..2000 (giới hạn list runs của API)")
	}
	if o.concurrency < 1 {
		fatalf("-concurrency phải >= 1")
	}

	email, password, err := apiclient.Credentials(o.email, o.password)
	if err != nil {
		fatalf("%v", err)
	}
	client := apiclient.New(o.base)
	if err := client.Login(email, password); err != nil {
		fatalf("login: %v", err)
	}

	// Nanosecond stamp: two loadtest invocations in the same second must
	// never reuse idempotency keys (that would return the other run).
	stamp := fmt.Sprintf("%s-%d", time.Now().UTC().Format("20060102-150405"), time.Now().UnixNano()%1_000_000_000)
	wf, err := client.CreateWorkflow(
		fmt.Sprintf("loadtest-%s-%s", o.scenario, stamp), buildNodes(o))
	if err != nil {
		fatalf("create workflow: %v", err)
	}

	type result struct {
		runID   string
		status  int
		latency time.Duration
		start   time.Time
		err     error
	}
	results := make([]result, o.runs)
	sem := make(chan struct{}, o.concurrency)
	var wg sync.WaitGroup
	triggerStart := time.Now()
	for i := 0; i < o.runs; i++ {
		wg.Add(1)
		sem <- struct{}{}
		go func(i int) {
			defer wg.Done()
			defer func() { <-sem }()
			key := fmt.Sprintf("loadtest-%s-%d", stamp, i)
			if o.scenario == "idem" {
				key = "loadtest-idem-" + stamp
			}
			start := time.Now()
			run, status, err := client.Trigger(wf.ID, key)
			results[i] = result{runID: run.ID, status: status,
				latency: time.Since(start), start: start, err: err}
		}(i)
	}
	wg.Wait()
	triggerWall := time.Since(triggerStart)

	sum := summary{
		Label: o.label, Scenario: o.scenario, Task: o.task,
		RunsRequested: o.runs, ClientConcurrency: o.concurrency,
		WorkflowID: wf.ID, StartedAt: triggerStart.UTC().Format(time.RFC3339),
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

	// Wait for every distinct run to finish, polling the list endpoint.
	deadline := time.Now().Add(o.timeout)
	finished := map[string]apiclient.Run{}
	for time.Now().Before(deadline) && len(finished) < len(distinct) {
		runs, err := client.ListRuns(wf.ID, o.runs)
		if err != nil {
			fatalf("list runs: %v", err)
		}
		for _, run := range runs {
			if _, want := distinct[run.ID]; want &&
				(run.Status == "succeeded" || run.Status == "failed" || run.Status == "cancelled") {
				finished[run.ID] = run
			}
		}
		if len(finished) < len(distinct) {
			time.Sleep(200 * time.Millisecond)
		}
	}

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

	raw, _ := json.MarshalIndent(sum, "", "  ")
	fmt.Println(string(raw))

	// Non-zero exit when correctness assertions fail, so scripts/CI notice.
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

func fatalf(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "loadtest: "+format+"\n", args...)
	os.Exit(1)
}
