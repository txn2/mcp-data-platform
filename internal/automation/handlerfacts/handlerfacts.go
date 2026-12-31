// Package handlerfacts reads what the page of an automation shows beside each
// of its handlers (#3409): who added it and when, how often it started the
// automation, the last time, and the version a change of it is based on.
//
// The routes that use it have decided already that the caller may read the
// automation's handlers.
package handlerfacts

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/lib/pq"

	"github.com/txn2/mcp-data-platform/internal/basedon"
	"github.com/txn2/mcp-data-platform/internal/nojit"
)

// The days whose requests and calls are counted. A request has one name to be
// found by; the calls of a policy are found by reading every call.
const (
	requestDays = 30
	callDays    = 1
)

// Facts are one handler's.
type Facts struct {
	// Version is what a change is based on (If-Match): it follows the
	// handler's settings, not what it did.
	Version   string    `json:"version" example:"9b74c9897bac770ffc029102a200c5de"`
	CreatedAt time.Time `json:"created_at"`
	CreatedBy string    `json:"created_by" example:"sam@example.com"`
	// Runs are the runs it started, for a schedule, a webhook, a data event and
	// a watch, and Calls the requests to an endpoint or the calls a policy or a
	// transform worked on.
	Runs  *Runs  `json:"runs,omitempty"`
	Calls *Calls `json:"calls,omitempty"`
	// Source is a webhook's.
	Source *Source `json:"source,omitempty"`
	// File is a data event's, absent when it was deleted.
	File *File `json:"file,omitempty"`

	changedBy string
	changedAt time.Time
}

// Runs are counted since the handler was added.
type Runs struct {
	Total int  `json:"total" example:"412"`
	Last  *Run `json:"last,omitempty"`
}

// Run is one run.
type Run struct {
	ID     string    `json:"id"`
	Status string    `json:"status" example:"succeeded"`
	At     time.Time `json:"at"`
}

// Calls are those of the last Days.
type Calls struct {
	Days  int        `json:"days" example:"30"`
	Total int        `json:"total" example:"1204"`
	Last  *time.Time `json:"last,omitempty"`
}

// Source is what a webhook's source is now.
type Source struct {
	// Kind is form, mailbox, database or system.
	Kind string `json:"kind" example:"form"`
	// Title is what a form is called.
	Title   string `json:"title,omitempty" example:"Holiday opening hours"`
	Enabled bool   `json:"enabled"`
	// Waiting are its events that wait to start this automation, and Skipped
	// those that came when too many waited (GET /portal/scripts/{id}/events
	// says how many that is).
	Waiting int `json:"waiting" example:"64"`
	Skipped int `json:"skipped" example:"0"`
}

// File is what a data event's file is now.
type File struct {
	Kind string `json:"kind" enums:"resource,asset" example:"resource"`
	ID   string `json:"id" example:"8c1f0b7ad1e24b6c9a53e2f7c6d4b8a1"`
	Name string `json:"name" example:"Price list 2027.xlsx"`
	// Owner is who may choose it, beside administrators.
	Owner   string `json:"owner" example:"sam@example.com"`
	Version int    `json:"version" example:"3"`
	// Folder is a resource's, empty for one in none.
	Folder  string     `json:"folder,omitempty" example:"finance/archive"`
	SavedAt *time.Time `json:"saved_at,omitempty"`
}

// fileJSON is a File of the stored_files row f.
const fileJSON = `json_build_object('kind', f.kind, 'id', f.file_id, 'name', f.name, 'owner', f.owner_email, 'version', f.version,
	'folder', COALESCE((SELECT x.path FROM resources x WHERE f.kind = 'resource' AND x.id = f.file_id), ''),
	'saved_at', (SELECT MAX(v.saved_at) FROM file_versions v WHERE v.kind = f.kind AND v.file_id = f.file_id))`

// Reader reads them.
type Reader struct{ DB *sql.DB }

// ErrNoFile is that a file is not there any more.
var ErrNoFile = errors.New("the file is not there any more")

// File is a file as a form shows it, or ErrNoFile.
func (r Reader) File(ctx context.Context, kind, id string) (*File, error) {
	var raw []byte
	err := r.DB.QueryRowContext(ctx, `SELECT `+fileJSON+` FROM stored_files f WHERE f.kind = $1 AND f.file_id = $2`, kind, id).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNoFile
	}
	if err != nil {
		return nil, fmt.Errorf("reading a file: %w", err)
	}
	var f *File
	if err := decode(raw, &f); err != nil {
		return nil, err
	}
	return f, nil
}

// SourceKind is a source's kind, s being its row.
const SourceKind = `CASE COALESCE(s.config->>'input', '') WHEN 'form' THEN 'form' WHEN 'imap' THEN 'mailbox' WHEN 'postgres' THEN 'database' ELSE 'system' END`

