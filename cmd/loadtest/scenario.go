package main

import (
	"fmt"
	"sync"
	"time"

	"orbitflow/internal/apiclient"
)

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

type triggerResult struct {
	runID   string
	status  int
	latency time.Duration
	start   time.Time
	err     error
}

// triggerAll fires o.runs concurrent triggers and returns per-request
// results plus the wall-clock window of the trigger phase.
func triggerAll(client *apiclient.Client, o options, workflowID, stamp string) ([]triggerResult, time.Time, time.Duration) {
	results := make([]triggerResult, o.runs)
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
			run, status, err := client.Trigger(workflowID, key)
			results[i] = triggerResult{runID: run.ID, status: status,
				latency: time.Since(start), start: start, err: err}
		}(i)
	}
	wg.Wait()
	return results, triggerStart, time.Since(triggerStart)
}

// waitFinished polls the list endpoint until every distinct run reaches a
// terminal state or the timeout expires.
func waitFinished(client *apiclient.Client, o options, workflowID string,
	distinct map[string]time.Time) map[string]apiclient.Run {
	deadline := time.Now().Add(o.timeout)
	finished := map[string]apiclient.Run{}
	for time.Now().Before(deadline) && len(finished) < len(distinct) {
		runs, err := client.ListRuns(workflowID, o.runs)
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
	return finished
}
