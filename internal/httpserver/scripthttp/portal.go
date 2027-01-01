package scripthttp

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"time"

	"github.com/txn2/mcp-data-platform/internal/platform/scriptlib"

	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/httpserver/scripthttp/connchoicehttp"
	"github.com/txn2/mcp-data-platform/internal/httpserver/scripthttp/exclusivehttp"
	"github.com/txn2/mcp-data-platform/internal/httpserver/scripthttp/fireshttp"
	"github.com/txn2/mcp-data-platform/internal/httpserver/scripthttp/granthttp"
	"github.com/txn2/mcp-data-platform/internal/httpserver/scripthttp/handlerhttp"
	"github.com/txn2/mcp-data-platform/internal/httpserver/scripthttp/outputshttp"
	"github.com/txn2/mcp-data-platform/internal/httpserver/scripthttp/runpage"
	"github.com/txn2/mcp-data-platform/internal/httpserver/scripthttp/scriptlist"
	"github.com/txn2/mcp-data-platform/internal/httpserver/scripthttp/statehttp"
	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptevents/projectrun"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptgrant"
	"github.com/txn2/mcp-data-platform/internal/platform/scripthandler"
	"github.com/txn2/mcp-data-platform/internal/producedview"
	"github.com/txn2/mcp-data-platform/internal/reqlog"
	"github.com/txn2/mcp-data-platform/internal/runstate"
	"github.com/txn2/mcp-data-platform/internal/runwait"
	"github.com/txn2/mcp-data-platform/internal/selfcall"
	"github.com/txn2/mcp-data-platform/pkg/audit"
	"github.com/txn2/mcp-data-platform/pkg/script"
)

// The portal surface is managed scripts for the people who own the
// automations. A script's owner is frequently not an administrator: without
// these routes the humans the feature is for can work with their own
// automations only by asking an agent to call a tool.
//
// Two rules apply throughout. A script's definition -- what it is, its code
// and its version history -- is read by everyone signed in (#1866): a script
// is how a resource or an asset was produced. So is how it is going (#1994):
// its schedule's cadence and its runs' status, when, how long, why one failed
// and whether the next is expected to pass, because the people a scheduled
// report runs for are the ones who depend on it. Everything else is its
// owner's and an administrator's: what a run was given, printed and produced,
// its state, and every change to it or its schedule; a run grant (#1846) lets
// another principal run it and read in full the runs they started.

// portalRunListLimit caps a portal run listing that names no limit. The store
// clamps to its own ceiling above this, so a caller cannot widen it.
const portalRunListLimit = 25

// PortalIdentity is the portal caller, resolved by the accessor the
// composition root injects. IsAdmin carries the administrator's unrestricted
// reach into this surface: an admin sees every script and every run, which is
// the same authority the admin API already gives them.
type PortalIdentity struct {
	UserID  string
	Email   string
	Persona string
	IsAdmin bool
	// Roles is the authority this caller holds. It is recorded on any version
	// they author (#1307): a run of that version presents exactly these roles,
	// which is what keeps a script from holding more access than the person
	// who wrote it.
	Roles []string
	// AuthType is HOW this caller was authenticated. It matters because the
	// dry-run route opens a session on their behalf (#1364): that session must
	// present the authentication the request actually arrived with rather than
	// a kind no authenticator issues.
	AuthType string
	// Claims are the caller's claims, an API key's attributes among them: a
	// parameter bound to caller.<claim> takes its value from here (#1846).
	Claims map[string]any
	// APIKeyID is the id of the API key the request came with, empty for a key
	// of the configuration file and for every other credential (#3421).
	APIKeyID string
}

// caller is this caller in the terms a run grant names.
func (p *PortalIdentity) caller() scriptgrant.Caller {
	return scriptgrant.Caller{UserID: p.UserID, KeyID: p.APIKeyID, Persona: p.Persona, Roles: p.Roles}
}

// Owner is the identity a script's owner is compared against: the caller's
// email, falling back to their user id when the credential carries no email
// (an OIDC token without an email claim). It is the same fallback the script
// tool applies when it records an owner, so a script authored through the tool
// is recognized here as the same person's.
//
// It is empty only for a caller the platform cannot name at all, and an empty
// identity matches no owner.
func (p *PortalIdentity) Owner() string {
	if p.Email != "" {
		return p.Email
	}
	return p.UserID
}

// ContractReader composes one script's contract document: the record, its
// parameter contract, the cadence, and the last successful run. It is the same
// document a reference to a script resolves to (#1302), so the portal page and
// an agent's fetch describe a script identically.
type ContractReader interface {
	Contract(ctx context.Context, id string) (*script.Contract, error)
}

// LatestRunReader returns the most recent run of each named script, keyed by
// script id and omitting the scripts that have never run. It is a listing
// capability rather than a history one: the alternative is one query per row.
type LatestRunReader interface {
	LatestRuns(ctx context.Context, scriptIDs []string) (map[string]script.Run, error)
}