// SourceTitle is what the form of a source is called, s being its row.
const SourceTitle = `COALESCE((SELECT e.form_title FROM script_endpoints e WHERE e.script_id::text = s.config->'form'->>'script_id' AND e.form_title <> '' ORDER BY e.created_at LIMIT 1),
	(SELECT COALESCE(NULLIF(f.display_name, ''), f.name) FROM scripts f WHERE f.id::text = s.config->'form'->>'script_id'), '')`

// The settings of a handler are its row without what it did and when it was
// saved: saving the same again is no change.
const handlersSQL = `WITH h AS (
	SELECT id, 'schedule' AS kind, script_id, '' AS target, environment, enabled, created_by, created_at, updated_by, changed_at AS updated_at,
	       md5((to_jsonb(t) - '{updated_by,updated_at,changed_at,next_run_at,last_fire_at,missed_fires}'::text[])::text) AS version
	  FROM script_schedules t WHERE id = ANY($1::uuid[])
	UNION ALL SELECT id, 'endpoint', script_id, name, '', enabled, created_by, created_at, updated_by, updated_at,
	       md5((to_jsonb(t) - '{updated_by,updated_at,form_title}'::text[])::text) FROM script_endpoints t WHERE id = ANY($1::uuid[])
	UNION ALL SELECT id, 'webhook', script_id, source, environment, enabled, created_by, created_at, updated_by, updated_at,
	       md5((to_jsonb(t) - '{updated_by,updated_at,not_run_count,not_run_event,not_run_received_at,not_run_reason}'::text[])::text) FROM script_webhook_handlers t WHERE id = ANY($1::uuid[])
	UNION ALL SELECT id, 'data', script_id, file_kind || ':' || file_id, environment, enabled, created_by, created_at, updated_by, updated_at,
	       md5((to_jsonb(t) - '{updated_by,updated_at,seen_version,last_version,last_run_id,last_run_at,not_run_count,not_run_version,not_run_at,not_run_reason}'::text[])::text)
	  FROM script_data_handlers t WHERE id = ANY($1::uuid[])
	UNION ALL SELECT id, 'project', script_id, COALESCE(project_id, ''), environment, enabled, created_by, created_at, updated_by, updated_at,
	       md5((to_jsonb(t) - '{updated_by,updated_at,set_by,set_roles,stopped,not_run_count,not_run_at,not_run_why,not_run_reason}'::text[])::text)
	  FROM script_project_handlers t WHERE id = ANY($1::uuid[])
	UNION ALL SELECT id, kind, script_id, '', '', enabled, created_by, created_at, updated_by, updated_at,
	       md5((to_jsonb(t) - '{updated_by,updated_at,ord}'::text[])::text) FROM call_handlers t WHERE id = ANY($1::uuid[])
)`

const factsSQL = handlersSQL + `
SELECT h.id, h.version, h.created_at, h.created_by, h.updated_by, h.updated_at,
       CASE WHEN h.kind IN ('schedule', 'webhook', 'data', 'project', 'watch') THEN json_build_object('total', COALESCE(r.total, 0), 'last', r.last)
       END,
       CASE WHEN h.kind = 'webhook' THEN (SELECT json_build_object('kind', ` + SourceKind + `, 'title', ` + SourceTitle + `, 'enabled', s.enabled,
              'waiting', COALESCE(r.waiting, 0), 'skipped', COALESCE(r.skipped, 0)) FROM webhook_sources s WHERE s.name = h.target)
       END,
       CASE WHEN h.kind = 'data' THEN (SELECT ` + fileJSON + ` FROM stored_files f
              WHERE f.kind = split_part(h.target, ':', 1) AND f.file_id = substr(h.target, strpos(h.target, ':') + 1))
       END
  FROM h LEFT JOIN LATERAL (
	SELECT COUNT(*) AS total, COUNT(*) FILTER (WHERE r.status = 'pending') AS waiting, COUNT(*) FILTER (WHERE r.status = 'skipped_backlog') AS skipped,
	       (array_agg(json_build_object('id', r.id, 'status', r.status, 'at', r.created_at) ORDER BY r.created_at DESC))[1] AS last
	  FROM script_runs r
	 WHERE r.script_id = h.script_id AND ` + StartedBy + `
  ) r ON h.kind IN ('schedule', 'webhook', 'data', 'project', 'watch')`

// StartedBy is that the handler h started the run r.
const StartedBy = `CASE h.kind WHEN 'schedule' THEN r.schedule_id = h.id WHEN 'data' THEN r.data_handlers @> ARRAY[h.id] WHEN 'watch' THEN r.call_handler_id = h.id
	WHEN 'project' THEN r.trigger_kind = 'project' AND EXISTS (SELECT 1 FROM script_project_runs p WHERE p.run_id = r.id AND p.handler_id = h.id)
	WHEN 'webhook' THEN r.trigger_kind = 'event' AND r.event_source = h.target AND r.environment = h.environment ELSE FALSE END`

