// Package startable says which handlers of the automations cannot start a run
// now, and why, for a list of them at once (#3399, #3400, #3402). It asks the
// rules the scheduler and the event queue ask before they start one, over rows
// read together, so a list needs no statement for each row.
package startable

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/lib/pq"
	"golang.org/x/sync/errgroup"

	"github.com/txn2/mcp-data-platform/internal/application/appenv"
	"github.com/txn2/mcp-data-platform/internal/platform/schedulefire"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptevents"
	"github.com/txn2/mcp-data-platform/pkg/script"
)

// Problem is why one handler that is on starts nothing.
type Problem struct {
	Handler, Script, Kind string
	// Reason is a sentence for a person. It names a parameter, a file, a source
	// or a connection, and repeats no value.
	Reason string
}

// Reader reads them.
type Reader struct {
	DB  *sql.DB
	Now func() time.Time
	// Connection reports whether calls on a connection of the name can happen
	// here; nil takes every one as there.
	Connection func(name string) bool
}

// The kinds of handlers, as the script_handlers view names them.
const (
	kindSchedule = "schedule"
	kindWebhook  = "webhook"
	kindData     = "data"
	kindProject  = "project"
	kindEndpoint = "endpoint"
	kindWatch    = "watch"
	kindOther    = "integration"
)

// handler is one handler that is on, with what its kind needs.
type handler struct {
	id, script, kind, env string
	schedule              script.Schedule
	// target is the source, the file or the connection it is about, and there
	// and off what became of it.
	target     string
	there, off bool
}

// Read is the problems of the handlers of scripts, or of every script when nil,
// in the order of the handlers.
func (r Reader) Read(ctx context.Context, scripts []string) ([]Problem, error) {
	var ids any
	if scripts != nil {
		ids = pq.Array(scripts)
	}
	var (
		handlers []handler
		saved    map[string]*script.Script
		envs     environments
	)
	g, gctx := errgroup.WithContext(ctx)
	g.Go(func() (err error) { handlers, err = r.handlers(gctx, ids); return err })
	g.Go(func() (err error) { saved, err = r.scripts(gctx, ids); return err })
	g.Go(func() (err error) { envs, err = r.environments(gctx, ids); return err })
	if err := g.Wait(); err != nil {
		return nil, fmt.Errorf("reading what starts the automations: %w", err)
	}
	versions, err := r.versions(ctx, handlers, saved, envs)
	if err != nil {
		return nil, err
	}
	out := []Problem{}
	works := map[string]bool{}
	for i := range handlers {
		h := &handlers[i]
		sc := saved[h.script]
		if sc == nil {
			continue
		}
		reason, err := r.reason(ctx, h, sc, envs, versions)
		if err != nil {
			return nil, err
		}
		if reason != "" {
			out = append(out, Problem{Handler: h.id, Script: h.script, Kind: h.kind, Reason: reason})
		} else {
			works[h.script] = true
		}
	}
	sayNothingStarts(out, works)
	return out, nil
}

// sayNothingStarts adds to a deleted file that no other handler starts the
// automation: works holds the automations that something starts.
func sayNothingStarts(problems []Problem, works map[string]bool) {
	for i := range problems {
		if p := &problems[i]; p.Reason == fileGone && !works[p.Script] {
			p.Reason += " Nothing starts this automation any more."
		}
	}
}

