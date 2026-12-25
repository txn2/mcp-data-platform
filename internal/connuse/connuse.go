// Package connuse finds what uses a connection of any kind (#3462), for its
// page and for the question asked before it is deleted: automations and their
// endpoints, handlers, prompts, webhook sources, tables, enrichment rules
// and applications.
package connuse

import (
	"cmp"
	"context"
	"database/sql"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strings"

	"github.com/lib/pq"
	"golang.org/x/sync/errgroup"

	"github.com/txn2/mcp-data-platform/internal/namesort"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptflow"
)

// The kinds of thing that use a connection.
const (
	KindAutomation  = "automation"
	KindEndpoint    = "endpoint"
	KindHandler     = "handler"
	KindPrompt      = "prompt"
	KindWebhook     = "webhook_source"
	KindTable       = "table"
	KindEnrichment  = "enrichment_rule"
	KindApplication = "application"
)

// Use is one thing that uses the connection.
type Use struct {
	Kind string `json:"kind" example:"automation" enums:"automation,endpoint,handler,prompt,webhook_source,table,enrichment_rule,application"`
	ID   string `json:"id"`
	Name string `json:"name" example:"Weekly sales"`
	// Href is its page, empty for what has none of its own.
	Href string `json:"href,omitempty" example:"/portal/automations/8f1c"`
	// Operations are the operations of an API it calls, as far as its source
	// names them or a run of the last 90 days called them.
	Operations []string `json:"operations" example:"GET /orders"`
	// Reads and Writes say what an automation does on a database.
	Reads  bool `json:"reads,omitempty"`
	Writes bool `json:"writes,omitempty"`
}

// Answer is what uses a connection. Hidden is the number of those the caller
// may not open.
type Answer struct {
	Data   []Use `json:"data"`
	Total  int   `json:"total" example:"3"`
	Hidden int   `json:"hidden" example:"0"`
}

// Connection is the connection asked about. Default marks the one a call of its
// kind that names none uses.
type Connection struct {
	Kind, Name string
	Default    bool
}

// Finder reads what uses a connection.
type Finder struct{ DB *sql.DB }

// Of is what uses the connection. caller is the administrator who asks: another
// person's own prompt is only counted.
func (f Finder) Of(ctx context.Context, conn Connection, caller string) (Answer, error) {
	out := Answer{Data: []Use{}}
	if f.DB == nil {
		return out, nil
	}
	var scripts, prompts, named []Use
	g, gctx := errgroup.WithContext(ctx)
	g.Go(func() (err error) { scripts, err = f.scripts(gctx, conn); return err })
	g.Go(func() (err error) { prompts, out.Hidden, err = f.prompts(gctx, conn.Name, caller); return err })
	g.Go(func() (err error) { named, err = f.named(gctx, conn); return err })
	if err := g.Wait(); err != nil {
		return out, fmt.Errorf("finding what uses a connection: %w", err)
	}
	out.Data = append(out.Data, slices.Concat(scripts, named, prompts)...)
	slices.SortStableFunc(out.Data, func(a, b Use) int {
		return cmp.Or(cmp.Compare(rank(a.Kind), rank(b.Kind)), namesort.Compare(a.Name, b.Name))
	})
	out.Total = len(out.Data) + out.Hidden
	return out, nil
}

// rank orders the kinds: what runs by itself first, since that is what stops.
func rank(kind string) int {
	return slices.Index([]string{
		KindAutomation, KindEndpoint, KindHandler, KindWebhook, KindApplication,
		KindTable, KindEnrichment, KindPrompt,
	}, kind)
}

// scriptsSQL is every automation whose source holds the name, with its
// endpoints and the operations its runs called.
const scriptsSQL = `SELECT s.id::text, COALESCE(NULLIF(s.display_name, ''), s.name), s.source_code,
		ARRAY(SELECT e.name FROM script_endpoints e WHERE e.script_id = s.id ORDER BY e.name),
		ARRAY(SELECT c.operation FROM api_operation_callers c WHERE $2 AND c.connection = $1 AND c.script_id = s.id::text ORDER BY c.operation)
	FROM scripts s
	WHERE position($1 in s.source_code) > 0 OR ($3 AND position('platform.' in s.source_code) > 0)
	   OR ($2 AND EXISTS (SELECT 1 FROM api_operation_callers c WHERE c.connection = $1 AND c.script_id = s.id::text))`

