package script

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/txn2/mcp-data-platform/internal/runstate"
	"github.com/txn2/mcp-data-platform/internal/runwait"
)

// Run lifecycle statuses.
//
//   - pending: enqueued, waiting for a worker to claim it.
//   - running: a worker holds the lease and the interpreter is executing.
//   - succeeded / failed: terminal. A failed run carries the reason in Error
//     and, when the script itself failed, the Starlark backtrace with it.
//   - skipped_overlap: terminal, and never executed. A schedule came due while
//     the previous run of the same schedule was still open, and the overlap
//     policy is to skip. It is recorded as a run rather than logged because a
//     report that stopped producing is precisely what a schedule's history has
//     to show; a skip is not an outage, but it is not a run either.
//   - canceled: terminal. Somebody asked for the run to stop (#1847): a
//     pending run is never claimed, and a running one stopped at its next
//     interpreter step, keeping the outputs it had already written.
//   - skipped_backlog (runstate.StatusSkippedBacklog): terminal, and never
//     executed; an event arrived past the script's bound on waiting event
//     runs (#2332).
//   - waiting (runwait.StatusWaiting): the run did its work and waits on an
//     approval request for what it would send (#2438). It is open, held by no
//     worker, and ends approved, declined, withdrawn or expired.
const (
	RunStatusPending        = "pending"
	RunStatusRunning        = "running"
	RunStatusSucceeded      = "succeeded"
	RunStatusFailed         = "failed"
	RunStatusSkippedOverlap = "skipped_overlap"
	RunStatusCanceled       = "canceled"
)

// Run triggers: what produced the run row.
const (
	// TriggerTool marks a run requested through the run_script tool.
	TriggerTool = "tool"
	// TriggerSchedule marks a run materialized by a script's schedule. The two
	// triggers produce identical rows and execute through the same worker
	// under the script's own principal; what differs is that nobody is waiting
	// on this one, which is why a failed scheduled run notifies and a failed
	// tool run answers its caller.
	TriggerSchedule = "schedule"
	// TriggerPortal marks a run an owner asked for on the script's own page
	// (#1363). It executes exactly as the other two do — same worker, same
	// principal, same audit — and it is a distinct label because the run history is
	// read by the person who clicked it, and recording their own click as an
	// agent's tool call is a false statement about who did what.
	TriggerPortal = "portal"
	// A run a watch handler queued carries runstate.TriggerWatch (#2635).
)

// Run queue and lifecycle errors.
var (
	// ErrNoWork reports that no run was due for a claiming worker. It is the
	// normal idle outcome, not a failure.
	ErrNoWork = errors.New("no script run is due")

	// ErrLeaseLost reports that a worker tried to write to a run it no longer
	// holds, because its lease expired and another worker reclaimed the run.
	// The write is refused rather than applied: a process that lost its lease
	// is, by definition, no longer the one whose result counts.
	ErrLeaseLost = errors.New("the lease on this script run was lost")

	// ErrRunNotFound reports a lookup for a run id that does not exist.
	ErrRunNotFound = errors.New("script run not found")
)

// RunMetrics is what one execution cost, recorded on the run for capacity
// review and for sizing a script's limits against what it actually uses.
type RunMetrics struct {
	Steps      uint64 `json:"steps"`
	DurationMS int64  `json:"duration_ms"`
	Queries    int    `json:"queries"`
	Exports    int    `json:"exports"`
	// PeakMemoryBytes is the most the run was measured holding (#1861): the
	// Starlark values reachable from its frames and globals, sized at each
	// host call. It is an estimate of the interpreter's heap, not the
	// process's, and is what a run's memory budget is enforced against.
	PeakMemoryBytes int64 `json:"peak_memory_bytes,omitempty"`
	// SlowestStatement is the statement that ran longest against the timeout
	// it ran under (#2073); absent when the run issued none.
	SlowestStatement *runstate.StatementTiming `json:"slowest_statement,omitempty"`
	// Plan counts what the run planned and sent (#2438); absent when no policy
	// planned it.
	Plan *runwait.Counts `json:"plan,omitempty"`
	// Files are the file versions the run asked to have approved (#2439), for
	// those who may read what the run was given.
	Files []runwait.File `json:"files,omitempty"`
}

