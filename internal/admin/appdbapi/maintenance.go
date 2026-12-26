package appdbapi

import (
	"context"
	"log/slog"
	"net/http"
	"runtime/debug"
	"time"

	"github.com/txn2/mcp-data-platform/internal/appdbops/maintruns"

	"github.com/txn2/mcp-data-platform/internal/appdbops"
	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/pkg/audit"
)

// maintenanceRequest is one maintenance command.
type maintenanceRequest struct {
	// Command is analyze, vacuum, vacuum_full or reindex.
	Command string `json:"command"`
	// Table is table or schema.table; analyze and vacuum act on the whole
	// database without one.
	Table          string `json:"table,omitempty"`
	TimeoutSeconds int    `json:"timeout_seconds,omitempty"`
	// Background answers 202 at once and lets the command run on (#3469): a
	// proxy in front of the platform ends a request long before a large table
	// is cleaned up, and that would stop the command.
	Background bool `json:"background,omitempty"`
}

// maintenanceStarted is a command that runs on. Its id is the one GET
// .../maintenance lists it under once it ended.
type maintenanceStarted struct {
	ID        string    `json:"id" example:"9f1c..."`
	Status    string    `json:"status" enums:"running" example:"running"`
	Statement string    `json:"statement" example:"VACUUM (ANALYZE) \"orders\""`
	StartedAt time.Time `json:"started_at"`
	// StopsAfterSeconds is when it is stopped at the latest.
	StopsAfterSeconds int `json:"stops_after_seconds" example:"600"`
}

// maintenanceProblem is a command that was not done, with why.
type maintenanceProblem struct {
	httpjson.ProblemDetail
	Reason string `json:"reason" enums:"table_in_use,too_long,stopped,failed" example:"table_in_use"`
	// Said is what the database said, for the administrator who asked.
	Said string `json:"said,omitempty" example:"PostgreSQL said: canceling statement due to lock timeout"`
}

// maintenance handles POST .../appdb/{name}/maintenance.
//
// @Summary      Run maintenance on an application database
// @Description  Runs analyze, vacuum (with ANALYZE), vacuum_full (VACUUM FULL, which holds an ACCESS EXCLUSIVE lock on the table while it rewrites it) or reindex (REINDEX TABLE CONCURRENTLY) outside a transaction, as the connection's own login, under a 5 second lock_timeout. vacuum_full and reindex need a table. It is stopped after timeout_seconds, 600 without one and 3600 at most. With background true the answer is 202 at once and the command runs on: GET .../maintenance lists it while it runs and, under the id answered here, when it ended. A command that was not done answers with reason: table_in_use, too_long, stopped (somebody canceled it) or failed. Creating or dropping an index is a schema change and is refused naming manage_schema.
// @Tags         Connections
// @Accept       json
// @Produce      json
// @Param        name  path  string              true  "Application database connection name"
// @Param        body  body  maintenanceRequest  true  "The command"
// @Success      200  {object}  appdbops.Outcome
// @Success      202  {object}  maintenanceStarted
// @Failure      400  {object}  maintenanceProblem
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      409  {object}  httpjson.ProblemDetail  "The connection waits for a secret that has no value yet"
// @Failure      503  {object}  maintenanceProblem
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/connection-instances/appdb/{name}/maintenance [post]
func (h *handler) maintenance(w http.ResponseWriter, r *http.Request) {
	kit, name, ok := h.kitFor(w, r)
	if !ok {
		return
	}
	var req maintenanceRequest
	if !decode(w, r, &req) {
		return
	}
	timeout := defaultMaintenance
	if req.TimeoutSeconds > 0 {
		timeout = min(time.Duration(req.TimeoutSeconds)*time.Second, maxMaintenance)
	}
	run := maintenanceRun{h: h, kit: kit, id: audit.NewEventID(), req: appdbops.Request{
		Connection: name, Command: req.Command, Table: req.Table, Timeout: timeout,
	}}
	if req.Background {
		h.startMaintenance(w, r, run)
		return
	}
	out, err := run.do(r)
	if err != nil {
		problem := maintenanceProblem{ProblemDetail: httpjson.Problem(failureStatus(err), err.Error())}
		problem.Reason, problem.Said = maintruns.ReasonOf(err)
		httpjson.WriteProblem(w, problem.Status, problem)
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, out)
}

