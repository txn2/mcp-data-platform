// Package runagain is what the page of one run says beside the run itself
// (#3417) and running an automation again with the values of an earlier run
// (#3407, #3417).
//
// The values of a run are read by whoever reads the whole run: the
// automation's owner, administrators and the person who asked for it. A value
// that holds a secret is named and never shown, and is not taken from the
// earlier run either: the person enters it again.
package runagain

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/lib/pq"
	"golang.org/x/sync/errgroup"

	"github.com/txn2/mcp-data-platform/internal/automation/runfact"
	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptevents"
	"github.com/txn2/mcp-data-platform/internal/reqlog"
	"github.com/txn2/mcp-data-platform/internal/runstate"
	"github.com/txn2/mcp-data-platform/pkg/audit"
	"github.com/txn2/mcp-data-platform/pkg/script"
)

const maxBody = 64 << 10

// For is what an earlier run was started for, each nil when it was not: a webhook
// event, a file's version or what happened in a project.
type For struct{ Event, Data, ProjectEvent map[string]any }

// Deps is what the routes read.
type Deps struct {
	DB *sql.DB
	// Run reads the run in the path for a caller who reads all of it, writing
	// the refusal itself.
	Run func(w http.ResponseWriter, r *http.Request) (*script.Run, bool)
	// Current is the version a run started now would run, and why none can be
	// started now.
	Current func(ctx context.Context, scriptID string) (version *script.Version, refusal string, err error)
	// Start starts the automation in the path, answering for it.
	Start func(w http.ResponseWriter, r *http.Request, params map[string]any, of For)
	// Who is the address of the signed-in person, empty for nobody.
	Who func(*http.Request) string
	// Keep is how long a finished run is kept.
	Keep time.Duration
}

type api struct{ Deps }

// Mount serves the routes.
func Mount(mux *http.ServeMux, wrap func(http.Handler) http.Handler, d Deps) {
	a := &api{Deps: d}
	mux.Handle("GET /api/v1/portal/scripts/{id}/runs/{runID}/more", wrap(http.HandlerFunc(a.more)))
	mux.Handle("GET /api/v1/portal/scripts/{id}/runs/{runID}/again", wrap(http.HandlerFunc(a.values)))
	mux.Handle("POST /api/v1/portal/scripts/{id}/runs/{runID}/again", wrap(http.HandlerFunc(a.again)))
	mux.Handle("GET /api/v1/portal/scripts/{id}/used-values", wrap(http.HandlerFunc(a.used)))
}

func (*api) fail(w http.ResponseWriter, r *http.Request, err error) {
	reqlog.Failed(r, "runs: reading failed", err)
	httpjson.WriteError(w, http.StatusInternalServerError, "This part could not be loaded. Try again.")
}

// More is what the page of a run says beside the run.
type More struct {
	// Failure is what happened and what to do, for a run that failed.
	Failure *runfact.Failure `json:"failure,omitempty"`
	// KeptDays is how many days a run is kept after it ends, and KeptUntil
	// when this one is deleted.
	KeptDays  int        `json:"kept_days" example:"365"`
	KeptUntil *time.Time `json:"kept_until,omitempty"`
	// NewestID and NewestStatus are the automation's newest run, when it is a
	// later one, and NewestLooked that somebody looked at its failure.
	NewestID     string `json:"newest_id,omitempty" example:"dpx_7c1e90"`
	NewestStatus string `json:"newest_status,omitempty" example:"failed"`
	NewestLooked bool   `json:"newest_looked,omitempty"`
	// GoneFiles are the ids of its files that were deleted later.
	GoneFiles []string `json:"gone_files"`
}

// more answers what the page says beside the run.
//
// @Summary      Read what a run means
// @Description  Beside GET .../runs/{runID}: for a failed run what happened, what to do and the line of the code where it stopped; how many days runs are kept and when this one is deleted; the newest run of the automation when it is a later one; and which of the run's files were deleted since. For whoever reads the whole run; anyone else reads failure in the list of runs.
// @Tags         Scripts
// @Produce      json
// @Param        id     path  string  true  "Script ID"
// @Param        runID  path  string  true  "Run ID"
// @Success      200  {object}  More
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/scripts/{id}/runs/{runID}/more [get]
func (a *api) more(w http.ResponseWriter, r *http.Request) {
	run, ok := a.Run(w, r)
	if !ok {
		return
	}
	out := More{KeptDays: int(a.Keep / (24 * time.Hour)), GoneFiles: []string{}}
	if run.Status == script.RunStatusFailed {
		f := runfact.Of(run.Cause, run.Error)
		out.Failure = &f
	}
	if run.FinishedAt != nil && a.Keep > 0 {
		until := run.FinishedAt.Add(a.Keep).UTC()
		out.KeptUntil = &until
	}
	g, ctx := errgroup.WithContext(r.Context())
	g.Go(func() error {
		err := a.DB.QueryRowContext(ctx, `SELECT id, status, looked_at IS NOT NULL FROM script_runs
			WHERE script_id = $1::uuid ORDER BY created_at DESC, id DESC LIMIT 1`, run.ScriptID).Scan(&out.NewestID, &out.NewestStatus, &out.NewestLooked)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("reading the newest run: %w", err)
		}
		if out.NewestID == run.ID {
			out.NewestID, out.NewestStatus, out.NewestLooked = "", "", false
		}
		return nil
	})
	g.Go(func() (err error) { out.GoneFiles, err = a.gone(ctx, run); return err })
	if err := g.Wait(); err != nil {
		a.fail(w, r, err)
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, out)
}

