package scripthttp

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/txn2/mcp-data-platform/internal/application/appenv"
	"github.com/txn2/mcp-data-platform/internal/automation/runagain"
	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/internal/openrun"
	"github.com/txn2/mcp-data-platform/internal/platform/runcontrol"
	"github.com/txn2/mcp-data-platform/internal/platform/runlooked"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptgrant"
	"github.com/txn2/mcp-data-platform/internal/reqlog"
	"github.com/txn2/mcp-data-platform/pkg/script"
)

// Running a script from the portal (#1363).
//
// The page already showed the contract, the parameters, and the run history,
// and offered no way to run any of it: an owner who wanted fresh output before
// the next scheduled fire had to leave and ask an agent to call run_script.
// This route is that action, and it is deliberately the same action — it
// queues a run of the latest saved version and returns its id, so the worker
// executes it under the script principal exactly as a scheduled fire is
// executed. There is one path into execution, and this is not a second one.
//
// It grants nothing. Whether a run is admitted at all is script.RefuseRun's
// answer, the same one the contract document reports and run_script obeys, so
// this route cannot run something those two call unrunnable.

// maxRunBodyBytes bounds a run request. The body is a set of scalars against a
// declared parameter contract, so this is generous for anything legitimate and
// small enough that an authenticated non-administrator cannot make the decoder
// materialize a payload of consequence.
const maxRunBodyBytes = 64 << 10

// runRequest is a request for one run: the values to bind, and nothing else.
type runRequest struct {
	Params map[string]any `json:"params,omitempty"`
}

// runResponse identifies a queued run: the answer to a request that did not
// wait, or whose wait ran out before the run finished. A run that finished
// inside the wait is answered with the run itself (#1845).
type runResponse struct {
	RunID   string `json:"run_id" example:"run_a1b2c3d4"`
	Status  string `json:"status" example:"pending"`
	Version int    `json:"version" example:"3"`
	// Message states what was queued, in the owner's terms.
	Message string `json:"message"`
}

// portalRunScript queues one run of a script's latest saved version.
//
// @Summary      Run a script
// @Description  Queues one run of the latest saved version of a script the caller owns or was granted, binding the supplied parameters against its contract. A parameter bound to caller.<claim> takes the caller's claim (an API key's attribute): a value for it in the body is refused with 400, and a caller without the claim is refused with 403. The run is executed by a worker under the script's own identity, exactly as a scheduled fire is, and appears in the script's run history. A disabled or retired script is refused, in the run gate's own words. With wait, the request holds for up to that many seconds (at most 300): a run that finishes in time is answered 200 with the run itself, including the value it returned with platform.result, its outputs and its error; otherwise, and without wait, 202 with the run id to follow.
// @Tags         Scripts
// @Accept       json
// @Produce      json
// @Param        id    path   string      true   "Script ID"
// @Param        wait  query  int         false  "Seconds to wait for the run to finish (0-300)"
// @Param        run   body   runRequest  false  "Parameter values"
// @Success      200  {object}  portalRunDetail
// @Success      202  {object}  runResponse
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/scripts/{id}/runs [post]
func (h *Handler) portalRunScript(w http.ResponseWriter, r *http.Request, user *PortalIdentity) {
	sc, ok := h.runnableScript(w, r, user)
	if !ok {
		return
	}
	wait, ok := waitFor(w, r)
	if !ok {
		return
	}
	req, ok := decodeRunRequest(w, r)
	if !ok {
		return
	}
	version, ok := h.admittedVersion(w, r, sc)
	if !ok {
		return
	}
	h.runWith(w, r, queuedRun{script: sc, version: version, params: req.Params, user: user}, wait)
}