// RegisterPortal mounts the portal read routes, wrapped in the portal
// authentication middleware. Every handler goes through portalHandler, which
// resolves the caller and answers 401 once for all of them.
//
// The run routes are mounted only where the deployment keeps runs, the detail
// route only where a contract can be composed, and the schedule routes only
// where the deployment keeps schedules; a deployment missing any of them serves
// the rest rather than failing per request.
func (h *Handler) RegisterPortal(mux *http.ServeMux, wrap func(http.Handler) http.Handler) {
	if h.deps.PortalUser == nil {
		return
	}
	mux.Handle("GET /api/v1/portal/scripts", wrap(h.portalHandler(h.portalListScripts)))
	if h.deps.Contracts != nil {
		mux.Handle("GET /api/v1/portal/scripts/{id}", wrap(h.portalHandler(h.portalGetScript)))
	}
	mux.Handle("GET /api/v1/portal/scripts/{id}/versions", wrap(h.portalHandler(h.portalListVersions)))
	// Editing the code is the owner's, and it crosses the same edit funnel the
	// tool crosses (#1307).
	mux.Handle("PUT /api/v1/portal/scripts/{id}/source", wrap(h.portalHandler(h.portalSetSource)))
	// Documenting the script is the owner's too: what a script SAYS about
	// itself is not what it does (#1369).
	mux.Handle("PUT /api/v1/portal/scripts/{id}/metadata", wrap(h.portalHandler(h.portalSetMetadata)))
	// Whether its runs may overlap is the owner's as well, and it is about what
	// the script does rather than what it says (#1986).
	exclusivehttp.New(exclusivehttp.Deps{Edit: h.EditOwned}).Register(mux, wrap)
	// Moving it to somebody else is an administrator's, and the handler is what
	// refuses everybody else: it is mounted here because it is the same detail
	// page, not because every caller of that page may use it (#1404).
	mux.Handle("PUT /api/v1/portal/scripts/{id}/owner", wrap(h.portalHandler(h.portalTransferOwner)))
	// Removing it is the owner's, and an administrator's over any script: the
	// same rule the tool's delete applies, calling the same store, so the
	// cascade cannot come out differently depending on which surface asked
	// (#1575). Every other verb in a script's life was already on the page.
	mux.Handle("DELETE /api/v1/portal/scripts/{id}", wrap(h.portalHandler(h.portalDeleteScript)))
	// Checking an edit before saving it (#1364). Validating parses and
	// reports; it executes nothing, needs no collaborator, and is therefore
	// always available where the editor is.
	mux.Handle("POST /api/v1/portal/scripts/{id}/validate", wrap(h.portalHandler(h.portalValidateSource)))
	if h.deps.Drafts != nil {
		mux.Handle("POST /api/v1/portal/scripts/{id}/dry-run", wrap(h.portalHandler(h.portalDryRunSource)))
	}
	connchoicehttp.New(connchoicehttp.Deps{List: h.deps.Connections, Caller: h.connectionCaller}).Register(mux, wrap)
	// The state a script carries from run to run, and the owner's reset of it
	// (#1537).
	if h.deps.States != nil {
		statehttp.New(statehttp.Deps{States: h.deps.States, Owned: h.OwnedByCaller}).Register(mux, wrap)
	}
	// When every visible schedule fires, for the Schedules tab (#1891), each
	// schedule handler a row of its own (#2434).
	if h.deps.Schedules != nil {
		fireshttp.New(fireshttp.Deps{Scripts: h.deps.Scripts, Schedules: h.deps.Schedules, Caller: h.requester}).Register(mux, wrap)
	}
	// Who else may run it (#1846), which is the owner's to decide.
	if h.deps.Grants != nil {
		granthttp.New(granthttp.Deps{Grants: h.deps.Grants, Owned: h.OwnedByCaller, Audit: h.auditGrantAct, Known: h.deps.GrantPrincipals}).Register(mux, wrap)
	}
	// What starts it (#2441): its endpoints, schedules and webhook sources.
	if h.deps.Handlers != nil {
		handlerhttp.New(handlerhttp.Deps{
			Handlers: h.deps.Handlers, Scripts: h.deps.Scripts, Owned: h.OwnedByCaller,
			Caller: func(r *http.Request) (scripthandler.Caller, bool) {
				u := h.deps.PortalUser(r)
				if u == nil {
					return scripthandler.Caller{}, false
				}
				return scripthandler.Caller{Email: u.Email, Admin: u.IsAdmin, Persona: u.Persona, Roles: u.Roles, Run: selfcall.ByRun(r.Context())}, true
			},
			Tester: h.deps.CallTester,
		}).Register(mux, wrap)
	}
	// Everything the script has ever written (#1569), which no per-run listing
	// can answer: a file a run modified is one line in that run's outputs, and
	// the question "what does this script touch" is about all of them at once.
	if h.deps.Produced != nil {
		mux.Handle("GET /api/v1/portal/scripts/{id}/produced", wrap(h.portalHandler(h.portalListProduced)))
	}
	if h.deps.Runs == nil {
		return
	}
	// A literal segment outranks the {id} wildcard, so a script whose id is
	// "runs" cannot shadow the caller's cross-script run listing (#1405).
	mux.Handle("GET /api/v1/portal/scripts/runs", wrap(h.portalHandler(h.portalListOwnRuns)))
	// What the caller's runs wrote, across scripts (#1848).
	outputshttp.New(outputshttp.Deps{Runs: h.deps.Runs, Caller: h.requester, ContentURL: h.deps.ContentURL}).Register(mux, wrap)
	mux.Handle("GET /api/v1/portal/scripts/{id}/runs", wrap(h.portalHandler(h.portalListRuns)))
	mux.Handle("GET /api/v1/portal/scripts/{id}/runs/{runID}", wrap(h.portalHandler(h.portalGetRun)))
	// Running one now (#1363). It is mounted with the history because it is the
	// same store: what a run IS and what a run DID are one record.
	mux.Handle("POST /api/v1/portal/scripts/{id}/runs", wrap(h.portalHandler(h.portalRunScript)))
	mux.Handle("POST /api/v1/portal/scripts/{id}/runs/{runID}/cancel", wrap(h.portalHandler(h.portalCancelRun)))
	mux.Handle("PUT /api/v1/portal/scripts/{id}/runs/{runID}/looked", wrap(h.portalHandler(h.portalMarkLookedAt)))
	// The same by the run's id alone, for a list of runs (#3401).
	mux.Handle("PUT /api/v1/portal/scripts/runs/{runID}/looked", wrap(h.portalHandler(h.portalMarkRunLookedAt)))
}

// connectionCaller is the connection choices' caller: the portal user, for a
// script they own, scoped to their persona or unrestricted for an
// administrator.
func (h *Handler) connectionCaller(w http.ResponseWriter, r *http.Request) (connchoicehttp.Scope, bool) {
	user := h.deps.PortalUser(r)
	if user == nil {
		httpjson.WriteError(w, http.StatusUnauthorized, "authentication required")
		return connchoicehttp.Scope{}, false
	}
	if _, ok := h.ownedScript(w, r, user); !ok {
		return connchoicehttp.Scope{}, false
	}
	return connchoicehttp.Scope{Persona: user.Persona, Unrestricted: user.IsAdmin}, true
}

// portalHandler adapts a portal handler by resolving the caller first,
// answering 401 when the request carries no user.
func (h *Handler) portalHandler(fn func(w http.ResponseWriter, r *http.Request, user *PortalIdentity)) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user := h.deps.PortalUser(r)
		if user == nil {
			httpjson.WriteError(w, http.StatusUnauthorized, "authentication required")
			return
		}
		fn(w, r, user)
	})
}

// portalRun is one run as a listing reports it: what it was, how it ended, and
// what it produced. The log is deliberately absent — it is read one run at a
// time, and a history of fifty logs is a payload nobody asked for.
type portalRun struct {
	ID         string     `json:"id" example:"run_a1b2c3d4"`
	Status     string     `json:"status" example:"succeeded"`
	Trigger    string     `json:"trigger" example:"schedule"`
	Version    int        `json:"version" example:"3"`
	FireTime   time.Time  `json:"fire_time"`
	StartedAt  *time.Time `json:"started_at,omitempty"`
	FinishedAt *time.Time `json:"finished_at,omitempty"`
	DurationMS int64      `json:"duration_ms" example:"1840"`
	// Error is why a failed run failed, carried into the listing because a
	// history whose failures say only "failed" sends every reader to the detail
	// view to learn the same thing.
	Error string `json:"error,omitempty"`
	// OutputCount counts what the run persisted. It is deliberately not called
	// "outputs": the run detail carries the outputs themselves under that name,
	// and one field meaning a count in one payload and a list in another is how
	// a client ends up rendering "3" where a link belongs.
	OutputCount int `json:"output_count" example:"1"`
	// RequestedBy is who asked for the run, empty for a scheduled one, which
	// nobody requested.
	RequestedBy string `json:"requested_by,omitempty" example:"jane@example.com"`
	// Progress is the run's latest platform.progress report (#1847): how far a
	// running run has got, or the last thing a finished one said.
	Progress *script.RunProgress `json:"progress,omitempty"`
	// CancelRequested marks a running run somebody has asked to stop; it ends
	// canceled within seconds.
	CancelRequested bool `json:"cancel_requested,omitempty"`
	// Cause is why a failed run failed and Retryable whether running it again
	// is expected to succeed (#1859); both absent on any other status.
	Cause     string `json:"cause,omitempty" example:"upstream"`
	Retryable bool   `json:"retryable,omitempty"`
	// ErrorWithheld marks an error that only an administrator reads: of a run
	// that a watch or an integration started.
	ErrorWithheld bool `json:"error_withheld,omitempty"`
	// Liveness is what a running run's worker is doing (#1860): executing,
	// unresponsive (it stopped reporting), or lease_expired. Absent on any
	// other status, so a run whose worker is gone never reads as running.
	Liveness string `json:"liveness,omitempty" example:"executing"`
	// LookedAt and LookedBy are when somebody looked at a failed run and who
	// (#3170), for every reader; LookedNote is what they found, for a reader
	// of the whole run. All absent while nobody has.
	LookedAt   *time.Time `json:"looked_at,omitempty"`
	LookedBy   string     `json:"looked_by,omitempty" example:"jane@example.com"`
	LookedNote string     `json:"looked_note,omitempty"`
	// RequestID is the approval request a run that planned its writes filed
	// (#2438), for a reader of the whole run; ContinuesRunID the run whose
	// approval started this one; and Plan how many calls it planned and sent.
	RequestID      string          `json:"request_id,omitempty" example:"apr_4c1f"`
	ContinuesRunID string          `json:"continues_run_id,omitempty" example:"sr_81ff20"`
	Plan           *runwait.Counts `json:"plan,omitempty"`
	// Data is the new version of a file that started a data event run (#2439),
	// as its script reads run.data, and Files the versions the run asked to
	// have approved. Both are for a reader of the whole run: a file's name is
	// not everybody's to read.
	Data  map[string]any `json:"data,omitempty"`
	Files []runwait.File `json:"files,omitempty"`
	// ProjectEvent is what happened in a project that started it, for them too.
	ProjectEvent *projectrun.Brief `json:"project_event,omitempty"`
	// Environment is the application environment the run executed in,
	// named for the last too where the listing knows it (#3255), and absent
	// for a script no application holds.
	Environment string `json:"environment,omitempty" example:"dev"`
}