// gone is the files of the run that are no longer there.
func (a *api) gone(ctx context.Context, run *script.Run) ([]string, error) {
	assets, resources := []string{}, []string{}
	for _, o := range run.Outputs {
		if o.AssetID != "" {
			assets = append(assets, o.AssetID)
		}
		if o.ResourceID != "" {
			resources = append(resources, o.ResourceID)
		}
	}
	out := []string{}
	if len(assets)+len(resources) == 0 {
		return out, nil
	}
	err := a.DB.QueryRowContext(ctx, `SELECT COALESCE(array_agg(id), '{}') FROM (
		SELECT DISTINCT id FROM unnest($1::text[]) id WHERE NOT EXISTS (SELECT 1 FROM portal_assets a WHERE a.id = id.id AND a.deleted_at IS NULL)
		UNION
		SELECT DISTINCT id FROM unnest($2::text[]) id WHERE NOT EXISTS (SELECT 1 FROM resources f WHERE f.id = id.id AND f.deleted_at IS NULL)) t`,
		pq.Array(assets), pq.Array(resources)).Scan(pq.Array(&out))
	if err != nil {
		return nil, fmt.Errorf("reading which files are gone: %w", err)
	}
	return out, nil
}

// Values are the values of an earlier run, beside the form of the version that
// would run now.
type Values struct {
	// RunVersion is the version that run had and Version the one that would run
	// now.
	RunVersion int `json:"run_version" example:"8"`
	Version    int `json:"version" example:"9"`
	// Values are the ones to fill the form with.
	Values map[string]any `json:"values"`
	// Enter are the names of values that hold a secret: they are not shown,
	// and are entered again.
	Enter []string `json:"enter"`
	// New are the questions that run did not have, Gone the names of its values
	// that are not asked any more, and Wrong its values that do not fit now.
	New   []string `json:"new"`
	Gone  []string `json:"gone"`
	Wrong []Wrong  `json:"wrong"`
	// Event is what started that run, when it was an event or a new version of
	// a file: send with_event to start the new run with it.
	Event *Event `json:"event,omitempty"`
	// Refusal is why it cannot be run now.
	Refusal string `json:"refusal,omitempty"`
}

// Wrong is a value that does not fit the form as it is now.
type Wrong struct {
	Name   string `json:"name" example:"region"`
	Reason string `json:"reason"`
}

// Event is what started a run.
type Event struct {
	Kind       string `json:"kind" example:"webhook" enums:"webhook,data,project"`
	Source     string `json:"source,omitempty" example:"shop-orders"`
	ID         string `json:"id,omitempty" example:"evt_81"`
	ReceivedAt string `json:"received_at,omitempty" example:"2026-12-14T07:00:00Z"`
}

// values answers what a form is filled with to run the automation again.
//
// @Summary      Read the values of an earlier run
// @Description  The values of a run, to fill the form with: beside them the ones that hold a secret (named, never shown, to be entered again), the questions that are new since, the values that are not asked any more, the ones that do not fit now with the reason, the event that started the run, and why the automation cannot be run now. For whoever reads the whole run.
// @Tags         Scripts
// @Produce      json
// @Param        id     path  string  true  "Script ID"
// @Param        runID  path  string  true  "Run ID"
// @Success      200  {object}  Values
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/scripts/{id}/runs/{runID}/again [get]
func (a *api) values(w http.ResponseWriter, r *http.Request) {
	run, ok := a.Run(w, r)
	if !ok {
		return
	}
	version, refusal, err := a.Current(r.Context(), run.ScriptID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	out := Values{RunVersion: run.Version, Values: map[string]any{}, Refusal: refusal, Event: eventOf(run)}
	params := []script.Param{}
	if version != nil {
		out.Version, params = version.Version, version.Params
	}
	carried := carry(run.Params, params)
	out.Values, out.Enter, out.New, out.Gone, out.Wrong = carried.values, carried.enter, carried.added, carried.gone, carried.wrong
	if repeats := refuse(run); repeats != "" && out.Refusal == "" {
		out.Refusal = repeats
	}
	httpjson.WriteJSON(w, http.StatusOK, out)
}

// refuse is why a run cannot be repeated whoever asks.
func refuse(run *script.Run) string {
	if run.Call != nil || run.CallHandlerID != "" {
		return "This run belongs to a call that somebody made, so it cannot be repeated. It runs again with the next call."
	}
	return ""
}

func eventOf(run *script.Run) *Event {
	text := func(m map[string]any, key string) string { s, _ := m[key].(string); return s }
	switch {
	case run.Event != nil:
		return &Event{Kind: "webhook", Source: text(run.Event, scriptevents.KeySource), ID: text(run.Event, scriptevents.KeyID), ReceivedAt: text(run.Event, scriptevents.KeyReceivedAt)}
	case run.Data != nil:
		return &Event{Kind: "data", Source: text(run.Data, "name"), ID: text(run.Data, "reference")}
	case run.ProjectEvent != nil:
		return &Event{Kind: runstate.TriggerProject}
	}
	return nil
}

// carried is what an earlier run's values are for the form of now.
type carried struct {
	values map[string]any
	enter  []string
	added  []string
	gone   []string
	wrong  []Wrong
}

func carry(from map[string]any, params []script.Param) carried {
	out := carried{values: map[string]any{}, enter: []string{}, added: []string{}, gone: []string{}, wrong: []Wrong{}}
	asked := map[string]bool{}
	for _, p := range params {
		asked[p.Name] = true
		value, had := from[p.Name]
		switch {
		case p.Bind != "":
			// The value of whoever runs it now is taken, never an earlier one.
		case !had:
			out.added = append(out.added, p.Name)
		case Secret(p.Name, value):
			out.enter = append(out.enter, p.Name)
		default:
			if _, err := script.BindParams([]script.Param{p}, map[string]any{p.Name: value}); err != nil {
				out.wrong = append(out.wrong, Wrong{Name: p.Name, Reason: err.Error()})
				continue
			}
			out.values[p.Name] = value
		}
	}
	for name := range from {
		if !asked[name] {
			out.gone = append(out.gone, name)
		}
	}
	slices.Sort(out.gone)
	return out
}

const hidden = "[REDACTED]"

// Secret reports whether a value given to a run holds a secret, by the rule
// the audit log keeps none by.
func Secret(name string, value any) bool {
	clean := audit.SanitizeParameters(map[string]any{name: value})
	return strings.Count(asText(clean), hidden) > strings.Count(asText(map[string]any{name: value}), hidden)
}

func asText(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		return ""
	}
	return string(b)
}