const callsSQL = `SELECT h.id, COUNT(*), MAX(a.timestamp) FROM script_endpoints h
	  JOIN audit_logs a ON a.tool_name = 'endpoint:' || h.name AND a.event_kind = 'endpoint_request'
	   AND a.timestamp > $2::timestamptz AND a.created_date >= ($2::timestamptz AT TIME ZONE 'UTC')::date
	 WHERE h.id = ANY($1::uuid[]) GROUP BY h.id
	UNION ALL SELECT (e->>'id')::uuid, COUNT(*), MAX(a.timestamp) FROM audit_logs a, jsonb_array_elements(a.handlers) e
	 WHERE a.handlers IS NOT NULL AND a.timestamp > $3::timestamptz AND a.created_date >= ($3::timestamptz AT TIME ZONE 'UTC')::date AND e->>'id' = ANY($1::text[])
	   AND EXISTS (SELECT 1 FROM call_handlers c WHERE c.id = ANY($1::uuid[]))
	 GROUP BY 1`

// Read is the facts of the handlers named, by id. One that is gone is left out.
func (r Reader) Read(ctx context.Context, ids ...string) (map[string]*Facts, error) {
	out := map[string]*Facts{}
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := r.DB.QueryContext(ctx, factsSQL, pq.Array(ids))
	if err != nil {
		return nil, fmt.Errorf("reading what handlers did: %w", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var (
			id                 string
			f                  Facts
			changed            sql.NullTime
			runs, source, file []byte
		)
		if err := rows.Scan(&id, &f.Version, &f.CreatedAt, &f.CreatedBy, &f.changedBy, &changed, &runs, &source, &file); err != nil {
			return nil, fmt.Errorf("reading what a handler did: %w", err)
		}
		f.changedAt = changed.Time
		if err := errors.Join(decode(runs, &f.Runs), decode(source, &f.Source), decode(file, &f.File)); err != nil {
			return nil, fmt.Errorf("the handler %s: %w", id, err)
		}
		out[id] = &f
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("reading what handlers did: %w", err)
	}
	return out, r.calls(ctx, ids, out)
}

func decode[T any](raw []byte, into **T) error {
	if raw == nil {
		return nil
	}
	if err := json.Unmarshal(raw, into); err != nil {
		return fmt.Errorf("reading what a handler did: %w", err)
	}
	return nil
}

// calls adds the requests and calls of the handlers that start no run of their
// own.
func (r Reader) calls(ctx context.Context, ids []string, out map[string]*Facts) error {
	now := time.Now().UTC()
	for _, f := range out {
		if f.Runs == nil {
			f.Calls = &Calls{Days: callDays}
		}
	}
	err := nojit.Rows(ctx, r.DB, func(rows *sql.Rows) error {
		var (
			id   string
			n    int
			last time.Time
		)
		if err := rows.Scan(&id, &n, &last); err != nil {
			return fmt.Errorf("the calls of a handler: %w", err)
		}
		if f := out[id]; f != nil && f.Calls != nil {
			f.Calls.Total, f.Calls.Last = n, &last
		}
		return nil
	}, callsSQL, pq.Array(ids), now.AddDate(0, 0, -requestDays), now.AddDate(0, 0, -callDays))
	if err != nil {
		return fmt.Errorf("counting the calls of handlers: %w", err)
	}
	return nil
}

// Versions is what a change of each handler named is based on, by id.
func (r Reader) Versions(ctx context.Context, ids []string) (map[string]string, error) {
	rows, err := r.DB.QueryContext(ctx, handlersSQL+` SELECT id, version FROM h`, pq.Array(ids))
	if err != nil {
		return nil, fmt.Errorf("reading the versions of handlers: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := map[string]string{}
	for rows.Next() {
		var id, version string
		if err := rows.Scan(&id, &version); err != nil {
			return nil, fmt.Errorf("reading the version of a handler: %w", err)
		}
		out[id] = version
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("reading the versions of handlers: %w", err)
	}
	return out, nil
}

// Check refuses a change of the handler id that began from another version of
// it, naming who saved in between.
func (r Reader) Check(ctx context.Context, id string) error {
	if _, asked := basedon.Version(ctx); !asked {
		return nil
	}
	var (
		version, by string
		at          sql.NullTime
	)
	err := r.DB.QueryRowContext(ctx, handlersSQL+` SELECT version, updated_by, updated_at FROM h`, pq.Array([]string{id})).Scan(&version, &by, &at)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("reading a handler's version: %w", err)
	}
	return basedon.Check(ctx, version, by, at.Time)
}
