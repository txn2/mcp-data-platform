// Package runstate is the vocabulary of a managed-script run's queue history
// (#1859, #1860): how each attempt ended, why a failed run failed and whether
// running it again is expected to help, and what a running run's worker is
// doing, and how near its slowest statement came to its timeout (#2073). It is
// its own package so the run record in pkg/script can carry it
// without growing that package's public surface, and so the store, the worker,
// the tool layer and the portal all spell it one way.
package runstate

import "time"

// How an attempt of a run ended (#1860), as its history records it.
const (
	// AttemptFinished is an attempt that recorded the run's verdict:
	// succeeded, failed or canceled.
	AttemptFinished = "finished"
	// AttemptRetried is an attempt that failed on a platform fault and put the
	// run back on the queue under the attempt budget.
	AttemptRetried = "retried"
	// AttemptReleased is an attempt its worker handed back at shutdown.
	AttemptReleased = "released"
	// AttemptShed is an attempt its worker stopped and requeued to relieve
	// memory while other runs executed beside it.
	AttemptShed = "shed"
	// AttemptLeaseExpired is an attempt whose worker stopped without reporting
	// a result: its lease ran out with the run still marked running, which is
	// what an OOM kill, a crash or a lost node leaves behind.
	AttemptLeaseExpired = "lease_expired"
	// AttemptUnresponsive is an attempt a cancel ended because its worker had
	// stopped reporting while its lease still ran.
	AttemptUnresponsive = "unresponsive"
)

// Why a failed run failed (#1859), which decides whether running it again is
// expected to succeed.
const (
	// CauseScript is a failure the script produced: an evaluation error, a
	// fail(), an argument a binding refused, a limit it exceeded. A script
	// that reads the outside world can fail once and succeed on its next run,
	// so this names where the failure was raised, not that it will repeat
	// (#1935).
	CauseScript = "script"
	// CauseUpstream is a failure whose cause is outside the script and
	// usually temporary: an upstream that timed out, dropped the connection,
	// kept refusing with 429 or 503 past the host's retries, or answered the
	// call the script made last with a 5xx or 429 before the script failed
	// (#1935).
	CauseUpstream = "upstream"
	// CauseTransient is a failure the script itself declared temporary with
	// fail(..., retryable=True) (#1935).
	CauseTransient = "transient"
	// CauseMemory is a run stopped for holding more memory than its budget,
	// or more than its replica could give it (#1861).
	CauseMemory = "memory"
	// CauseWorkerLost is a run whose workers kept stopping without reporting
	// a result until its reclaims were spent (#1860).
	CauseWorkerLost = "worker_lost"
	// CausePlatform is a platform fault: the run's session or its script
	// could not be opened or read past the attempt budget, or a call met the
	// platform before it had finished starting (#2982). Running again is
	// expected to pass.
	CausePlatform = "platform"
	// CauseStateConflict is a run whose platform.save_state was refused
	// because another run of the script saved first (#1537). Its outputs
	// stand; run again, it reads the state the other run saved.
	CauseStateConflict = "state_conflict"
	// CauseRefused is a run the platform did not execute: the script changed
	// after the run was queued (disabled, deprecated, superseded or made a
	// library, #2876), the person it acts for was set to No access (#2269), or
	// a schedule's fires may not run the script (#2936), or the script or the
	// version the run was queued against was deleted. Nothing in the script failed.
	CauseRefused = "refused"
)

// CauseRetryable reports whether a run that failed for cause is expected to
// succeed when it runs again unchanged: an upstream that was unavailable, a
// failure the script declared temporary, a state another run moved first, or
// a platform fault (#2982).
// The platform never runs one again on its own; this is what the owner and an
// agent are told.
func CauseRetryable(cause string) bool {
	return cause == CauseUpstream || cause == CauseTransient || cause == CauseStateConflict || cause == CausePlatform
}

// DefaultMaxReclaims is how many times a run is taken over from a worker whose
// lease expired before it is failed instead (scripts.worker.max_reclaims). A
// run that kills its worker kills the next one too, so the bound is small.
const DefaultMaxReclaims = 2

// HeartbeatStaleAfter is how long a running run's worker may go without
// reporting before the run reads as unresponsive and a cancel ends it directly
// (#1860). A worker reports every two seconds whatever the script is doing, so
// this is fifteen missed reports.
const HeartbeatStaleAfter = 30 * time.Second

// What a running run's holder is doing, as Liveness reports it.
const (
	// LivenessExecuting is a run whose worker holds the lease and reports.
	LivenessExecuting = "executing"
	// LivenessUnresponsive is a run whose worker holds the lease but has not
	// reported for HeartbeatStaleAfter: most often a replica that was killed,
	// whose lease has not yet run out.
	LivenessUnresponsive = "unresponsive"
	// LivenessLeaseExpired is a run whose lease ran out with no worker
	// holding it; the next claim takes it over, or fails it once its
	// reclaims are spent.
	LivenessLeaseExpired = "lease_expired"
)

// Attempt is one ended attempt of a run.
type Attempt struct {
	Attempt   int        `json:"attempt"`
	Worker    string     `json:"worker"`
	ClaimedAt *time.Time `json:"claimed_at,omitempty"`
	EndedAt   *time.Time `json:"ended_at,omitempty"`
	// Outcome is one of the Attempt* values.
	Outcome string `json:"outcome"`
	// Error is the failure or reason the attempt ended on, when it had one.
	Error string `json:"error,omitempty"`
}

// StatementTiming is how long one trino_query or trino_execute call of a run
// took against the timeout it ran under (#2073), so an owner sees a statement
// approaching its limit before a run fails on it.
type StatementTiming struct {
	Tool      string `json:"tool"`
	ElapsedMS int64  `json:"elapsed_ms"`
	LimitMS   int64  `json:"limit_ms"`
	// LimitSource is where the limit came from: default, requested,
	// run_remaining when the run's deadline was nearer, or clamped when a
	// version saved before the ceiling was enforced asked for more (#2085).
	LimitSource string `json:"limit_source"`
	// Share is ElapsedMS over LimitMS, to two decimals. ElapsedMS spans every
	// attempt of a read the host issued again, so a share over 1 without
	// TimedOut is such a read rather than a statement stopped by its limit.
	Share float64 `json:"share_of_limit"`
	// TimedOut is true when the statement was stopped by its limit.
	TimedOut bool `json:"timed_out,omitempty"`
	// QueryID is the id Trino gave the statement, known for one that failed.
	QueryID  string   `json:"query_id,omitempty"`
	CallSite []string `json:"call_site,omitempty"`
}