const handlersStmt = `
	SELECT c.id::text, c.script_id::text, 'schedule', c.environment, c.cron_spec, c.timezone, c.params,
	       COALESCE(TO_CHAR(c.ends_on, 'YYYY-MM-DD'), ''), '', TRUE, FALSE
	  FROM script_schedules c WHERE c.enabled AND ($1::uuid[] IS NULL OR c.script_id = ANY($1::uuid[]))
	UNION ALL
	SELECT w.id::text, w.script_id::text, 'webhook', w.environment, '', '', '{}'::jsonb, '', w.source,
	       src.name IS NOT NULL, NOT COALESCE(src.enabled, TRUE)
	  FROM script_webhook_handlers w LEFT JOIN webhook_sources src ON src.name = w.source
	 WHERE w.enabled AND ($1::uuid[] IS NULL OR w.script_id = ANY($1::uuid[]))
	UNION ALL
	SELECT d.id::text, d.script_id::text, 'data', d.environment, '', '', '{}'::jsonb, '', COALESCE(f.name, ''),
	       f.file_id IS NOT NULL, FALSE
	  FROM script_data_handlers d LEFT JOIN stored_files f ON f.kind = d.file_kind AND f.file_id = d.file_id
	 WHERE d.enabled AND ($1::uuid[] IS NULL OR d.script_id = ANY($1::uuid[]))
	UNION ALL
	SELECT j.id::text, j.script_id::text, 'project', j.environment, '', '', '{}'::jsonb, '', '', TRUE, FALSE
	  FROM script_project_handlers j WHERE j.enabled AND ($1::uuid[] IS NULL OR j.script_id = ANY($1::uuid[]))
	UNION ALL
	SELECT e.id::text, e.script_id::text, 'endpoint', '', '', '', '{}'::jsonb, '', e.name, TRUE, FALSE
	  FROM script_endpoints e WHERE e.enabled AND ($1::uuid[] IS NULL OR e.script_id = ANY($1::uuid[]))
	UNION ALL
	SELECT h.id::text, h.script_id::text, h.kind, '', '', '', '{}'::jsonb, '', h.connection, TRUE, FALSE
	  FROM call_handlers h WHERE h.enabled AND ($1::uuid[] IS NULL OR h.script_id = ANY($1::uuid[]))
	UNION ALL
	SELECT b.id::text, b.script_id::text, 'integration', '', '', '', '{}'::jsonb, '', b.operation, TRUE, FALSE
	  FROM integration_bindings b WHERE $1::uuid[] IS NULL OR b.script_id = ANY($1::uuid[])
	 ORDER BY 2, 3, 1`

