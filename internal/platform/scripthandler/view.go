package scripthandler

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"time"

	"github.com/lib/pq"

	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/internal/platform/schedulefire"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptevents"
	"github.com/txn2/mcp-data-platform/pkg/script"
)

// Scripts reads a script by id, nil and nil for none.
type Scripts interface {
	GetByID(ctx context.Context, id string) (*script.Script, error)
}

// Reader reads the script_handlers view (View).
type Reader interface {
	List(ctx context.Context, f Filter) ([]Handler, int, error)
	Get(ctx context.Context, id string) (Handler, error)
	TypesOf(ctx context.Context, scriptIDs []string) (map[string][]string, error)
}

// Webhooks keeps webhook handlers (scriptevents.PostgresStore).
type Webhooks interface {
	AddHandler(ctx context.Context, n scriptevents.NewHandler) (scriptevents.Handler, bool, error)
	HandlerByID(ctx context.Context, id string) (scriptevents.Handler, error)
	Handlers(ctx context.Context, filter scriptevents.HandlerFilter) ([]scriptevents.Handler, error)
	EnableHandler(ctx context.Context, id string, enabled bool, actor string) error
	DeleteHandler(ctx context.Context, id string) error
}

// ScheduleStore keeps schedule handlers (scriptstore.Store): the schedule
// contract and the delete of one that produced no runs.
type ScheduleStore interface {
	script.ScheduleStore
	DeleteSchedule(ctx context.Context, id string) error
}

// Handler is one handler as every list reads it, from the script_handlers
// view: its kind, its type (the kind, or form for an endpoint on a form
// script), the script it starts and what it answers to.
type Handler struct {
	ID         string    `json:"id"`
	Kind       string    `json:"kind"`
	Type       string    `json:"type"`
	ScriptID   string    `json:"script_id"`
	ScriptName string    `json:"script_name"`
	OwnerEmail string    `json:"owner_email"`
	Target     string    `json:"target"`
	Enabled    bool      `json:"enabled"`
	CreatedBy  string    `json:"created_by"`
	CreatedAt  time.Time `json:"created_at"`
	// Environment is the application environment a schedule, webhook, data
	// or project handler runs in, empty for the last or for a script no
	// application holds (#3255).
	Environment string `json:"environment,omitempty"`
	// EventsNotRun is the events a webhook handler could not start a run for
	// since the last run it did start (#3193), and a project handler lately
	// (#3740), nil for none.
	EventsNotRun *scriptevents.NotRun `json:"events_not_run,omitempty"`
	// VersionsNotRun is the versions of its file a data event handler could
	// not start a run for since the last run it did start (#2439), nil for
	// none.
	VersionsNotRun *scriptevents.VersionsNotRun `json:"versions_not_run,omitempty"`
}

// Filter selects handlers. Every field narrows; a zero field does not. A nil
// ScriptIDs matches every script and an empty one none.
type Filter struct {
	// Types narrows to handlers of these types (endpoint, form, schedule,
	// webhook, data, project); none is a script-list type and matches no handler.
	Types     []string
	ScriptIDs []string
	// OwnerEmail narrows to the handlers of one person's scripts.
	OwnerEmail string
	Enabled    *bool
	// Search narrows to the handlers whose script name or target contains it.
	Search string
	Limit  int
	Offset int
}

// MaxListLimit bounds one page of a handler list.
const MaxListLimit = 500

// View reads the script_handlers view.
type View struct{ DB *sql.DB }

const viewColumns = `h.id, h.kind, h.type, h.script_id, s.name, s.owner_email, h.target, h.enabled, h.created_by, h.created_at,
       COALESCE(w.not_run_count, j.not_run_count, 0), COALESCE(w.not_run_event, ''), COALESCE(w.not_run_received_at, j.not_run_at), COALESCE(w.not_run_reason, j.not_run_reason, ''),
       COALESCE(d.not_run_count, 0), COALESCE(d.not_run_version, 0), d.not_run_at, COALESCE(d.not_run_reason, ''),
       COALESCE(w.environment, d.environment, c.environment, j.environment, '')`

// viewFrom is the view with each handler's script and, for a webhook, a data
// event and a project's, its own row, which keeps what started no run; it and a
// schedule's also name the environment it runs in (#3255).
const viewFrom = `
  FROM script_handlers h JOIN scripts s ON s.id = h.script_id
  LEFT JOIN script_webhook_handlers w ON h.kind = 'webhook' AND w.id = h.id
  LEFT JOIN script_data_handlers d ON h.kind = 'data' AND d.id = h.id
  LEFT JOIN script_project_handlers j ON h.kind = 'project' AND j.id = h.id
  LEFT JOIN script_schedules c ON h.kind = 'schedule' AND c.id = h.id`

// viewList is one page of the handlers a filter matches, and how many it
// matches in all.
const viewList = `SELECT ` + viewColumns + `, COUNT(*) OVER ()` + viewFrom + `
 WHERE ($1::text[] IS NULL OR h.type = ANY($1::text[]))
   AND ($2::uuid[] IS NULL OR h.script_id = ANY($2::uuid[]))
   AND ($3::text = '' OR lower(s.owner_email) = lower($3::text))
   AND ($4::boolean IS NULL OR h.enabled = $4::boolean)
   AND ($5::text = '' OR strpos(lower(s.name), lower($5::text)) > 0 OR strpos(lower(h.target), lower($5::text)) > 0)
 ORDER BY s.name, h.kind, h.created_at, h.id
 LIMIT $6 OFFSET $7`

