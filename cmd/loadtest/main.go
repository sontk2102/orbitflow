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
	"fmt"
	"os"
	"time"

	"orbitflow/internal/apiclient"
)

func main() {
	o := parseOptions()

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

	results, triggerStart, triggerWall := triggerAll(client, o, wf.ID, stamp)
	sum, distinct := summarizeTriggers(o, wf.ID, triggerStart, triggerWall, results)
	finished := waitFinished(client, o, wf.ID, distinct)
	finalizeSummary(&sum, distinct, finished, triggerStart)
	printSummary(sum)
	assertSummary(o, sum)
}

func fatalf(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "loadtest: "+format+"\n", args...)
	os.Exit(1)
}