// RunOutput is one persisted output of a run: where it went, and what landed
// there. An output written to the portal names the stable asset the output name
// maps to and the version this run created of it; one delivered to a bucket
// names the object it wrote.
//
// One run may write the same output name to more than one destination — the
// dashboard keeps its versioned asset while an external system receives its
// file — so a recorded output is identified by the PAIR, never by the name
// alone.
type RunOutput struct {
	Name string `json:"name"`
	// CallSite is where in the script the call that wrote this output was
	// made (#1907): the source positions of the calls on the script's stack,
	// outermost first. The Flow tab draws the output on the card that wrote it
	// by it. Absent on outputs recorded before it existed.
	CallSite []string `json:"call_site,omitempty"`
	// Tool names the tool that wrote this output when a platform.call of an
	// export tool (trino_export, api_export) did, rather than platform.export
	// (#1854). Empty for platform.export and platform.publish_data.
	Tool string `json:"tool,omitempty"`
	// Destination is the named destination's name. It is empty on rows
	// written before destinations existed, which Destination() reads as the
	// portal.
	Destination string `json:"destination,omitempty"`

	// AssetID and AssetVersion identify a portal output.
	AssetID      string `json:"asset_id,omitempty"`
	AssetVersion int    `json:"asset_version,omitempty"`

	// Bucket and Key locate a delivered object. Key alone, with no bucket,
	// locates a file in the managed-resource library.
	Bucket string `json:"bucket,omitempty"`
	Key    string `json:"key,omitempty"`

	// ResourceID, ResourceURI and ResourceVersion identify a managed-resource
	// output (#1663): the file this output is, and the version this run
	// recorded. The id and the uri are the same every run, which is what that
	// destination is for; the version is what moved.
	ResourceID      string `json:"resource_id,omitempty"`
	ResourceURI     string `json:"resource_uri,omitempty"`
	ResourceVersion int    `json:"resource_version,omitempty"`
	// Scope and ScopeID are the library a managed-resource output was
	// addressed to with scope= and scope_id= (#2080), empty for the library of
	// the person the run acts for. LandedScope and LandedScopeID are the
	// library the file is in, which differs only for a file moved to another
	// library before the run wrote it.
	Scope         string `json:"scope,omitempty"`
	ScopeID       string `json:"scope_id,omitempty"`
	LandedScope   string `json:"landed_scope,omitempty"`
	LandedScopeID string `json:"landed_scope_id,omitempty"`

	Format   string `json:"format"`
	RowCount int    `json:"row_count"`

	// Tags and Metadata are what the script passed to platform.export for this
	// output (#1848), kept on the run so its outputs can be found again by
	// them without reading every asset.
	Tags     []string       `json:"tags,omitempty"`
	Metadata map[string]any `json:"metadata,omitempty"`
	// Document marks an output written verbatim from a string body rather than
	// serialized from rows, so a surface reporting the output does not describe
	// a dashboard as a zero-row table.
	Document bool `json:"document,omitempty"`
	// Refresh marks a platform.publish_data write: the run replaced the data
	// region of an existing asset rather than writing a whole output, so Bytes
	// is the payload spliced in, not the document.
	Refresh bool `json:"refresh,omitempty"`
	Bytes   int  `json:"bytes"`
	// TableChanges is what this version did to the tables registered over the
	// output's file (#1536): one sentence per table, saying it followed onto
	// the version or is pinned and now behind it. Absent when none is
	// registered. It is a change report rather than the `tables` a fetched
	// reference carries (#1666).
	TableChanges []string `json:"table_changes,omitempty"`
	// Truncated marks an export tool's output that a row or page limit cut
	// and that was written anyway under on_truncation "warn" (#2057):
	// LimitApplied is the limit, LimitSource who set it ("request" or
	// "deployment") and LimitUnit what it counts ("rows" or "pages"). A
	// scheduled run's response is read by nobody, so the run's record of its
	// outputs is where an incomplete file is seen. Absent on a complete one.
	Truncated    bool   `json:"truncated,omitempty"`
	LimitApplied int    `json:"limit_applied,omitempty"`
	LimitSource  string `json:"limit_source,omitempty"`
	LimitUnit    string `json:"limit_unit,omitempty"`
}

// destinationOf reads a recorded output's destination, treating an unset one as
// the portal: before external delivery existed the portal was the only place an
// output could land, so a row without a destination is not ambiguous.
func destinationOf(o RunOutput) string {
	if o.Destination == "" {
		return DestinationPortal
	}
	return o.Destination
}