func (r Reader) handlers(ctx context.Context, ids any) ([]handler, error) {
	rows, err := r.DB.QueryContext(ctx, handlersStmt, ids)
	if err != nil {
		return nil, fmt.Errorf("listing handlers: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []handler
	for rows.Next() {
		var h handler
		var params []byte
		s := &h.schedule
		if err := rows.Scan(&h.id, &h.script, &h.kind, &h.env, &s.CronSpec, &s.Timezone, &params, &s.EndsOn, &h.target, &h.there, &h.off); err != nil {
			return nil, fmt.Errorf("reading a handler: %w", err)
		}
		if err := json.Unmarshal(params, &s.Params); err != nil {
			return nil, fmt.Errorf("reading the values of a schedule: %w", err)
		}
		s.ID, s.ScriptID, s.Environment = h.id, h.script, h.env
		out = append(out, h)
	}
	return out, ended(rows, "handlers")
}

// ended is why the listing of what stopped before its end, nil when it did not.
func ended(rows *sql.Rows, what string) error {
	if err := rows.Err(); err != nil {
		return fmt.Errorf("listing %s: %w", what, err)
	}
	return nil
}

const scriptsStmt = `
	SELECT s.id::text, s.name, s.enabled, s.status, s.superseded_by, s.library, s.version, COALESCE(s.released_version, 0)
	  FROM scripts s
	 WHERE ($1::uuid[] IS NULL OR s.id = ANY($1::uuid[])) AND s.id IN (SELECT script_id FROM script_handlers)`

func (r Reader) scripts(ctx context.Context, ids any) (map[string]*script.Script, error) {
	rows, err := r.DB.QueryContext(ctx, scriptsStmt, ids)
	if err != nil {
		return nil, fmt.Errorf("listing automations: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := map[string]*script.Script{}
	for rows.Next() {
		sc := &script.Script{}
		if err := rows.Scan(&sc.ID, &sc.Name, &sc.Enabled, &sc.Status, &sc.SupersededBy, &sc.Library, &sc.Version, &sc.ReleasedVersion); err != nil {
			return nil, fmt.Errorf("reading an automation: %w", err)
		}
		out[sc.ID] = sc
	}
	return out, ended(rows, "automations")
}

// environments is each script's environments, first to last: an appenv.Resolver
// over rows already read.
type environments map[string][]appenv.Script

// ForScript answers as the store's own does.
func (e environments) ForScript(_ context.Context, scriptID, env string) (*appenv.Script, error) {
	list, ok := e[scriptID]
	if !ok {
		return &appenv.Script{}, nil
	}
	for i := range list {
		if list[i].Environment == env || (env == "" && list[i].Last) {
			return &list[i], nil
		}
	}
	return nil, appenv.ErrNoEnvironment
}

const environmentsStmt = `
	SELECT p.part_id, COALESCE(e.name, ''), COALESCE(e.released_only, false), COALESCE(pin.version, 0),
	       COALESCE(e.position = MAX(e.position) OVER (PARTITION BY p.part_id), false), COUNT(e.name) OVER (PARTITION BY p.part_id) = 1
	  FROM application_parts p
	  LEFT JOIN application_environments e ON e.application_id = p.application_id
	  LEFT JOIN application_release_pins pin
	    ON pin.application_id = p.application_id AND pin.number = e.release
	   AND pin.kind = 'script' AND pin.part_id = p.part_id
	 WHERE p.kind = 'script' AND ($1::uuid[] IS NULL OR p.part_id = ANY(($1::uuid[])::text[]))
	 ORDER BY p.part_id, e.position`

func (r Reader) environments(ctx context.Context, ids any) (environments, error) {
	rows, err := r.DB.QueryContext(ctx, environmentsStmt, ids)
	if err != nil {
		return nil, fmt.Errorf("listing environments: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := environments{}
	for rows.Next() {
		id, e := "", appenv.Script{OK: true}
		if err := rows.Scan(&id, &e.Environment, &e.ReleasedOnly, &e.Version, &e.Last, &e.Single); err != nil {
			return nil, fmt.Errorf("reading an environment: %w", err)
		}
		if e.Environment == "" {
			out[id] = []appenv.Script{}
			continue
		}
		out[id] = append(out[id], e)
	}
	return out, ended(rows, "environments")
}

// versions is the parameters of saved versions already read.
type versions map[string]map[int]*script.Version

// GetVersion is the version, nil for one that is not in the history.
func (v versions) GetVersion(_ context.Context, scriptID string, version int) (*script.Version, error) {
	return v[scriptID][version], nil
}

// nextVersions is the version the next run of each handler would execute: the
// automation and the number, each in its own list.
func nextVersions(ctx context.Context, handlers []handler, saved map[string]*script.Script, envs environments) (ids []string, numbers []int64) {
	for i := range handlers {
		h := &handlers[i]
		sc := saved[h.script]
		if sc == nil || !startsRuns(h.kind) {
			continue
		}
		if n, err := schedulefire.Version(ctx, envs, sc, h.env); err == nil {
			ids, numbers = append(ids, h.script), append(numbers, int64(n))
		}
	}
	return ids, numbers
}

// versions reads the version each handler's next run would execute.
func (r Reader) versions(ctx context.Context, handlers []handler, saved map[string]*script.Script, envs environments) (versions, error) {
	ids, numbers := nextVersions(ctx, handlers, saved, envs)
	out := versions{}
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := r.DB.QueryContext(ctx, `SELECT v.script_id::text, v.version, v.params FROM script_versions v
		  JOIN (SELECT DISTINCT * FROM unnest($1::uuid[], $2::int[])) AS w(id, n) ON v.script_id = w.id AND v.version = w.n`,
		pq.Array(ids), pq.Array(numbers))
	if err != nil {
		return nil, fmt.Errorf("reading what the automations take: %w", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		v := &script.Version{}
		var params []byte
		if err := rows.Scan(&v.ScriptID, &v.Version, &params); err != nil {
			return nil, fmt.Errorf("reading what an automation takes: %w", err)
		}
		if err := json.Unmarshal(params, &v.Params); err != nil {
			return nil, fmt.Errorf("reading the parameters of an automation: %w", err)
		}
		if out[v.ScriptID] == nil {
			out[v.ScriptID] = map[int]*script.Version{}
		}
		out[v.ScriptID][v.Version] = v
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("reading what the automations take: %w", err)
	}
	return out, nil
}

// startsRuns is a kind that binds values and starts a run with them.
func startsRuns(kind string) bool {
	return kind == kindSchedule || kind == kindWebhook || kind == kindData || kind == kindProject
}

// reason is why h starts nothing, "" when it does.
func (r Reader) reason(ctx context.Context, h *handler, sc *script.Script, envs environments, saved versions) (string, error) {
	if why := gone(h); why != "" {
		return why, nil
	}
	if h.kind != kindEndpoint && !startsRuns(h.kind) {
		return r.callReason(h, sc), nil
	}
	if why := Off(sc); why != "" {
		return why, nil
	}
	if h.kind == kindEndpoint {
		return "", nil
	}
	if why := unreadable(h); why != "" {
		return why, nil
	}
	return r.refusal(ctx, h, sc, envs, saved)
}

// refusal is why the rule a run is started by refuses h, "" when it does not.
func (r Reader) refusal(ctx context.Context, h *handler, sc *script.Script, envs environments, saved versions) (string, error) {
	v, err := r.resolve(ctx, h, sc, envs, saved)
	refusal := schedulefire.Refused(err)
	if err != nil && refusal == nil {
		return "", fmt.Errorf("resolving a run: %w", err)
	}
	if refusal == nil {
		return "", nil
	}
	if name := missing(h, v); name != "" {
		if h.kind == kindSchedule {
			return fmt.Sprintf("The schedule has no value for “%s”, which the automation needs now.", name), nil
		}
		return fmt.Sprintf("The automation needs a value for “%s”, and the event does not give one.", name), nil
	}
	return sentence(refusal.Reason), nil
}

// unreadable is why a schedule's expression or time zone means nothing here.
func unreadable(h *handler) string {
	if h.kind != kindSchedule {
		return ""
	}
	if _, err := h.schedule.Cron(); err != nil {
		return "The schedule cannot be read: " + err.Error() + "."
	}
	return ""
}

// resolve asks the rule a fire or an event is started by. The version is given
// with the refusal, where there is one.
func (r Reader) resolve(ctx context.Context, h *handler, sc *script.Script, envs environments, saved versions) (*script.Version, error) {
	n, err := schedulefire.Version(ctx, envs, sc, h.env)
	if err != nil {
		return nil, err
	}
	v := saved[sc.ID][n]
	if h.kind == kindSchedule {
		_, _, err = schedulefire.Reader{Environments: envs, Saved: saved}.Resolve(ctx, sc, &h.schedule, r.Now())
	} else {
		_, _, err = scriptevents.Reader{Environments: envs, Saved: saved}.Resolve(ctx, sc, h.env)
	}
	return v, err
}

// missing is the first parameter v needs that h gives no value, by the name
// people see.
func missing(h *handler, v *script.Version) string {
	if v == nil {
		return ""
	}
	for i := range v.Params {
		p := &v.Params[i]
		if _, given := h.schedule.Params[p.Name]; p.Required && p.Default == nil && p.Bind == "" && !given {
			return Label(*p)
		}
	}
	return ""
}

// Label is the name of a parameter people see.
func Label(p script.Param) string {
	if p.Label != "" {
		return p.Label
	}
	return p.Name
}

const fileGone = "The file was deleted."

// gone is what became of the file or the source h listens to.
func gone(h *handler) string {
	switch {
	case h.kind == kindData && !h.there:
		return fileGone
	case h.kind == kindWebhook && !h.there:
		return "The source was deleted. It starts again if a source with the same name is created."
	case h.kind == kindWebhook && h.off:
		return "The source is turned off."
	}
	return ""
}

// callReason is why a handler of tool calls does nothing. A policy and a
// transform work on calls while their automation is turned off, a watch starts
// runs of it.
func (r Reader) callReason(h *handler, sc *script.Script) string {
	if h.kind == kindOther {
		return ""
	}
	if r.Connection != nil && !r.Connection(h.target) {
		return fmt.Sprintf("The connection “%s” no longer exists.", h.target)
	}
	if h.kind == kindWatch {
		return Off(sc)
	}
	return ""
}

// Off is why nothing starts an automation at all, "" when something can.
func Off(sc *script.Script) string {
	switch {
	case sc.Library:
		return "It is a library. Other automations use it, and it does not run."
	case !sc.Enabled:
		return "The automation is turned off."
	case sc.Status == script.StatusSuperseded:
		return fmt.Sprintf("The automation is outdated. Use “%s” instead.", sc.SupersededBy)
	case sc.Status == script.StatusDeprecated:
		return "The automation is outdated."
	}
	return ""
}

// sentence is a refusal of the platform as it stands in a list.
func sentence(reason string) string {
	reason = strings.TrimSuffix(strings.ReplaceAll(reason, "`", "\""), ".")
	if reason == "" {
		return ""
	}
	return strings.ToUpper(reason[:1]) + reason[1:] + "."
}