// startMaintenance answers that the command runs, and lets it: the request's
// end does not stop it, its timeout does. What cannot run is refused first.
func (*handler) startMaintenance(w http.ResponseWriter, r *http.Request, run maintenanceRun) {
	stmt, err := appdbops.Statement(run.req.Command, run.req.Table)
	if err != nil {
		httpjson.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	detached := r.Clone(context.WithoutCancel(r.Context()))
	go func() {
		defer func() {
			if p := recover(); p != nil {
				slog.Error("application database maintenance panicked", "connection", logsan.SanitizeForLog(run.req.Connection), "stack", string(debug.Stack()))
			}
		}()
		_, _ = run.do(detached) // how it ended is in the audit log
	}()
	httpjson.WriteJSON(w, http.StatusAccepted, maintenanceStarted{
		ID: run.id, Status: "running", Statement: stmt, StartedAt: time.Now().UTC(), StopsAfterSeconds: int(run.req.Timeout.Seconds()),
	})
}

// maintenanceRun is one command, recorded under id when it ended.
type maintenanceRun struct {
	h   *handler
	kit Kit
	id  string
	req appdbops.Request
}

func (m maintenanceRun) do(r *http.Request) (*appdbops.Outcome, error) {
	ctx, cancel := context.WithTimeout(r.Context(), m.req.Timeout+time.Minute)
	defer cancel()
	start := time.Now()
	out, err := appdbops.Maintain(ctx, m.kit, m.req)
	params := map[string]any{keyConnection: m.req.Connection, "command": m.req.Command, "table": m.req.Table}
	if reason, _ := maintruns.ReasonOf(err); reason != "" {
		params["reason"] = reason
	}
	m.h.recordEvent(r, event{id: m.id, tool: toolMaintenance, source: sourceAdmin, params: params, took: time.Since(start), err: err})
	return out, err
}

// maintenanceAnswer is what is done now and what was done before.
type maintenanceAnswer struct {
	Running []maintruns.Running `json:"running"`
	// RunningKnown is false when the database did not say what runs.
	RunningKnown bool            `json:"running_known"`
	Items        []maintruns.Run `json:"items"`
}

// maintenanceDone handles GET .../appdb/{name}/maintenance.
//
// @Summary      List the maintenance of an application database
// @Description  running is every ANALYZE, VACUUM and REINDEX the database runs now, whoever started it, with its process, which POST .../backends/{pid}/cancel stops when may_stop is true. items is the last 50 commands administrators ran with POST .../maintenance, the newest first, from the audit log, for as long as that is kept: one that was not done has reason and, in said, what the record keeps of the error: its SQLSTATE and the constraint, table or column it names, without the values of a row that the answer to POST .../maintenance can show. What automations did with platform.maintain is in their runs.
// @Tags         Connections
// @Produce      json
// @Param        name  path  string  true  "Application database connection name"
// @Success      200  {object}  maintenanceAnswer
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      409  {object}  httpjson.ProblemDetail  "The connection waits for a secret that has no value yet"
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/connection-instances/appdb/{name}/maintenance [get]
func (h *handler) maintenanceDone(w http.ResponseWriter, r *http.Request) {
	kit, name, ok := h.kitFor(w, r)
	if !ok {
		return
	}
	done, err := maintruns.Of(r.Context(), h.cfg.DB, kit, name, toolMaintenance)
	if err != nil {
		httpjson.WriteError(w, http.StatusInternalServerError, "reading what maintenance was done failed")
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, maintenanceAnswer(done))
}