// failing reports whether this run leaves its script failing: it failed, and
// nobody has looked at it.
func (p *portalRun) failing() bool {
	return p != nil && p.Status == script.RunStatusFailed && p.LookedAt == nil
}

// forReader is a run summary as a reader who neither owns its script nor
// requested the run has it (#1994): how it went, and not who asked for it, the
// progress lines the script reported, which are its own words, the note of
// whoever looked at it, the approval request, which they may not read, or the
// files the run was about. The error of a run that administrators alone read is
// left out as well: it can repeat what the run was given.
func forReader(p portalRun) portalRun {
	if runstate.AdminsOnly(p.Trigger) {
		p.ErrorWithheld = p.Error != ""
		p.Error = ""
	}
	p.RequestedBy = ""
	p.LookedNote = ""
	p.RequestID = ""
	p.Data, p.Files, p.ProjectEvent = nil, nil, nil
	p.Progress = nil
	return p
}

// summarizeRun projects a run for a listing.
func summarizeRun(r *script.Run) portalRun {
	var cause string
	if r.Status == script.RunStatusFailed {
		cause = cmp.Or(r.Cause, runstate.CauseScript)
	}
	out := portalRun{
		Cause:       cause,
		Retryable:   runstate.CauseRetryable(cause),
		Liveness:    r.Liveness(time.Now()),
		ID:          r.ID,
		Status:      r.Status,
		Trigger:     r.Trigger,
		Version:     r.Version,
		Environment: r.Environment,
		FireTime:    r.FireTime,
		StartedAt:   r.StartedAt,
		FinishedAt:  r.FinishedAt,
		DurationMS:  r.Metrics.DurationMS,
		Error:       r.Error,
		OutputCount: len(r.Outputs),
		RequestedBy: r.RequestedBy,
		Progress:    r.Progress,
		// Only while it can still act: a finished run's request is history,
		// and its status already says how it ended.
		CancelRequested: r.CancelRequestedAt != nil && !r.Terminal(),
		RequestID:       r.RequestID,
		ContinuesRunID:  r.ContinuesRunID,
		Plan:            r.Metrics.Plan,
		Data:            r.Data,
		Files:           r.Metrics.Files,
		ProjectEvent:    projectrun.BriefOf(r.ProjectEvent),
	}
	if r.Looked != nil {
		out.LookedAt, out.LookedBy, out.LookedNote = &r.Looked.At, r.Looked.By, r.Looked.Note
	}
	return out
}

// portalScriptRow is one script in the portal listing: the record, the cadence
// it fires on, and the state of its most recent run.
type portalScriptRow struct {
	Script script.Script `json:"script"`
	// Schedules are the script's schedule handlers, empty when it has none.
	// On a row this caller does not own each carries the cadence alone (see
	// reportableSchedule).
	Schedules []script.Schedule `json:"schedules"`
	// LastRun is the most recent run of this script, absent when it has never
	// run and when the caller does not own it — a run is owner-and-admin
	// reading, and so is the fact that one failed.
	LastRun *portalRun `json:"last_run,omitempty"`
	// Owned reports whether this caller may read the script's runs and source,
	// so the page offers those surfaces rather than linking a reader to a
	// refusal.
	Owned bool `json:"owned" example:"true"`
	// Endpoints are the endpoints the script answers (#2259, #2441), empty
	// when it answers none.
	Endpoints []scriptlist.Endpoint `json:"endpoints"`
	// HandlerTypes are the types of the script's handlers (#2435): endpoint,
	// form, schedule, webhook, once each; empty when it has none.
	HandlerTypes []string `json:"handler_types"`
	// Granted marks a script this caller may run because it was granted to
	// them rather than because they own it (#1846), on a scope=granted
	// listing.
	Granted bool `json:"granted,omitempty" example:"true"`
}

// portalScriptListResponse is the portal listing payload.
type portalScriptListResponse struct {
	Data []portalScriptRow `json:"data"`
	// Total is every script the predicate matches, not the number of rows in
	// Data. The two differ when the listing was capped, which is the only way
	// a reader can be told the page is not the whole answer (#1795).
	Total int `json:"total" example:"3"`
	// Scheduled and Failing count the same population Total does. They are
	// the health line above the listing, and they used to be computed in the
	// browser over the rows it had been sent -- so past the page cap they
	// counted the page while the facets beside them counted the platform.
	Scheduled int `json:"scheduled" example:"2"`
	Failing   int `json:"failing" example:"1"`
}