// RunAgain starts the script in the path as the run route does, with what an
// earlier run was started for (#3417). Whether the caller reads that run is
// asked before.
func (h *Handler) RunAgain(w http.ResponseWriter, r *http.Request, params map[string]any, of runagain.For) {
	user := h.deps.PortalUser(r)
	if user == nil {
		httpjson.WriteError(w, http.StatusUnauthorized, "authentication required")
		return
	}
	sc, ok := h.runnableScript(w, r, user)
	if !ok {
		return
	}
	if version, ok := h.admittedVersion(w, r, sc); ok {
		h.runWith(w, r, queuedRun{script: sc, version: version, params: params, user: user, of: of}, 0)
	}
}

// runWith binds the values and queues the run, answering it when it finishes
// inside the wait.
func (h *Handler) runWith(w http.ResponseWriter, r *http.Request, asked queuedRun, wait time.Duration) {
	params, err := scriptgrant.BindCaller(asked.version.Params, asked.params, asked.user.Claims)
	if errors.Is(err, scriptgrant.ErrClaimMissing) {
		httpjson.WriteError(w, http.StatusForbidden, err.Error())
		return
	}
	if err != nil {
		httpjson.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	asked.params = params
	run, ok := h.enqueueRun(w, r, asked)
	if !ok {
		return
	}
	if wait > 0 {
		finished, done, err := runcontrol.AwaitRun(r.Context(), h.deps.Runs, run, wait, runcontrol.PollEvery)
		if err != nil {
			slog.Warn("scripts: reading a run while waiting on it failed", "run_id", run.ID, "error", logsan.SanitizeForLog(err.Error()))
		}
		if done {
			httpjson.WriteJSON(w, http.StatusOK, detailRun(finished))
			return
		}
	}
	httpjson.WriteJSON(w, http.StatusAccepted, runResponse{
		RunID: run.ID, Status: run.Status, Version: run.Version,
		Message: "Queued. It appears in this script's run history and updates as it progresses.",
	})
}

// waitFor reads the wait query parameter: absent is no wait, and a value past
// runcontrol.MaxWaitSeconds is held to it rather than refused, which is what
// run_script does with wait_seconds.
func waitFor(w http.ResponseWriter, r *http.Request) (time.Duration, bool) {
	raw := r.URL.Query().Get("wait")
	if raw == "" {
		return 0, true
	}
	seconds, err := strconv.Atoi(raw)
	if err != nil || seconds < 0 {
		httpjson.WriteError(w, http.StatusBadRequest, "wait must be a whole number of seconds, 0 to "+
			strconv.Itoa(runcontrol.MaxWaitSeconds))
		return 0, false
	}
	return time.Duration(min(seconds, runcontrol.MaxWaitSeconds)) * time.Second, true
}

// cancelResponse is what a cancel did.
type cancelResponse struct {
	RunID string `json:"run_id" example:"run_a1b2c3d4"`
	// Status is the run's status after the request: canceled when it ended
	// here, running while its worker is still to stop it.
	Status string `json:"status" example:"running"`
	// Outcome is canceled (it had not started and will not), requested (it
	// is running and ends canceled within seconds), canceled_orphaned (its
	// worker had stopped reporting, so it was ended directly, #1860) or
	// already_finished.
	Outcome string `json:"outcome" example:"requested"`
	Message string `json:"message"`
}

// portalCancelRun stops a run (#1847).
//
// @Summary      Cancel a script run
// @Description  Stops a run. A queued run is canceled and never starts; a running one ends canceled within seconds, keeping the outputs it already wrote; a finished one is left as it is, which the answer says. Restricted to the script's owner, to administrators, and to whoever requested that run.
// @Tags         Scripts
// @Produce      json
// @Param        id     path  string  true  "Script ID"
// @Param        runID  path  string  true  "Run ID"
// @Success      200  {object}  cancelResponse
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/scripts/{id}/runs/{runID}/cancel [post]
func (h *Handler) portalCancelRun(w http.ResponseWriter, r *http.Request, user *PortalIdentity) {
	run, ok := h.ReadableRun(w, r, user)
	if !ok {
		return
	}
	prior, now, err := h.deps.Runs.CancelRun(r.Context(), run.ID, user.Owner())
	if errors.Is(err, script.ErrRunNotFound) {
		httpjson.WriteError(w, http.StatusNotFound, errRunNot)
		return
	}
	if err != nil {
		httpjson.WriteError(w, http.StatusInternalServerError, "failed to cancel the run")
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, cancelResponse{
		RunID: run.ID, Status: now,
		Outcome: string(runcontrol.OutcomeOf(prior, now)), Message: runcontrol.CancelMessage(prior, now),
	})
}

// auditToolLookedAt is the tool name marking a run as looked at is recorded
// under.
const auditToolLookedAt = "script_run_looked_at"

// lookedRequest is what somebody who looked at a failed run found.
type lookedRequest struct {
	Note string `json:"note" example:"The inventory query passed the 30 second limit. Split it by warehouse."`
}

// portalMarkLookedAt records that the caller looked at a failed run (#3170).
//
// @Summary      Mark a failed run as looked at
// @Description  Records on a failed run that the caller looked at it, with a note of what they found (required, plain text, at most 2000 characters), and answers the run. The script no longer counts as failing for that run, and its next failed run starts a new failure. Marking a run again replaces who, when and the note. Restricted to the script's owner and administrators. Every reader of the run is shown who looked and when; the note is shown to the readers of the whole run.
// @Tags         Scripts
// @Accept       json
// @Produce      json
// @Param        id     path  string         true  "Script ID"
// @Param        runID  path  string         true  "Run ID"
// @Param        body   body  lookedRequest  true  "What was found"
// @Success      200  {object}  portalRunDetail
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      409  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/scripts/{id}/runs/{runID}/looked [put]
func (h *Handler) portalMarkLookedAt(w http.ResponseWriter, r *http.Request, user *PortalIdentity) {
	var body lookedRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxRunBodyBytes)).Decode(&body); err != nil {
		httpjson.WriteError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	run, sc, err := h.deps.Looked.Mark(r.Context(), runlooked.Request{
		RunID: r.PathValue(pathRunID), ScriptID: r.PathValue(pathID), Note: body.Note, By: user.Owner(),
		May: func(sc *script.Script) bool { return ownsScript(sc, user) }, Visible: true,
	})
	if err != nil {
		writeLookedError(w, r, err)
		return
	}
	h.auditScriptAct(r, user, scriptAct{tool: auditToolLookedAt, scriptID: sc.ID}, map[string]any{"run_id": run.ID}, nil)
	if adminsOnly(run, user) {
		httpjson.WriteJSON(w, http.StatusOK, readerDetail(run))
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, detailRun(run))
}