func scanHandler(row interface{ Scan(...any) error }, extra ...any) (Handler, error) {
	var (
		h        Handler
		n        scriptevents.NotRun
		v        scriptevents.VersionsNotRun
		at, last sql.NullTime
	)
	dest := append([]any{
		&h.ID, &h.Kind, &h.Type, &h.ScriptID, &h.ScriptName, &h.OwnerEmail, &h.Target, &h.Enabled, &h.CreatedBy, &h.CreatedAt,
		&n.Count, &n.EventID, &at, &n.Reason, &v.Count, &v.Version, &last, &v.Reason, &h.Environment,
	}, extra...)
	err := row.Scan(dest...)
	if n.Count > 0 {
		n.ReceivedAt = at.Time
		h.EventsNotRun = &n
	}
	if v.Count > 0 {
		v.At = last.Time
		h.VersionsNotRun = &v
	}
	return h, err
}

// List is one page of the handlers filter matches, by script name, and how
// many it matches in all.
func (v View) List(ctx context.Context, f Filter) ([]Handler, int, error) {
	limit := f.Limit
	if limit <= 0 || limit > MaxListLimit {
		limit = MaxListLimit
	}
	var types, ids any
	if len(f.Types) > 0 {
		types = pq.Array(f.Types)
	}
	if f.ScriptIDs != nil {
		ids = pq.Array(f.ScriptIDs)
	}
	var enabled sql.NullBool
	if f.Enabled != nil {
		enabled = sql.NullBool{Bool: *f.Enabled, Valid: true}
	}
	rows, err := v.DB.QueryContext(ctx, viewList, types, ids, f.OwnerEmail, enabled, f.Search, limit, max(f.Offset, 0))
	if err != nil {
		return nil, 0, fmt.Errorf("listing handlers: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := []Handler{}
	total := 0
	for rows.Next() {
		h, err := scanHandler(rows, &total)
		if err != nil {
			return nil, 0, fmt.Errorf("scanning a handler: %w", err)
		}
		out = append(out, h)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, fmt.Errorf("listing handlers: %w", err)
	}
	return out, total, nil
}

// Get is one handler, ErrNotFound when none has the id.
func (v View) Get(ctx context.Context, id string) (Handler, error) {
	h, err := scanHandler(v.DB.QueryRowContext(ctx, `SELECT `+viewColumns+viewFrom+` WHERE h.id::text = $1`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return Handler{}, fmt.Errorf("no handler %s: %w", id, ErrNotFound)
	}
	if err != nil {
		return Handler{}, fmt.Errorf("reading handler %s: %w", id, err)
	}
	return h, nil
}

// TypesOf is each script's handler types, sorted and once each; a script
// with no handler is absent.
func (v View) TypesOf(ctx context.Context, scriptIDs []string) (map[string][]string, error) {
	out := map[string][]string{}
	if len(scriptIDs) == 0 {
		return out, nil
	}
	rows, err := v.DB.QueryContext(ctx, `SELECT DISTINCT script_id, type FROM script_handlers
		 WHERE script_id = ANY($1::uuid[]) ORDER BY script_id, type`, pq.Array(scriptIDs))
	if err != nil {
		return nil, fmt.Errorf("reading scripts' handler types: %w", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var id, t string
		if err := rows.Scan(&id, &t); err != nil {
			return nil, fmt.Errorf("scanning a script's handler type: %w", err)
		}
		out[id] = append(out[id], t)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("reading scripts' handler types: %w", err)
	}
	return out, nil
}

// The keys a schedule, webhook or data handler says what its next run does under:
// the version it executes, or why nothing will run (#2936, #2943).
const (
	fieldRunsVersion = "runs_version"
	fieldCannotRun   = "cannot_run"
)

// environmentNote says which version of sc a handler in env starts, or why it
// starts none (#2943), by the rule the scheduler resolves a fire with. It is
// "" for a script no application holds.
func (s *Service) environmentNote(ctx context.Context, sc *script.Script, env string) string {
	if s.Environments == nil {
		return ""
	}
	res, err := s.Environments.ForScript(ctx, sc.ID, env)
	if err != nil || !res.OK {
		return ""
	}
	version, err := schedulefire.Version(ctx, s.Environments, sc, env)
	switch refusal := schedulefire.Refused(err); {
	case refusal != nil:
		return fmt.Sprintf("It will not run in environment %s yet: %s.", res.Environment, refusal.Reason)
	case err != nil:
		return ""
	}
	return fmt.Sprintf("It runs version %d in environment %s.", version, res.Environment)
}

// withRun adds to a handler's fields what a run it starts in env executes.
func (s *Service) withRun(ctx context.Context, out map[string]any, sc *script.Script, env string) map[string]any {
	version, err := schedulefire.Version(ctx, s.Environments, sc, env)
	return withOutcome(ctx, out, version, err)
}

// withFire adds to a schedule's fields what its next fire does.
func (s *Service) withFire(ctx context.Context, out map[string]any, sc *script.Script, sched *script.Schedule) map[string]any {
	if s.Saved == nil {
		return s.withRun(ctx, out, sc, sched.Environment)
	}
	v, _, err := schedulefire.Reader{Environments: s.Environments, Saved: s.Saved}.Resolve(ctx, sc, sched, s.Now())
	if err != nil {
		return withOutcome(ctx, out, 0, err)
	}
	return withOutcome(ctx, out, v.Version, nil)
}

func withOutcome(ctx context.Context, out map[string]any, version int, err error) map[string]any {
	out = maps.Clone(out)
	switch refusal := schedulefire.Refused(err); {
	case refusal != nil:
		out[fieldCannotRun] = refusal.Reason
	case err != nil:
		slog.WarnContext(ctx, "handlers: reading what a handler runs failed", "error", logsan.SanitizeForLog(err.Error()))
	default:
		out[fieldRunsVersion] = version
	}
	return out
}