// Run is one execution of one script version: a queue row while it is
// pending or running, and the durable history of that execution afterwards.
//
// The two roles are deliberately one table. A run's history IS its queue
// record — what was executed, with which parameters, by whose request, how
// long it took, what it wrote — and splitting them would mean copying every
// field to keep the history readable.
type Run struct {
	ID string `json:"id" example:"run_a1b2c3d4"`

	ScriptID  string `json:"script_id"`
	VersionID string `json:"version_id"`
	// ScriptName and ScriptOwner are what a person calls the script and whose
	// it is, set by ListRuns alone (#3226) so a listing across scripts names
	// every row, and empty for a run whose script is gone.
	ScriptName  string `json:"-"`
	ScriptOwner string `json:"-"`
	// Version is the version NUMBER executed, carried alongside the id so a
	// run reads as "daily-sales v3" without a second lookup.
	Version int `json:"version" example:"3"`

	Trigger string `json:"trigger" example:"tool"`
	Status  string `json:"status" example:"succeeded"`

	// ScheduleID names the schedule that materialized this run, and is empty
	// for every other trigger. It is what the single-fire guarantee is written
	// against: the run's (schedule, fire time) pair is unique, so however many
	// replicas notice the same fire, exactly one run exists for it.
	ScheduleID string `json:"schedule_id,omitempty"`

	// EventSource, EventID and Event are the webhook source and the event an
	// event run was enqueued for (#2332), empty on every other trigger. The
	// run is unique per (script, source, event id) as EventKey keeps it, so an
	// event makes one run per handler however often it is noticed (#3255).
	// Event is handed to the script as run.event.
	EventSource string         `json:"event_source,omitempty"`
	EventID     string         `json:"event_id,omitempty"`
	Event       map[string]any `json:"event,omitempty"`

	// Data is the file version a data event run was started for (#2439),
	// handed to the script as run.data: its reference, kind, name and version,
	// and who may approve it. The run that continues such a run carries it on.
	Data map[string]any `json:"data,omitempty"`

	// ProjectEvent is what happened in a project that a project event run was
	// started for (#3740), handed to the script as run.project_event: the
	// handler and the changes of one call, as the version's author may read them.
	ProjectEvent map[string]any `json:"project_event,omitempty"`

	// Call, RunAs and CallHandlerID are a watch run's (#2635): the tool call
	// it was queued for, handed to the script as run.call; the administrator
	// whose approval it runs on, and their roles; and the watch.
	Call          map[string]any  `json:"call,omitempty"`
	RunAs         *runstate.RunAs `json:"-"`
	CallHandlerID string          `json:"call_handler_id,omitempty"`

	// RequestID is the approval request a run that waits filed (#2438), kept
	// once it is decided, and ContinuesRunID the run whose approval started
	// this one. Together they are the chain a plan, its request and the run
	// that sent it read as.
	RequestID      string `json:"request_id,omitempty"`
	ContinuesRunID string `json:"continues_run_id,omitempty"`

	// Environment is the application environment the run executes in,
	// empty for the last (#2696): the version it runs is that environment's
	// pin, and platform.env reads its variables.
	Environment string `json:"environment,omitempty"`

	// Params are the bound, type-checked parameter values the run executes
	// with. They are bound once, when the run is created, so a re-read of the
	// row explains the run exactly.
	Params map[string]any `json:"params,omitempty"`

	// RequestedBy is the email of whoever asked for this run.
	RequestedBy string `json:"requested_by,omitempty" example:"jane@example.com"`

	// FireTime is the instant the run computes against, handed to the script as
	// run.fire_time. It is pinned when the run is created and never moves,
	// which is what ScheduledFor cannot promise: an infrastructure retry pushes
	// the due time out, and a run delayed that way must still produce the report
	// it was asked for rather than one shifted by the delay.
	FireTime     time.Time  `json:"fire_time"`
	ScheduledFor time.Time  `json:"scheduled_for"`
	StartedAt    *time.Time `json:"started_at,omitempty"`
	FinishedAt   *time.Time `json:"finished_at,omitempty"`

	// Attempt counts claims of this run, and LockedUntil / LockedBy carry the
	// current worker's lease. Together they are the fencing token: a write
	// from a worker whose lease expired and was reclaimed matches no row.
	Attempt     int        `json:"attempt"`
	LockedUntil *time.Time `json:"locked_until,omitempty"`
	LockedBy    string     `json:"locked_by,omitempty"`
	// Reclaims counts the claims that took this run over from a worker whose
	// lease expired (#1860), apart from Attempt, which also counts the
	// platform's own retries. The claim refuses a run whose reclaims are
	// spent, and the worker fails it instead of executing it again.
	Reclaims int `json:"reclaims"`
	// ClaimedAt is when the current attempt was claimed and HeartbeatAt when
	// its worker last reported. Together with LockedUntil they say whether
	// the run is being executed (see Liveness).
	ClaimedAt   *time.Time `json:"claimed_at,omitempty"`
	HeartbeatAt *time.Time `json:"heartbeat_at,omitempty"`
	// Attempts is how each ended attempt ended, oldest first.
	Attempts []runstate.Attempt `json:"attempts,omitempty"`
	// Cause is why a failed run failed, one of the runstate.Cause* values,
	// and empty on every other status (#1859).
	Cause string `json:"cause,omitempty"`
	// Looked is who looked at a failed run, when, and what they found
	// (#3170), nil while nobody has. Each surface that shows a run decides
	// who reads the note.
	Looked *runstate.Looked `json:"-"`
	// Reclaimed is set on a run a Claim took over from a worker whose lease
	// expired, for the worker to count; it is not stored.
	Reclaimed bool `json:"-"`

	Error        string      `json:"error,omitempty"`
	Log          string      `json:"log,omitempty"`
	LogTruncated bool        `json:"log_truncated,omitempty"`
	Metrics      RunMetrics  `json:"metrics"`
	Outputs      []RunOutput `json:"outputs,omitempty"`

	// Result is the JSON value the run handed back with platform.result
	// (#1845): a small answer for its caller, kept on the run and nowhere
	// else. Absent when the script set none.
	Result json.RawMessage `json:"result,omitempty" swaggertype:"object"`
	// Progress is the latest platform.progress report (#1847), written while
	// the run executes; Log carries what it has printed so far until the run
	// finishes and records the whole.
	Progress *RunProgress `json:"progress,omitempty"`
	// CancelRequestedAt and CancelRequestedBy record a request to stop a
	// running run, which its worker acts on at its next report.
	CancelRequestedAt *time.Time `json:"cancel_requested_at,omitempty"`
	CancelRequestedBy string     `json:"cancel_requested_by,omitempty"`

	// StateRevision and StateRead are the script's state as it stood when the
	// run was created, or claimed when it waited its turn behind another run
	// of the script (#1537, #2913): the revision, and the object handed to the
	// script as run.state. Both are pinned on the row as Params are,
	// because the state read is an input of the run: a re-read of the row
	// explains the run, and a run delayed past a reset still executes against
	// what it recorded and then fails at its write.
	StateRevision int64          `json:"state_revision"`
	StateRead     map[string]any `json:"state_read,omitempty"`
	// StateWritten and StateRevisionWritten are what a succeeded run saved
	// with platform.save_state and the revision that write produced. Both are
	// absent on a run that saved nothing, and on one whose write was refused.
	StateWritten         map[string]any `json:"state_written,omitempty"`
	StateRevisionWritten int64          `json:"state_revision_written,omitempty"`
	// StateCheckpoint is true when StateWritten is the run's last
	// platform.checkpoint, committed because the run failed or was halted,
	// or succeeded without a save_state (#2003).
	StateCheckpoint bool `json:"state_checkpoint,omitempty"`

	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// Terminal reports whether the run has finished, however it ended. A skipped
// overlap is terminal on arrival: it names a fire that will not be executed,
// so nothing is ever going to move it.
func (r *Run) Terminal() bool {
	return r.Status == RunStatusSucceeded || r.Status == RunStatusFailed ||
		r.Status == RunStatusSkippedOverlap || r.Status == RunStatusCanceled || r.Status == runstate.StatusSkippedBacklog ||
		runwait.AnsweredStatus(r.Status)
}

// Settled reports whether nothing is executing or queued for the run: it
// ended, or it waits on a person (#2438), which no caller is held open for.
func (r *Run) Settled() bool { return r.Terminal() || r.Status == runwait.StatusWaiting }

// Output returns the recorded output this run wrote under one name to one
// destination, or nil. A worker consults it before writing: an output this run
// already persisted must not be written twice when the run is reclaimed after a
// crash.
//
// The lookup is by the pair because the name alone is not the identity of a
// write. One result may be both versioned as a portal asset and delivered to a
// bucket, and matching on the name would report the second write as already
// done and silently skip it.
func (r *Run) Output(name, destination string) *RunOutput {
	for i := range r.Outputs {
		if r.Outputs[i].Name == name && destinationOf(r.Outputs[i]) == destination {
			return &r.Outputs[i]
		}
	}
	return nil
}

// Lease is one worker's claim on one run, and the fencing token every write
// against that run carries.
func (r *Run) Lease() RunLease {
	return RunLease{RunID: r.ID, Worker: r.LockedBy, Attempt: r.Attempt}
}

// RunLease identifies the holder of a claim. Every mutating store call takes
// one, and a call whose lease no longer matches the row is refused with
// ErrLeaseLost rather than overwriting the work of the worker that took over.
type RunLease struct {
	RunID   string
	Worker  string
	Attempt int
}

// RunResult is the terminal outcome of one attempt, as the worker reports it.
type RunResult struct {
	// Status is RunStatusSucceeded, RunStatusFailed, RunStatusCanceled, or
	// runwait.StatusWaiting for a run that filed RequestID and waits on it.
	Status    string
	RequestID string
	// Error is the failure message, carrying the Starlark backtrace when the
	// script itself failed.
	Error        string
	Log          string
	LogTruncated bool
	Metrics      RunMetrics
	// State is the object the run staged with platform.save_state, nil when
	// it saved nothing. The store applies it only to a succeeded run, with a
	// compare-and-set on the revision the run read, in the transaction that
	// records the status.
	State *StateWrite
	// Checkpoint is the last platform.checkpoint, nil when it made none
	// (#2003). The store applies it when the run fails or is halted, and when
	// it succeeds with no State, with the same compare-and-set.
	Checkpoint *StateWrite
	// Result is the value the run handed back with platform.result, nil when
	// it set none (#1845), and Progress its last platform.progress report.
	Result   json.RawMessage
	Progress *RunProgress
	// Cause is why a failed run failed, one of the runstate.Cause* values;
	// empty on success. A failed result with no cause is recorded as the
	// script's.
	Cause string
}

// RefuseRun reports why the platform must not execute this script, or nil when
// a run is admitted.
//
// It lives in the domain because it is the one rule every path into execution
// answers to — run_script, the scheduler, and the worker at claim time — so a
// second producer of runs cannot arrive with a second, slightly different idea
// of what is executable. It is checked when a run is executed, not only when it
// is queued, because between the two a script can be disabled or retired.
func RefuseRun(sc *Script) error {
	switch {
	case sc == nil:
		return errors.New("the script does not exist")
	case sc.Library:
		return errLibraryNotRun
	case !sc.Enabled:
		return errors.New("the script is disabled")
	case sc.Status == StatusSuperseded:
		return fmt.Errorf("the script was superseded by %q", sc.SupersededBy)
	case sc.Status == StatusDeprecated:
		return errors.New("the script is deprecated and must not be executed")
	}
	return nil
}

// DraftSource resolves the code a draft acts on: the edit when one was sent,
// and the stored version otherwise.
//
// It is the domain's rule rather than each surface's because the two surfaces
// that ask for a draft — manage_script and the portal editor — disagreed about
// it: the tool arm passed the stored version and ignored the source it was
// given, so an author iterating over MCP read a log produced by code they had
// not submitted (#1413). Executing an unsaved edit is the whole purpose of a
// draft, and sending no source is how a script nobody has edited is dry-run.
func DraftSource(sent string, sc *Script) string {
	if sent != "" {
		return sent
	}
	if sc == nil {
		return ""
	}
	return sc.Source
}

// RefuseDraftRun reports why a draft run of this script would be refused, or
// nil when one would be admitted.
//
// It is deliberately not RefuseRun: a draft executes as its author, inline,
// while they iterate — so a deprecated script may still be draft-run by the
// person fixing it, and the refusals speak to an author rather than a caller.
func RefuseDraftRun(sc *Script) error {
	switch {
	case sc == nil:
		return errors.New("the script does not exist")
	case sc.Library:
		return errLibraryNotRun
	case !sc.Enabled:
		return errors.New("this script is disabled; enable it before running a draft")
	case sc.Status == StatusSuperseded:
		return fmt.Errorf("this script was superseded by %q; run that one instead", sc.SupersededBy)
	}
	return nil
}

// RunFilter selects runs for a history listing.
type RunFilter struct {
	// ScriptID scopes the listing to one script; empty lists across scripts.
	ScriptID string
	// ScriptIDs scopes the listing to a set of scripts, which is how a caller
	// reads the runs of everything they own in one query rather than one query
	// per script. An EMPTY, non-nil slice means "no scripts" and matches
	// nothing — the distinction matters, because a caller who owns nothing must
	// not fall through to a listing across every script on the platform.
	ScriptIDs []string
	// Status scopes the listing to one lifecycle status.
	Status string
	// RequestedBy scopes the listing to the runs one caller asked for (#1848):
	// an application reading back the outputs of the runs it started.
	RequestedBy string
	// Live scopes the listing to runs that have not ended: pending and
	// running (#1860).
	Live bool
	// Limit caps the rows returned; zero means the store default. Offset
	// skips that many of the newest matches first, for a paged history.
	Limit  int
	Offset int
}

// RunStore is the queue and the history of script runs.
//
// The queue half follows the shape the platform's other durable queues use: a
// claim that folds crashed-worker recovery into its own predicate (a lease
// that expired makes the row claimable again), so there is no reaper process
// and no leader election, and any number of replicas can run a worker.
type RunStore interface {
	// Enqueue inserts a pending run, assigning ID when empty.
	Enqueue(ctx context.Context, r *Run) error

	// GetRun returns one run by id, or ErrRunNotFound.
	GetRun(ctx context.Context, id string) (*Run, error)

	// ListRuns returns runs matching the filter, newest first, each with its
	// script's name and owner.
	ListRuns(ctx context.Context, filter RunFilter) ([]Run, error)

	// Claim takes the next due run for worker, holding it for lease. It
	// returns ErrNoWork when nothing is due. A running run whose lease
	// expired is due only while its reclaims are under maxReclaims; one
	// taken over that way comes back with Reclaimed set and the dead
	// attempt recorded in its history.
	Claim(ctx context.Context, worker string, lease time.Duration, maxReclaims int) (*Run, error)

	// FailAbandoned fails every running run whose lease expired with its
	// reclaims spent (#1860), recording the dead holder, and returns them. It
	// is the half of the reclaim cap no surviving worker of the run has to
	// perform: any worker's loop does it.
	FailAbandoned(ctx context.Context, maxReclaims int) ([]Run, error)

	// RecordOutput appends one persisted output to the run. It is written as
	// soon as the output exists, not at the end of the run, so a reclaimed run
	// can tell what it already wrote.
	RecordOutput(ctx context.Context, lease RunLease, out RunOutput) error

	// Finish records a terminal result for the claimed run.
	Finish(ctx context.Context, lease RunLease, res RunResult) error

	// Retry returns the claimed run to pending, due after backoff, recording
	// how the attempt ended (runstate.AttemptRetried, AttemptReleased or
	// AttemptShed) and why. Reserved for infrastructure failures: what the
	// script reports is final for its run, since a script that already wrote
	// an output must not be executed again on the platform's own initiative.
	Retry(ctx context.Context, lease RunLease, outcome, reason string, backoff time.Duration) error

	// PurgeRuns deletes terminal runs older than retention, returning the
	// number removed.
	PurgeRuns(ctx context.Context, retention time.Duration) (int64, error)

	// RecordProgress writes what the claimed run has reported so far -- its
	// latest progress and the log it has printed -- and answers whether a
	// cancel has been requested for it, and by whom (#1847).
	RecordProgress(ctx context.Context, lease RunLease, live RunLive) (cancelRequested bool, by string, err error)

	// CancelRun stops a run on behalf of by: a pending run becomes canceled
	// and is never claimed, a running one is marked for its worker to stop,
	// and a finished one is left as it is. A running run whose worker is gone
	// -- its lease expired, or it has not reported for
	// runstate.HeartbeatStaleAfter -- is canceled directly, since no worker
	// will observe the mark (#1860). It returns the status the run had when
	// the request arrived and the status it has now, or ErrRunNotFound for an
	// unknown id.
	CancelRun(ctx context.Context, id, by string) (prior, now string, err error)
}