// portalMarkRunLookedAt is portalMarkLookedAt where only the run is known, for
// a list of runs (#3401).
//
// @Summary      Mark a failed run as looked at, by its id alone
// @Description  Records on a failed run that the caller looked at it, with a note of what they found (required, plain text, at most 2000 characters), and answers the run. The script no longer counts as failing for that run, and its next failed run starts a new failure. Marking a run again replaces who, when and the note. Restricted to the script's owner and administrators. Every reader of the run is shown who looked and when; the note is shown to the readers of the whole run.
// @Tags         Scripts
// @Accept       json
// @Produce      json
// @Param        runID  path  string         true  "Run ID"
// @Param        body   body  lookedRequest  true  "What was found"
// @Success      200  {object}  portalRunDetail
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      409  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/scripts/runs/{runID}/looked [put]
func (h *Handler) portalMarkRunLookedAt(w http.ResponseWriter, r *http.Request, user *PortalIdentity) {
	h.portalMarkLookedAt(w, r, user)
}

// writeLookedError answers why a run was not recorded as looked at.
func writeLookedError(w http.ResponseWriter, r *http.Request, err error) {
	status := http.StatusInternalServerError
	switch {
	case errors.Is(err, runlooked.ErrNote):
		status = http.StatusBadRequest
	case errors.Is(err, runlooked.ErrForbidden):
		status = http.StatusForbidden
	case errors.Is(err, runlooked.ErrNotFound), errors.Is(err, runlooked.ErrOff):
		status = http.StatusNotFound
	case errors.Is(err, runlooked.ErrNotFailed):
		status = http.StatusConflict
	default:
		reqlog.Failed(r, "scripts: recording a run as looked at failed", err)
		httpjson.WriteError(w, status, "failed to record the run as looked at")
		return
	}
	httpjson.WriteError(w, status, err.Error())
}

