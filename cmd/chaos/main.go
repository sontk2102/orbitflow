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
	"fmt"
	"net/http"
	"os"
	"time"

	"orbitflow/internal/apiclient"
)

func main() {
	o := parseOptions()

	em, pw, err := apiclient.Credentials(o.email, o.password)
	if err != nil {
		fatalf("%v", err)
	}
	client := apiclient.New(o.base)
	if err := client.Login(em, pw); err != nil {
		fatalf("login: %v", err)
	}

	// Nanosecond stamp: two loadtest invocations in the same second must
	// never reuse idempotency keys (that would return the other run).
	stamp := fmt.Sprintf("%s-%d", time.Now().UTC().Format("20060102-150405"), time.Now().UnixNano()%1_000_000_000)
	wf, err := client.CreateWorkflow("chaos-kill-worker-"+stamp,
		[]map[string]any{apiclient.Node("slow", "delay",
			map[string]any{"ms": o.delayMS}, nil, 3, 300)})
	if err != nil {
		fatalf("create workflow: %v", err)
	}
	run, status, err := client.Trigger(wf.ID, "chaos-"+stamp)
	if err != nil || status != http.StatusCreated {
		fatalf("trigger: HTTP %d err %v", status, err)
	}
	rep := report{RunID: run.ID, DelayMS: o.delayMS}
	deadline := time.Now().Add(o.timeout)

	// 1. Wait until a worker claims the task.
	claimed := waitClaimed(client, run.ID, deadline)
	rep.TaskID = claimed.ID
	rep.KilledWorker = *claimed.LeaseOwner
	rep.AttemptBeforeKill = claimed.Attempt
	rep.FencingBeforeKill = claimed.FencingToken
	fmt.Fprintf(os.Stderr, "chaos: task claimed by %s (attempt %d, fencing %d), killing it\n",
		rep.KilledWorker, claimed.Attempt, claimed.FencingToken)

	// 2. Kill exactly that worker, hard.
	killAt := time.Now()
	killWorker(rep.KilledWorker, o)

	// 3. Observe reclaim and final completion.
	observeRecovery(client, run.ID, deadline, killAt, &rep)
	printReport(rep)
	assertReport(rep)
}

func fatalf(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "chaos: "+format+"\n", args...)
	os.Exit(1)
}