func (f Finder) scripts(ctx context.Context, conn Connection) ([]Use, error) {
	rows, err := f.DB.QueryContext(ctx, scriptsSQL, conn.Name, conn.Kind == "api", conn.Default && conn.Kind == "trino")
	if err != nil {
		return nil, fmt.Errorf("reading automations: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []Use
	for rows.Next() {
		var id, title, source string
		var endpoints, called []string
		if err := rows.Scan(&id, &title, &source, pq.Array(&endpoints), pq.Array(&called)); err != nil {
			return nil, fmt.Errorf("reading automations: %w", err)
		}
		use, uses := inSource(conn, source, called)
		if !uses {
			continue
		}
		use.Kind, use.ID, use.Name, use.Href = KindAutomation, id, title, page("automations", id)
		out = append(out, use)
		for _, e := range endpoints {
			out = append(out, Use{
				Kind: KindEndpoint, ID: e, Name: e, Href: use.Href, Operations: use.Operations, Reads: use.Reads, Writes: use.Writes,
			})
		}
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("reading automations: %w", err)
	}
	return out, nil
}

// inSource is what a source does with the connection, and whether it names it
// at all. A step that computes its connection is not known before it runs.
func inSource(conn Connection, source string, called []string) (Use, bool) {
	use, uses := Use{Operations: append([]string{}, called...)}, len(called) > 0
	switch conn.Kind {
	case "api":
		for _, c := range scriptflow.APICalls(source) {
			if c.Connection == conn.Name {
				uses = true
				use.Operations = append(use.Operations, cmp.Or(c.OperationID, strings.TrimSpace(c.Method+" "+c.Path)))
			}
		}
	case "trino", "appdb":
		uses = readsAndWrites(conn, source, &use) || uses
	}
	slices.Sort(use.Operations)
	use.Operations = slices.Compact(use.Operations)
	return use, uses || argument(conn.Name).MatchString(source)
}

// readsAndWrites notes whether the statements of a source read and write the
// connection, and reports whether any is made on it.
func readsAndWrites(conn Connection, source string, use *Use) (uses bool) {
	for _, d := range scriptflow.DataRefs(source) {
		if d.Connection == conn.Name || (d.Connection == "" && !d.Computed && conn.Default) {
			uses = true
			use.Reads = use.Reads || len(d.Reads) > 0 || !d.Write
			use.Writes = use.Writes || d.Write || len(d.Writes) > 0
		}
	}
	return uses
}

// argument matches the name given to a call as its connection.
func argument(name string) *regexp.Regexp {
	return regexp.MustCompile(`connection["']?\s*[=:]\s*["']` + regexp.QuoteMeta(name) + `["']`)
}

// prompts are those whose text names the connection as one: quoted, or beside
// the word connection. A connection may be named by an everyday word.
func (f Finder) prompts(ctx context.Context, name, caller string) (out []Use, hidden int, err error) {
	rows, err := f.DB.QueryContext(ctx, `SELECT id::text, COALESCE(NULLIF(display_name, ''), name), content,
			scope = 'personal' AND lower(COALESCE(owner_email, '')) <> lower($2)
		FROM prompts WHERE position($1 in content) > 0`, name, caller)
	if err != nil {
		return nil, 0, fmt.Errorf("reading prompts: %w", err)
	}
	defer func() { _ = rows.Close() }()
	names := inText(name)
	for rows.Next() {
		var use Use
		var content string
		var others bool
		if err := rows.Scan(&use.ID, &use.Name, &content, &others); err != nil {
			return nil, 0, fmt.Errorf("reading prompts: %w", err)
		}
		switch {
		case !names.MatchString(content):
		case others:
			hidden++
		default:
			use.Kind, use.Href, use.Operations = KindPrompt, page("prompts", use.ID), []string{}
			out = append(out, use)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, 0, fmt.Errorf("reading prompts: %w", err)
	}
	return out, hidden, nil
}

func inText(name string) *regexp.Regexp {
	n := regexp.QuoteMeta(name)
	return regexp.MustCompile("(?i)[`\"'“]" + n + "[`\"'”]" +
		`|\bconnections?\b[^\n\w]{1,4}` + n + `\b|\b` + n + `\s+connection\b`)
}

// namedSQL is everything that names the connection in a column of its own. $1
// is its name and $2 its kind.
const namedSQL = `SELECT 'handler', h.id::text, COALESCE(NULLIF(s.display_name, ''), s.name), s.id::text, h.operations
	  FROM call_handlers h JOIN scripts s ON s.id = h.script_id WHERE h.connection = $1
	UNION ALL SELECT 'webhook_source', name, name, '', '{}'::text[] FROM webhook_sources
	 WHERE ($2 = 'trino' AND connection_name = $1) OR ($2 = 'appdb' AND config->'postgres'->>'connection' = $1)
	UNION ALL SELECT 'table', id, concat_ws('.', catalog_name, schema_name, table_name), source_kind || '/' || source_id, '{}'::text[]
	  FROM table_registrations WHERE $2 = 'trino' AND connection_name = $1
	UNION ALL SELECT 'enrichment_rule', id::text, COALESCE(NULLIF(name, ''), NULLIF(description, ''), tool_name), '', '{}'::text[]
	  FROM gateway_enrichment_rules
	 WHERE ($2 = 'mcp' AND connection_name = $1) OR ($2 = 'trino' AND enrich_action->'parameters'->>'connection' = $1)
	UNION ALL SELECT 'application', id, name, '', '{}'::text[] FROM applications
	 WHERE ($2 = 'appdb' AND connection = $1) OR $1 = ANY(secret_connections)`

func (f Finder) named(ctx context.Context, conn Connection) ([]Use, error) {
	rows, err := f.DB.QueryContext(ctx, namedSQL, conn.Name, conn.Kind)
	if err != nil {
		return nil, fmt.Errorf("reading what names the connection: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []Use
	for rows.Next() {
		var use Use
		var of string
		use.Operations = []string{}
		if err := rows.Scan(&use.Kind, &use.ID, &use.Name, &of, pq.Array(&use.Operations)); err != nil {
			return nil, fmt.Errorf("reading what names the connection: %w", err)
		}
		use.Href = href(use, of)
		out = append(out, use)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("reading what names the connection: %w", err)
	}
	return out, nil
}

// href is the page of a thing; of is what it belongs to.
func href(use Use, of string) string {
	switch use.Kind {
	case KindHandler:
		return page("automations", of)
	case KindWebhook:
		return page("admin", "webhooks", use.ID)
	case KindApplication:
		return page("applications", use.Name)
	case KindTable:
		switch kind, id, _ := strings.Cut(of, "/"); kind {
		case "asset":
			return page("assets", id)
		case "resource":
			return page("resources", id)
		}
	}
	return ""
}

func page(parts ...string) string {
	var b strings.Builder
	_, _ = b.WriteString("/portal")
	for _, p := range parts {
		_, _ = b.WriteString("/" + url.PathEscape(p))
	}
	return b.String()
}
