package domain

import "time"

const (
	BackoffBase = 2 * time.Second
	BackoffCap  = 60 * time.Second
)

// Backoff returns the delay before the next attempt after attempt
// (1-based) failed: exponential growth base*2^(attempt-1), capped, with
// "equal jitter" — half fixed, half scaled by jitter in [0,1). Passing the
// random value in keeps the function pure and testable; the worker supplies
// math/rand. Result is always within [d/2, d] where d is the capped
// exponential delay, so retries spread out without ever exceeding the cap.
func Backoff(attempt int, jitter float64) time.Duration {
	if attempt < 1 {
		attempt = 1
	}
	if jitter < 0 {
		jitter = 0
	}
	if jitter >= 1 {
		jitter = 0.999999
	}
	d := BackoffBase
	for i := 1; i < attempt && d < BackoffCap; i++ {
		d *= 2
	}
	if d > BackoffCap {
		d = BackoffCap
	}
	half := d / 2
	return half + time.Duration(float64(half)*jitter)
}

// CanWriteResult is the fencing rule, as a pure decision: a worker may only
// record a task result if the task is still running under exactly the lease
// owner and fencing token it claimed with. If the lease expired and another
// worker reclaimed the task, the token moved on and the stale worker's
// write is rejected — this is what stops a zombie worker from overwriting
// the new owner's result. The same predicate is enforced in SQL
// (WHERE lease_owner=$w AND fencing_token=$t AND status='running').
func CanWriteResult(taskStatus, taskLeaseOwner string, taskFencingToken int64, workerID string, claimedToken int64) bool {
	return taskStatus == TaskRunning &&
		taskLeaseOwner != "" &&
		taskLeaseOwner == workerID &&
		taskFencingToken == claimedToken
}