// portalListScripts returns the scripts this caller may see.
//
// @Summary      List scripts visible to the portal caller
// @Description  Returns the managed scripts the caller may see, each with its cadence and the state of its most recent run. A script's definition, its cadence and its runs' status are readable by everyone signed in; what a run was given and printed is its owner's and an administrator's. No row carries the script's source, for any caller: read it from GET /portal/scripts/{id}. A row the caller does not own carries no action, no fire-time parameters, and a last run without its requester or progress. scope=all lists every script and is the default; scope=mine narrows to the caller's own; scope=granted lists the scripts granted to the caller's persona, roles or API key, each with its parameter contract, which is the catalog an application builds from. Administrators see every script either way. The category, tag, search, owner, status, enabled and kind parameters narrow the listing; kind=script lists the scripts that run and kind=library the libraries other scripts load (#1941), and any other kind is refused; type narrows to the scripts holding a handler of any of the types named (endpoint, form, schedule, webhook) and type=none to the scripts holding none, and may be repeated (endpoint= was removed and is refused); each row carries its handler types, its schedules and its endpoints (name, address, access mode, whether it is on); tag may be repeated, and a script matching any of the named tags is returned. sort and dir order it in the store, ahead of the page cap, so an ordering is over every matching script rather than over the page. total counts every script the predicate matches, so it exceeds the rows returned when the listing was capped.
// @Tags         Scripts
// @Produce      json
// @Param        scope     query  string    false  "Whose scripts to list: all (default), mine, or granted"  Enums(mine, all, granted)
// @Param        category  query  string    false  "Narrow to one category slug"
// @Param        tag       query  []string  false  "Narrow to the scripts carrying any of these tags"  collectionFormat(multi)
// @Param        search    query  string    false  "Narrow to the scripts whose name, display name or description contains this text"
// @Param        owner     query  string    false  "Narrow to one author's scripts, by email"
// @Param        status    query  string    false  "Narrow to one lifecycle status"
// @Param        enabled   query  boolean   false  "Narrow to enabled or disabled scripts"
// @Param        kind      query  string    false  "Narrow to the scripts that run or to the libraries they load; any other value is refused"  Enums(script, library)
// @Param        type      query  []string  false  "Narrow to the scripts holding a handler of any of these types, or none"  collectionFormat(multi)
// @Param        behind_on query  string    false  "Narrow to the scripts loading this library at an older version than its newest (#3252)"
// @Param        sort      query  string    false  "Order by this column; an unknown value falls back to updated_at"  Enums(name, display_name, owner_email, created_at, updated_at)
// @Param        dir       query  string    false  "Order direction"  Enums(asc, desc)
// @Success      200  {object}  portalScriptListResponse
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/scripts [get]
func (h *Handler) portalListScripts(w http.ResponseWriter, r *http.Request, user *PortalIdentity) {
	if _, _, err := scriptlist.ParseKind(r.URL.Query().Get("kind")); err != nil {
		httpjson.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	if _, err := scriptlist.ParseTypes(r.URL.Query()); err != nil {
		httpjson.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	filter := scriptlist.Filter(user.Owner(), user.IsAdmin, r.URL.Query())
	granted, err := h.grantedFilter(r, user, &filter)
	if err != nil {
		httpjson.WriteError(w, http.StatusInternalServerError, "failed to list scripts")
		return
	}
	scripts, err := h.deps.Scripts.List(r.Context(), filter)
	if err != nil {
		httpjson.WriteError(w, http.StatusInternalServerError, "failed to list scripts")
		return
	}
	rows := make([]portalScriptRow, 0, len(scripts))
	for i := range scripts {
		owned := ownsScript(&scripts[i], user)
		rows = append(rows, portalScriptRow{
			Script: listedScript(scripts[i]), Owned: owned, Granted: granted[scripts[i].ID],
			Schedules: []script.Schedule{}, Endpoints: []scriptlist.Endpoint{}, HandlerTypes: []string{},
		})
	}
	h.attachSchedules(r.Context(), rows)
	h.attachLastRuns(r.Context(), rows, user)
	h.attachEndpoints(r.Context(), rows)
	h.attachHandlerTypes(r.Context(), rows)

	resp := portalScriptListResponse{Data: rows, Total: len(rows)}
	// The total is the predicate's, counted without the cap. A count that
	// fails leaves the page's own length standing rather than failing the
	// listing: a listing that cannot say how much it truncated is still a
	// listing.
	if total, err := h.deps.Scripts.Count(r.Context(), filter); err == nil {
		resp.Total = total
	}
	resp.Scheduled, resp.Failing = h.healthCounts(r.Context(), filter, rows)
	httpjson.WriteJSON(w, http.StatusOK, resp)
}

// grantedFilter narrows a scope=granted listing to the scripts granted to the
// caller, and reports which they are. A deployment that keeps no grants has
// granted nothing, so the listing is empty rather than unfiltered.
func (h *Handler) grantedFilter(r *http.Request, user *PortalIdentity, filter *script.ListFilter) (map[string]bool, error) {
	if r.URL.Query().Get("scope") != "granted" {
		return map[string]bool{}, nil
	}
	filter.OwnerEmail = ""
	filter.IDs = []string{}
	if h.deps.Grants == nil {
		return map[string]bool{}, nil
	}
	ids, err := h.deps.Grants.GrantedScriptIDs(r.Context(), user.caller())
	if err != nil {
		return nil, fmt.Errorf("reading granted scripts: %w", err)
	}
	filter.IDs = ids
	granted := make(map[string]bool, len(ids))
	for _, id := range ids {
		granted[id] = true
	}
	return granted, nil
}

// healthCounts answers the two numbers above the listing.
//
// Scheduled is counted in the store, over every script the predicate matches.
// Failing is counted over the page, and is the one number here that cannot be
// otherwise: a run is attached per page after the query (attachLastRuns), so
// there is nothing else to count it over. The listing says so rather than
// implying a platform-wide figure.
func (h *Handler) healthCounts(
	ctx context.Context, filter script.ListFilter, rows []portalScriptRow,
) (scheduled, failing int) {
	for i := range rows {
		if rows[i].LastRun.failing() {
			failing++
		}
	}
	if n, err := h.deps.Scripts.CountScheduled(ctx, filter); err == nil {
		scheduled = n
	}
	return scheduled, failing
}

// listedScript is a script row as the listing sends it: without its source,
// for every reader. That is a payload choice, not an access rule: a source
// runs to 256 KiB and a listing to hundreds of rows, and nothing that renders
// a listing reads the code. The source is everyone signed in's to read (#1866,
// #2027), on GET /portal/scripts/{id} and in the version history.
func listedScript(sc script.Script) script.Script {
	sc.Source = ""
	return sc
}

// nonEmpty drops the empty values from a repeated query parameter, so a request
// carrying `?tag=` reads as one that named no tag rather than as one asking for
// the scripts tagged with the empty string — a predicate nothing satisfies,
// which would answer a URL that looks unfiltered with an empty listing. It is
// what Query.Get already does for the single-valued category beside it.
func nonEmpty(values []string) []string {
	out := make([]string, 0, len(values))
	for _, v := range values {
		if v != "" {
			out = append(out, v)
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// attachSchedules fills in each row's cadence in one query, leaving every row
// scheduleless when the deployment keeps no schedules or the read fails: a
// listing that cannot report a cadence is still a listing, and failing the
// whole page over it would be worse.
func (h *Handler) attachSchedules(ctx context.Context, rows []portalScriptRow) {
	if h.deps.Schedules == nil || len(rows) == 0 {
		return
	}
	// The limit is the number of scripts asked about rather than the store's
	// default, so a page of scripts can never outrun the schedule read: a
	// truncated answer here would render a scheduled script as "on demand",
	// which is a wrong statement rather than a missing decoration.
	ids := rowIDs(rows, false)
	schedules, err := h.deps.Schedules.ListSchedules(ctx, script.ScheduleFilter{ScriptIDs: ids, Limit: len(ids) * scripthandler.MaxPerKind})
	if err != nil {
		return
	}
	byScript := make(map[string][]script.Schedule, len(schedules))
	for i := range schedules {
		byScript[schedules[i].ScriptID] = append(byScript[schedules[i].ScriptID], schedules[i])
	}
	for i := range rows {
		for _, s := range byScript[rows[i].Script.ID] {
			rows[i].Schedules = append(rows[i].Schedules, *reportableSchedule(s, rows[i].Owned))
		}
	}
}

// attachHandlerTypes fills in each row's handler types in one read (#2435),
// leaving them empty when the read fails.
func (h *Handler) attachHandlerTypes(ctx context.Context, rows []portalScriptRow) {
	if h.deps.Handlers == nil || len(rows) == 0 {
		return
	}
	types, err := h.deps.Handlers.TypesOf(ctx, rowIDs(rows, false))
	if err != nil {
		return
	}
	for i := range rows {
		if t, ok := types[rows[i].Script.ID]; ok {
			rows[i].HandlerTypes = t
		}
	}
}

// reportableSchedule is a cadence as the row's reader may have it. The cadence
// itself is contract-level — it is in the contract document every surface
// serves — but the values every fire BINDS are not: they are what the owner
// configured this automation to ask about, and a caller entitled only to know
// that the script exists is not entitled to them. They are dropped for a row
// this caller does not own, along with the stamps of who changed the cadence.
func reportableSchedule(s script.Schedule, owned bool) *script.Schedule {
	if owned {
		return &s
	}
	return &script.Schedule{
		ID: s.ID, ScriptID: s.ScriptID,
		CronSpec: s.CronSpec, Timezone: s.Timezone,
		Enabled: s.Enabled, NextRunAt: s.NextRunAt,
	}
}

// attachEndpoints fills in each row's endpoints in one read (#2314).
func (h *Handler) attachEndpoints(ctx context.Context, rows []portalScriptRow) {
	if h.deps.Handlers == nil || h.deps.Handlers.Endpoints == nil || h.deps.Handlers.Endpoints.Store == nil || len(rows) == 0 {
		return
	}
	byScript := scriptlist.Endpoints(ctx, h.deps.Handlers.Endpoints.Store.List, rowIDs(rows, false))
	for i := range rows {
		if e, ok := byScript[rows[i].Script.ID]; ok {
			rows[i].Endpoints = e
		}
	}
}

// attachLastRuns fills in the most recent run of each row in one query: in
// full for a row the caller owns, and as forReader has it for any other
// (#1994).
func (h *Handler) attachLastRuns(ctx context.Context, rows []portalScriptRow, user *PortalIdentity) {
	if h.deps.LatestRuns == nil {
		return
	}
	ids := rowIDs(rows, false)
	if len(ids) == 0 {
		return
	}
	latest, err := h.deps.LatestRuns.LatestRuns(ctx, ids)
	if err != nil {
		return
	}
	for i := range rows {
		run, ok := latest[rows[i].Script.ID]
		if !ok {
			continue
		}
		summary := summarizeRun(&run)
		if !rows[i].Owned || adminsOnly(&run, user) {
			summary = forReader(summary)
		}
		rows[i].LastRun = &summary
	}
}

// rowIDs collects the listing's script ids, restricted to the owned rows when
// ownedOnly is set.
func rowIDs(rows []portalScriptRow, ownedOnly bool) []string {
	ids := make([]string, 0, len(rows))
	for i := range rows {
		if ownedOnly && !rows[i].Owned {
			continue
		}
		ids = append(ids, rows[i].Script.ID)
	}
	return ids
}

// portalScriptResponse is one script's detail payload.
type portalScriptResponse struct {
	Contract script.Contract `json:"contract"`
	Owned    bool            `json:"owned" example:"true"`
	// Libraries is each library the script loads: the version it pins, the
	// newest saved, and what each version it has not taken changed (#3252).
	Libraries []scriptlib.Pin `json:"libraries"`
	// Source is the live script's code, for every signed-in caller (#1866,
	// #2027): it is what the page shows and the owner's editor opens (#1307).
	Source string `json:"source,omitempty"`
	// DraftParams is the LIVE record's parameter contract, which is not always
	// the contract above only in freshness: it is read with the source, so the
	// dry-run form binds against exactly the contract the code beside it was
	// written against (#1364).
	DraftParams []script.Param `json:"draft_params,omitempty"`
}

// portalGetScript returns one script's contract.
//
// @Summary      Get a script's contract
// @Description  Returns what the script is, what it takes, whether anything will execute it, on what cadence, and its current source, for every signed-in caller. Its last successful run and saved state are included for its owner and administrators only; for anyone else the contract carries runs_withheld. It is the same contract document a reference to the script resolves to.
// @Tags         Scripts
// @Produce      json
// @Param        id  path  string  true  "Script ID"
// @Success      200  {object}  portalScriptResponse
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/scripts/{id} [get]
func (h *Handler) portalGetScript(w http.ResponseWriter, r *http.Request, user *PortalIdentity) {
	contract, err := h.deps.Contracts.Contract(r.Context(), r.PathValue(pathID))
	if err != nil {
		httpjson.WriteError(w, http.StatusInternalServerError, errGetScript)
		return
	}
	if contract == nil {
		httpjson.WriteError(w, http.StatusNotFound, errScriptNot)
		return
	}
	// A script's definition, its source included, is readable by everyone
	// (#1866): a script is how a resource or an asset was produced, and
	// knowledge pages cite scripts. `owned` gates what acting on it takes --
	// every editor, a run, the run history, its state, grants and schedule --
	// which the page reads from the same flag and the routes enforce.
	// The last run and the saved state are acting-side reading too (#2027):
	// a run's outputs name assets that may not be shared with this reader.
	owned := user.IsAdmin || ownsEmail(contract.OwnerEmail, user.Owner())
	source, draftParams := h.liveRecord(r, contract.ID)
	httpjson.WriteJSON(w, http.StatusOK, portalScriptResponse{
		Contract:    contract.ForReader(owned),
		Owned:       owned,
		Libraries:   scriptlib.PinsFor(r.Context(), h.deps.Scripts, contract.Loads),
		Source:      source,
		DraftParams: draftParams,
	})
}

// liveRecord is the script's current code and the parameter contract that
// code was written against. A read that fails leaves the source empty rather
// than failing the whole page: the contract above it is still worth showing.
func (h *Handler) liveRecord(r *http.Request, id string) (string, []script.Param) {
	sc, err := h.deps.Scripts.GetByID(r.Context(), id)
	if err != nil || sc == nil {
		return "", nil
	}
	return sc.Source, sc.Params
}

// portalListVersions returns a script's version history. The history is the
// definition over time and is readable by everyone (#1866); the roles each
// version's author held are that person's identity data and go to the owner
// and administrators only.
//
// @Summary      List a script's versions
// @Description  Returns every version of a script, with its source and its author. The roles the author held at each save are included for the script's owner and administrators only.
// @Tags         Scripts
// @Produce      json
// @Param        id  path  string  true  "Script ID"
// @Success      200  {object}  versionListResponse
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/scripts/{id}/versions [get]
func (h *Handler) portalListVersions(w http.ResponseWriter, r *http.Request, user *PortalIdentity) {
	sc, ok := h.anyScript(w, r)
	if !ok {
		return
	}
	versions, err := h.deps.Versions.ListVersions(r.Context(), sc.ID)
	if err != nil {
		httpjson.WriteError(w, http.StatusInternalServerError, errListVersions)
		return
	}
	if !ownsScript(sc, user) {
		for i := range versions {
			versions[i].AuthorRoles = nil
		}
	}
	httpjson.WriteJSON(w, http.StatusOK, versionListResponse{Data: versions, Total: len(versions)})
}

// portalRunListResponse is the run history payload.
type portalRunListResponse struct {
	Data  []portalRun `json:"data"`
	Total int         `json:"total" example:"12"`
}

// portalRunDetail is one run in full, as a reader needs it: what it was given,
// what it cost, what it wrote, and what it printed.
//
// It is a projection rather than the stored row. The lease fields are in it
// (#1860): which worker holds the run, until when, when it last reported, and
// how every earlier attempt ended are what show a run whose worker died, and
// a worker is named by a random per-process token, not a host.
type portalRunDetail struct {
	portalRun
	ScriptID     string         `json:"script_id"`
	ScheduledFor time.Time      `json:"scheduled_for"`
	Attempt      int            `json:"attempt"`
	Params       map[string]any `json:"params,omitempty"`
	// Log is the run's own account of itself, bounded at capture time, so
	// returning it whole is bounded too. On a running run it is the log so
	// far, written every few seconds (#1847).
	Log          string             `json:"log,omitempty"`
	LogTruncated bool               `json:"log_truncated,omitempty"`
	Metrics      script.RunMetrics  `json:"metrics"`
	Outputs      []script.RunOutput `json:"outputs,omitempty"`
	// StateRevision and StateRead are the state the run read, an
	// input of the run beside its parameters (#1537). StateWritten and
	// StateRevisionWritten are what a succeeded run saved and the revision
	// that produced, absent on a run that saved nothing.
	StateRevision        int64          `json:"state_revision"`
	StateRead            map[string]any `json:"state_read"`
	StateWritten         map[string]any `json:"state_written,omitempty"`
	StateRevisionWritten int64          `json:"state_revision_written,omitempty"`
	// StateCheckpoint marks state_written as the run's last checkpoint
	// rather than a save_state (#2003).
	StateCheckpoint bool `json:"state_checkpoint,omitempty"`
	// Result is the value the run handed back with platform.result (#1845),
	// absent when it set none.
	Result json.RawMessage `json:"result,omitempty" swaggertype:"object"`
	// CancelRequestedBy is who asked a run to stop, on a run that was asked.
	CancelRequestedBy string    `json:"cancel_requested_by,omitempty"`
	CreatedAt         time.Time `json:"created_at"`
	// Reclaims, the holder and Attempts are the run's queue history (#1860):
	// how many times it was taken over from a worker that stopped reporting,
	// who holds it now and until when, when that worker last reported, and
	// how each earlier attempt ended.
	Reclaims    int                `json:"reclaims"`
	LockedBy    string             `json:"locked_by,omitempty" example:"worker-1a2b3c4d5e6f7a8b"`
	LockedUntil *time.Time         `json:"locked_until,omitempty"`
	ClaimedAt   *time.Time         `json:"claimed_at,omitempty"`
	HeartbeatAt *time.Time         `json:"heartbeat_at,omitempty"`
	Attempts    []runstate.Attempt `json:"attempts,omitempty"`
	// Withheld marks a run read by somebody who neither owns its script nor
	// requested it (#1994): its parameters, log, outputs, state and result
	// are left out, and state_read is empty for that reason rather than
	// because the run read no state.
	Withheld bool `json:"withheld,omitempty"`
	// ArgumentsNotKeptOn are the connections whose calls the run's recording
	// holds without what was sent (#3183): a test that replays the run matches
	// those calls by their order. Only on the read of one run, absent for none.
	ArgumentsNotKeptOn []string `json:"arguments_not_kept_on,omitempty" example:"translate"`
}

// adminsOnly reports whether run is one only an administrator reads in full:
// a watch's run holds another person's call (#2635), so its owner, when not
// an administrator, reads it as anyone else does.
func adminsOnly(run *script.Run, user *PortalIdentity) bool {
	return runstate.AdminsOnly(run.Trigger) && !user.IsAdmin
}

// readerDetail is one run as forReader has it, for the detail route.
func readerDetail(r *script.Run) portalRunDetail {
	metrics := r.Metrics
	metrics.Files = nil // the files it was about, which forReader leaves out
	return portalRunDetail{
		portalRun:    forReader(summarizeRun(r)),
		ScriptID:     r.ScriptID,
		ScheduledFor: r.ScheduledFor,
		Attempt:      r.Attempt,
		Metrics:      metrics,
		StateRead:    map[string]any{},
		CreatedAt:    r.CreatedAt,
		Reclaims:     r.Reclaims,
		Withheld:     true,
	}
}

// detailRun projects one run for the detail route.
func detailRun(r *script.Run) portalRunDetail {
	return portalRunDetail{
		portalRun:            summarizeRun(r),
		ScriptID:             r.ScriptID,
		ScheduledFor:         r.ScheduledFor,
		Attempt:              r.Attempt,
		Params:               audit.SanitizeParameters(r.Params),
		Log:                  r.Log,
		LogTruncated:         r.LogTruncated,
		Metrics:              r.Metrics,
		Outputs:              r.Outputs,
		StateRevision:        r.StateRevision,
		StateRead:            orEmptyObject(r.StateRead),
		StateWritten:         r.StateWritten,
		StateRevisionWritten: r.StateRevisionWritten,
		StateCheckpoint:      r.StateCheckpoint,
		Result:               r.Result,
		CancelRequestedBy:    r.CancelRequestedBy,
		CreatedAt:            r.CreatedAt,
		Reclaims:             r.Reclaims,
		LockedBy:             r.LockedBy,
		LockedUntil:          r.LockedUntil,
		ClaimedAt:            r.ClaimedAt,
		HeartbeatAt:          r.HeartbeatAt,
		Attempts:             r.Attempts,
	}
}

// orEmptyObject renders a nil object as {}: the state a run read is always an
// object, and a row written before state existed read the empty one.
func orEmptyObject(v map[string]any) map[string]any {
	if v == nil {
		return map[string]any{}
	}
	return v
}

// portalScriptRun is one run in the caller's cross-script listing. It names
// the script it belongs to twice over — the id a link is built from, and the
// name a person reads — because a listing that spans scripts is unreadable
// without the second and unnavigable without the first.
type portalScriptRun struct {
	portalRun
	ScriptID string `json:"script_id" example:"script_a1b2c3d4"`
	// ScriptName is the script's display name, falling back to its name, and
	// OwnerEmail is whose it is. Both come with the run (#3226) and are empty
	// only when the script no longer exists; a client shows the id then.
	ScriptName string `json:"script_name" example:"Daily Sales Report"`
	OwnerEmail string `json:"owner_email" example:"jane@example.com"`
}

// listedRun is r as a listing across scripts answers it, with the summary its
// reader may have.
func listedRun(r *script.Run, summary portalRun) portalScriptRun {
	return portalScriptRun{portalRun: summary, ScriptID: r.ScriptID, ScriptName: r.ScriptName, OwnerEmail: r.ScriptOwner}
}

// portalOwnRunsResponse is the cross-script run listing payload.
type portalOwnRunsResponse struct {
	Data  []portalScriptRun `json:"data"`
	Total int               `json:"total" example:"12"`
	// Limit is the cap this answer was read under, so a client that filled it
	// can say there is older history behind it rather than presenting a
	// truncated listing as the whole of it.
	Limit int `json:"limit" example:"50"`
}

// portalOwnRunsLimit caps a cross-script listing that names no limit. It is the
// store's own ceiling rather than a larger number: the store clamps anything
// above it, so asking for more would report a listing as complete while
// returning part of it.
const portalOwnRunsLimit = 50

// portalListOwnRuns returns the caller's runs across every script they own,
// newest first (#1405).
//
// The per-script history answers "how is this report going". This answers the
// other question an owner has — how are my scripts going, all of them — which
// they previously could only ask by opening each script in turn. Naming one
// script narrows it back down (#1407), which is the listing a metric that names
// a script links to.
//
// Visibility is the listing's own: a caller reads the runs of the scripts they
// own, and an administrator reads every run, which is the same reach their
// script listing already has. The owned set is bound into the query rather
// than filtered out of the answer, so a run this caller may not read is never
// fetched.
//
// The owned set scope=mine binds is read under the script store's own listing
// cap, so a caller holding more scripts than that cap reads the runs of the
// most recently updated of them. That is far beyond any real personal
// collection, and the alternative — an unbounded id list bound into every run
// query — is a worse answer to a case nobody is in. What each row's script is
// called and whose it is come with the run (#3226), never from that set.
//
// @Summary      List the caller's script runs
// @Description  Returns recent runs across every script, newest first, with what triggered each one, how it ended, why it failed, and the id, name and owner of the script it belongs to. scope=mine narrows to the scripts the caller owns. A run of a script the caller does not own carries no requester or progress unless the caller requested it.
// @Tags         Scripts
// @Produce      json
// @Param        status     query  string  false  "Filter by run status"
// @Param        scope      query  string  false  "Whose scripts' runs to list: all (default) or mine"  Enums(all, mine)
// @Param        script_id  query  string  false  "Narrow the listing to one script"
// @Param        per_page   query  int     false  "Maximum rows to return"
// @Success      200  {object}  portalOwnRunsResponse
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/scripts/runs [get]
func (h *Handler) portalListOwnRuns(w http.ResponseWriter, r *http.Request, user *PortalIdentity) {
	limit := httpjson.ParseLimit(r.URL.Query())
	if limit <= 0 || limit > portalOwnRunsLimit {
		limit = portalOwnRunsLimit
	}
	filter := script.RunFilter{
		// ScriptID narrows the listing to one script (#1407), which is what a
		// metric that names a script links to. The store ANDs it with the
		// visibility predicate below rather than replacing it, so naming a
		// script the caller may not read answers with nothing rather than with
		// its runs.
		ScriptID: r.URL.Query().Get("script_id"),
		Status:   r.URL.Query().Get("status"),
		Limit:    limit,
	}
	if r.URL.Query().Get("scope") == scriptlist.ScopeMine && !user.IsAdmin {
		// The scope alone: the facet axes narrow which scripts a reader asked
		// to see, and a run listing is not filtered by them.
		scripts, err := h.deps.Scripts.List(r.Context(), scriptlist.Filter(user.Owner(), false, url.Values{"scope": {scriptlist.ScopeMine}}))
		if err != nil {
			httpjson.WriteError(w, http.StatusInternalServerError, "failed to list scripts")
			return
		}
		// A non-nil, empty set is the answer for a caller who owns nothing: it
		// matches no run, where a nil set would list every run on the platform.
		filter.ScriptIDs = scriptIDs(scripts)
	}
	runs, err := h.deps.Runs.ListRuns(r.Context(), filter)
	if err != nil {
		httpjson.WriteError(w, http.StatusInternalServerError, "failed to list runs")
		return
	}
	out := make([]portalScriptRun, 0, len(runs))
	for i := range runs {
		summary := summarizeRun(&runs[i])
		if !readsRunInFull(&runs[i], user) {
			summary = forReader(summary)
		}
		out = append(out, listedRun(&runs[i], summary))
	}
	httpjson.WriteJSON(w, http.StatusOK, portalOwnRunsResponse{
		Data: out, Total: len(out), Limit: limit,
	})
}

// scriptIDs collects a listing's ids, always non-nil so an empty listing binds
// an empty set rather than reading as an unfiltered one.
func scriptIDs(scripts []script.Script) []string {
	ids := make([]string, 0, len(scripts))
	for i := range scripts {
		ids = append(ids, scripts[i].ID)
	}
	return ids
}

// readsRunInFull reports whether the caller reads a listed run as the script's
// owner does: they own the script or asked for the run, or are an
// administrator, and the run is not one administrators alone read.
func readsRunInFull(run *script.Run, user *PortalIdentity) bool {
	if user.IsAdmin {
		return true
	}
	return !adminsOnly(run, user) && (ownsEmail(run.ScriptOwner, user.Owner()) || ownsEmail(run.RequestedBy, user.Owner()))
}

// portalListRuns returns an owned script's run history, newest first.
//
// @Summary      List a script's runs
// @Description  Returns a script's run history, newest first: what each run was triggered by, how it ended, how long it took, and how many outputs it produced. page reads further back one page of per_page at a time, and total counts every run the filter matches, so it exceeds the rows returned when the history is longer than a page. Readable by everyone signed in; a run carries its requester and progress only for the script's owner, administrators and whoever requested it.
// @Tags         Scripts
// @Produce      json
// @Param        id        path   string  true   "Script ID"
// @Param        status    query  string  false  "Filter by run status"
// @Param        live      query  bool    false  "Only runs that have not ended: pending and running"
// @Param        per_page  query  int     false  "Maximum rows to return"
// @Param        page      query  int     false  "1-based page of per_page runs"
// @Success      200  {object}  portalRunListResponse
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/scripts/{id}/runs [get]
func (h *Handler) portalListRuns(w http.ResponseWriter, r *http.Request, user *PortalIdentity) {
	sc, ok := h.anyScript(w, r)
	if !ok {
		return
	}
	filter := runpage.Filter(sc.ID, r.URL.Query(), portalRunListLimit)
	runs, err := h.deps.Runs.ListRuns(r.Context(), filter)
	if err != nil {
		httpjson.WriteError(w, http.StatusInternalServerError, "failed to list runs")
		return
	}
	owned := ownsScript(sc, user)
	out := make([]portalRun, 0, len(runs))
	for i := range runs {
		summary := summarizeRun(&runs[i])
		if (!owned && !ownsEmail(runs[i].RequestedBy, user.Owner())) || adminsOnly(&runs[i], user) {
			summary = forReader(summary)
		}
		out = append(out, summary)
	}
	h.nameLastEnvironment(r.Context(), sc.ID, out)
	total := runpage.Total(r.Context(), h.deps.Runs, filter, len(out))
	httpjson.WriteJSON(w, http.StatusOK, portalRunListResponse{Data: out, Total: total})
}

// portalGetRun returns one run in full, including the log it captured.
//
// @Summary      Get one script run
// @Description  Returns one run with its parameters, metrics, outputs, and the bounded log the run captured, for the script's owner, administrators and whoever requested that run. Anyone else signed in gets its status, timing, metrics, cause and error with withheld true, but error_withheld in place of the cause and error when a watch or an integration started it, and its parameters, log, outputs, state and result left out.
// @Tags         Scripts
// @Produce      json
// @Param        id     path  string  true  "Script ID"
// @Param        runID  path  string  true  "Run ID"
// @Success      200  {object}  portalRunDetail
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/scripts/{id}/runs/{runID} [get]
func (h *Handler) portalGetRun(w http.ResponseWriter, r *http.Request, user *PortalIdentity) {
	sc, ok := h.anyScript(w, r)
	if !ok {
		return
	}
	run, err := h.deps.Runs.GetRun(r.Context(), r.PathValue(pathRunID))
	if errors.Is(err, script.ErrRunNotFound) || (err == nil && run.ScriptID != sc.ID) {
		httpjson.WriteError(w, http.StatusNotFound, errRunNot)
		return
	}
	if err != nil {
		httpjson.WriteError(w, http.StatusInternalServerError, "failed to get run")
		return
	}
	if (!ownsScript(sc, user) && !ownsEmail(run.RequestedBy, user.Owner())) || adminsOnly(run, user) {
		httpjson.WriteJSON(w, http.StatusOK, readerDetail(run))
		return
	}
	detail := detailRun(run)
	if h.deps.NotKeptOn != nil {
		if detail.ArgumentsNotKeptOn, err = h.deps.NotKeptOn(r.Context(), run.ID); err != nil {
			reqlog.Failed(r, "scripts: reading what a run's recording left out failed", err)
			httpjson.WriteError(w, http.StatusInternalServerError, "failed to read the run's recording")
			return
		}
	}
	httpjson.WriteJSON(w, http.StatusOK, detail)
}

// ReadableRun reads the run in the path for a caller entitled to all of it,
// or writes the refusal: its cancel and its drawing on the flow diagram, which
// shows the calls it made. A run id is unguessable, but unguessable is not an
// authorization rule: the run must belong to the script in the path, and the
// caller must be the script's owner, an administrator, or whoever asked for
// this particular run -- the result was handed to them when they requested
// it, so a run they cannot re-read is an id they cannot follow. Reading and
// canceling a run answer to the same rule (#1847).
func (h *Handler) ReadableRun(w http.ResponseWriter, r *http.Request, user *PortalIdentity) (*script.Run, bool) {
	sc, err := h.deps.Scripts.GetByID(r.Context(), r.PathValue(pathID))
	if err != nil {
		httpjson.WriteError(w, http.StatusInternalServerError, errGetScript)
		return nil, false
	}
	if sc == nil {
		httpjson.WriteError(w, http.StatusNotFound, errScriptNot)
		return nil, false
	}
	run, err := h.deps.Runs.GetRun(r.Context(), r.PathValue(pathRunID))
	if errors.Is(err, script.ErrRunNotFound) {
		httpjson.WriteError(w, http.StatusNotFound, errRunNot)
		return nil, false
	}
	if err != nil {
		httpjson.WriteError(w, http.StatusInternalServerError, "failed to get run")
		return nil, false
	}
	if run.ScriptID != sc.ID || (!ownsScript(sc, user) && !ownsEmail(run.RequestedBy, user.Owner())) || adminsOnly(run, user) {
		httpjson.WriteError(w, http.StatusNotFound, errRunNot)
		return nil, false
	}
	return run, true
}

// ActsOnScript reports whether the caller owns the script or administers the
// platform: the readers of what acting on it shows, such as the arguments its
// run's calls were sent (#1982). A script that cannot be read answers false.
func (h *Handler) ActsOnScript(r *http.Request, user *PortalIdentity, id string) bool {
	if user == nil {
		return false
	}
	sc, err := h.deps.Scripts.GetByID(r.Context(), id)
	return err == nil && sc != nil && ownsScript(sc, user)
}

// producedListResponse is everything one script has produced or modified.
type producedListResponse struct {
	Data  []producedview.Item `json:"data"`
	Total int                 `json:"total"`
}

// portalListProduced returns every asset and managed resource this script has
// produced or modified, across every run.
//
// It is deliberately not assembled from the run history. A run's outputs record
// what THAT run wrote, which is a different question and stays where it is; a
// script that has run three hundred times has three hundred such lists, and
// walking them answers "what does this script touch" slowly and incompletely --
// a file the script modified without declaring it as an output appears in
// neither. This reads the producer relation directly, by script id, so a
// renamed script keeps its list and a modification counts the same as a create.
//
// @Summary      List what a script has produced
// @Description  Returns every portal asset and managed resource this script has created or modified, across all runs, most recently written first. Restricted to the script's owner and to administrators.
// @Tags         Scripts
// @Produce      json
// @Param        id  path  string  true  "Script ID"
// @Success      200  {object}  producedListResponse
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/scripts/{id}/produced [get]
func (h *Handler) portalListProduced(w http.ResponseWriter, r *http.Request, user *PortalIdentity) {
	sc, ok := h.ownedScript(w, r, user)
	if !ok {
		return
	}
	items, err := h.deps.Produced.Produced(r.Context(), sc.ID, 0)
	if err != nil {
		httpjson.WriteError(w, http.StatusInternalServerError, "failed to list what this script produced")
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, producedListResponse{Data: items, Total: len(items)})
}

// anyScript resolves the script named by the path for a read of its
// definition, which every caller may make, writing the error response when
// there is none.
func (h *Handler) anyScript(w http.ResponseWriter, r *http.Request) (*script.Script, bool) {
	sc, err := h.deps.Scripts.GetByID(r.Context(), r.PathValue(pathID))
	if err != nil {
		httpjson.WriteError(w, http.StatusInternalServerError, errGetScript)
		return nil, false
	}
	if sc == nil {
		httpjson.WriteError(w, http.StatusNotFound, errScriptNot)
		return nil, false
	}
	return sc, true
}

// ownedScript resolves the script named by the path and refuses a caller who
// does not own it, writing the error response either way.
//
// Not-yours and does-not-exist are the same answer, for the same reason the
// tool surface gives them the same one: the difference would tell a caller that
// a script they may not read exists.
func (h *Handler) ownedScript(w http.ResponseWriter, r *http.Request, user *PortalIdentity) (*script.Script, bool) {
	sc, err := h.deps.Scripts.GetByID(r.Context(), r.PathValue(pathID))
	if err != nil {
		httpjson.WriteError(w, http.StatusInternalServerError, errGetScript)
		return nil, false
	}
	if sc == nil || !ownsScript(sc, user) {
		httpjson.WriteError(w, http.StatusNotFound, errScriptNot)
		return nil, false
	}
	return sc, true
}

// runnableScript resolves the script in the path for a caller who may run it:
// its owner, an administrator, or a principal it is granted to (#1846).
// Everybody else is answered as if it did not exist, as ownedScript answers.
func (h *Handler) runnableScript(w http.ResponseWriter, r *http.Request, user *PortalIdentity) (*script.Script, bool) {
	sc, err := h.deps.Scripts.GetByID(r.Context(), r.PathValue(pathID))
	if err != nil {
		httpjson.WriteError(w, http.StatusInternalServerError, errGetScript)
		return nil, false
	}
	if sc != nil && (ownsScript(sc, user) || h.granted(r, sc, user)) {
		return sc, true
	}
	httpjson.WriteError(w, http.StatusNotFound, errScriptNot)
	return nil, false
}

// granted reports whether the script is granted to the caller. A grant that
// cannot be read is no grant: the caller is refused rather than let in.
func (h *Handler) granted(r *http.Request, sc *script.Script, user *PortalIdentity) bool {
	if h.deps.Grants == nil {
		return false
	}
	ok, err := h.deps.Grants.Allows(r.Context(), sc.ID, user.caller())
	if err != nil {
		slog.Warn("scripts: reading run grants failed", keyScriptID, sc.ID, "error", logsan.SanitizeForLog(err.Error()))
	}
	return ok && err == nil
}

// auditGrantAct records a grant or a withdrawal as an act on the script.
func (h *Handler) auditGrantAct(r *http.Request, tool, scriptID string, params map[string]any, opErr error) {
	if user := h.deps.PortalUser(r); user != nil {
		h.auditScriptAct(r, user, scriptAct{tool: tool, scriptID: scriptID}, params, opErr)
	}
}

// requester is the portal caller as a run records who asked for it.
func (h *Handler) requester(w http.ResponseWriter, r *http.Request) (requester string, isAdmin, ok bool) {
	user := h.deps.PortalUser(r)
	if user == nil {
		httpjson.WriteError(w, http.StatusUnauthorized, "authentication required")
		return "", false, false
	}
	return user.Owner(), user.IsAdmin, true
}

// OwnedByCaller is ownedScript for a route mounted outside this package
// (#2180): it resolves the caller too, answering 401 when there is none, and
// reports the script's id and the caller's identity.
func (h *Handler) OwnedByCaller(w http.ResponseWriter, r *http.Request) (scriptID, actor string, ok bool) {
	user := h.deps.PortalUser(r)
	if user == nil {
		httpjson.WriteError(w, http.StatusUnauthorized, "authentication required")
		return "", "", false
	}
	sc, ok := h.ownedScript(w, r, user)
	if !ok {
		return "", "", false
	}
	return sc.ID, user.Owner(), true
}

// EditOwned applies mutate to the script in the path for its owner or an
// administrator, through the edit funnel, writing every refusal itself.
func (h *Handler) EditOwned(w http.ResponseWriter, r *http.Request, mutate func(*script.Script)) (*script.Script, bool) {
	user := h.deps.PortalUser(r)
	if user == nil {
		httpjson.WriteError(w, http.StatusUnauthorized, "authentication required")
		return nil, false
	}
	sc, ok := h.ownedScript(w, r, user)
	if !ok {
		return nil, false
	}
	before, after := *sc, *sc
	mutate(&after)
	return &after, h.applyEdit(w, r, &before, &after, user)
}

// ownsScript reports whether the caller may read a script's runs and source:
// its owner, or an administrator.
func ownsScript(sc *script.Script, user *PortalIdentity) bool {
	return user.IsAdmin || ownsEmail(sc.OwnerEmail, user.Owner())
}

// ownsEmail compares an owner with a caller, requiring both to be identified.
// A script whose owner could not be established would otherwise be owned by
// every caller the portal cannot name either, which is the same
// empty-matches-empty hole the scope rule closes.
func ownsEmail(ownerEmail, caller string) bool {
	return ownerEmail != "" && ownerEmail == caller
}