// Again is a repeated run.
type Again struct {
	// Values are all the values of the new run, as the form was sent. Without
	// them it gets the ones of the earlier run.
	Values map[string]any `json:"values,omitempty"`
	// WithEvent starts it with the event that started the earlier run.
	WithEvent bool `json:"with_event,omitempty"`
}

// again runs the automation again.
//
// @Summary      Run an automation again
// @Description  Starts the version that runs now with the values of an earlier run, or with values when they are sent, and with the event that started the earlier run when with_event is set. A value that holds a secret is never taken from the earlier run: without it in values the request is refused, naming it. So is a value that does not fit the form any more. The new run is one that the caller asked for, under the same rules as POST .../runs. Answers 202 with the new run's id.
// @Tags         Scripts
// @Accept       json
// @Produce      json
// @Param        id     path  string  true   "Script ID"
// @Param        runID  path  string  true   "Run ID"
// @Param        body   body  Again   false  "The values, when they are other ones"
// @Success      202  {object}  map[string]any
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      409  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/scripts/{id}/runs/{runID}/again [post]
func (a *api) again(w http.ResponseWriter, r *http.Request) {
	run, ok := a.Run(w, r)
	if !ok {
		return
	}
	var body Again
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBody)).Decode(&body); err != nil && !errors.Is(err, io.EOF) {
		httpjson.WriteError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	version, refusal, err := a.Current(r.Context(), run.ScriptID)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	var values map[string]any
	if refusal == "" {
		values, refusal = body.valuesFor(run, version)
	}
	if refusal != "" {
		httpjson.WriteError(w, http.StatusBadRequest, refusal)
		return
	}
	var of For
	if body.WithEvent {
		of = For{Event: run.Event, Data: run.Data, ProjectEvent: run.ProjectEvent}
	}
	a.Start(w, r, values, of)
}

// valuesFor is the values the new run gets, or why it cannot be started.
func (body Again) valuesFor(run *script.Run, version *script.Version) (values map[string]any, refusal string) {
	if refusal = refuse(run); refusal != "" {
		return nil, refusal
	}
	if body.WithEvent && eventOf(run) == nil {
		return nil, "No event started this run."
	}
	if body.Values != nil {
		return body.Values, ""
	}
	return taken(carry(run.Params, version.Params), version.Params)
}

// taken is the values of the earlier run as they are, or why the form has to
// be filled in.
func taken(c carried, params []script.Param) (values map[string]any, refusal string) {
	needed := map[string]bool{}
	labels := map[string]string{}
	for _, p := range params {
		needed[p.Name] = p.Required && p.Default == nil
		labels[p.Name] = p.Name
		if p.Label != "" {
			labels[p.Name] = p.Label
		}
	}
	for _, name := range c.enter {
		return nil, fmt.Sprintf("Enter “%s” again. It holds a secret, so it is not taken from the earlier run.", labels[name])
	}
	for _, one := range c.wrong {
		return nil, fmt.Sprintf("“%s” does not fit any more: %s", labels[one.Name], one.Reason)
	}
	for _, name := range c.added {
		if needed[name] {
			return nil, fmt.Sprintf("“%s” is new and needs a value.", labels[name])
		}
	}
	return c.values, ""
}