// decodeRunRequest reads the parameter values, treating an absent body as no
// values: a script whose parameters are all optional is run by asking for a
// run, with nothing to say about it.
func decodeRunRequest(w http.ResponseWriter, r *http.Request) (runRequest, bool) {
	var req runRequest
	if r.ContentLength == 0 {
		return req, true
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxRunBodyBytes)).Decode(&req); err != nil {
		httpjson.WriteError(w, http.StatusBadRequest, "invalid request body")
		return req, false
	}
	return req, true
}

// admittedVersion is the version a run requested right now would execute —
// the script's latest saved version — or a refusal written to w.
//
// The refusal is script.RefuseRun's, verbatim. It is the gate's own reading of
// the same question — disabled, superseded, deprecated — so this route and the
// contract document the page is rendered from cannot disagree about whether a
// run would happen.
func (h *Handler) admittedVersion(w http.ResponseWriter, r *http.Request, sc *script.Script) (*script.Version, bool) {
	if err := script.RefuseRun(sc); err != nil {
		httpjson.WriteError(w, http.StatusBadRequest, err.Error())
		return nil, false
	}
	number, err := h.deps.Handlers.RunVersion(r.Context(), sc)
	if err != nil && !errors.Is(err, appenv.ErrRead) {
		httpjson.WriteError(w, http.StatusConflict, err.Error())
		return nil, false
	}
	if err != nil {
		httpjson.WriteError(w, http.StatusInternalServerError, "failed to read the script's environment")
		return nil, false
	}
	v, err := h.deps.Versions.GetVersion(r.Context(), sc.ID, number)
	if err != nil {
		httpjson.WriteError(w, http.StatusInternalServerError, "failed to read the script's current version")
		return nil, false
	}
	if v == nil {
		httpjson.WriteError(w, http.StatusInternalServerError, "the script's current version is missing from its history")
		return nil, false
	}
	return v, true
}

// queuedRun is what one run request resolved to: which code, with which
// values, for whom.
type queuedRun struct {
	script  *script.Script
	version *script.Version
	params  map[string]any
	user    *PortalIdentity
	// of is what an earlier run was started for, on a run that repeats it.
	of runagain.For
}

// enqueueRun mints the run identity and puts the run on the queue.
//
// Enqueuing wakes a worker; nothing is executed here.
func (h *Handler) enqueueRun(
	w http.ResponseWriter,
	r *http.Request,
	req queuedRun,
) (*script.Run, bool) {
	run, err := runcontrol.NewRun(req.version, script.TriggerPortal, req.user.Owner(), req.params)
	if err != nil {
		httpjson.WriteError(w, http.StatusInternalServerError, "failed to queue the run")
		return nil, false
	}
	run.Event, run.Data, run.ProjectEvent = req.of.Event, req.of.Data, req.of.ProjectEvent
	if err := h.deps.Runs.Enqueue(r.Context(), run); err != nil {
		// An exclusive script with a run still open (#1986): nothing was
		// queued, and the refusal names the run so the owner can wait for it
		// or cancel it.
		if openErr := (*openrun.Error)(nil); errors.As(err, &openErr) {
			httpjson.WriteError(w, http.StatusConflict, openErr.Error())
			return nil, false
		}
		httpjson.WriteError(w, http.StatusInternalServerError, "failed to queue the run")
		return nil, false
	}
	return run, true
}
