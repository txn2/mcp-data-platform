// Package promptlist is the lists of prompts a person and an administrator see
// (#3426, #3427, #3451): one row a prompt with whom it is for, its use, its
// collection and its projects, and a search, filters and numbers over them.
package promptlist

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/lib/pq"

	"github.com/txn2/mcp-data-platform/internal/ftsquery"
	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/linkfilter"
	"github.com/txn2/mcp-data-platform/pkg/audit"
	"github.com/txn2/mcp-data-platform/pkg/prompt"
)

// Viewer is who asks for a list.
type Viewer struct {
	UserID, Email string
	// Persona is the caller's personas as resolved, joined when there are several.
	Persona string
	// Everything is an administrator, whose reach is every prompt.
	Everything bool
	// PersonaName is what people call a persona, by its name.
	PersonaName func(name string) string
	// OpensAutomations is whether they have that section of the portal.
	OpensAutomations bool
}

// What a request asks an administrator for.
const (
	// AskEveryone offers a prompt of one person to everyone.
	AskEveryone = "everyone"
	// AskPersonas offers it to the people of some personas.
	AskPersonas = "personas"
	// AskText is a new text of a prompt of the library.
	AskText = "text"
)

// Request is a decision that waits for an administrator.
type Request struct {
	Kind     string    `json:"kind" enums:"everyone,personas,text" example:"personas"`
	Personas []string  `json:"personas,omitempty" example:"store-managers"`
	Message  string    `json:"message,omitempty" example:"All store managers ask me for this list."`
	AskedBy  string    `json:"asked_by" example:"jordan@example.com"`
	AskedAt  time.Time `json:"asked_at"`
	// Version is the version that waits, for a new text.
	Version int `json:"version,omitempty" example:"5"`
	// NameTaken is a prompt of the library with the same name, which has to be
	// changed before the prompt can be approved.
	NameTaken bool `json:"name_taken,omitempty"`
}

// Row is a prompt in a list, without its text.
type Row struct {
	ID          string   `json:"id" example:"0b7c4f3e-6f57-4f0e-9f4e-2f1f3c9d7a11"`
	Name        string   `json:"name" example:"weekly-sales-summary"`
	DisplayName string   `json:"display_name" example:"Weekly sales summary"`
	Description string   `json:"description" example:"Sums up the sales of last week."`
	Scope       string   `json:"scope" enums:"personal,persona,global" example:"personal"`
	Personas    []string `json:"personas"`
	// PersonaTitles is what people call each persona of this row: those it is
	// for, those it is shared with, and those a request names.
	PersonaTitles map[string]string `json:"persona_titles" example:"store-managers:Store managers"`
	Owner         string            `json:"owner" example:"priya@example.com"`
	Status        string            `json:"status" enums:"draft,approved,deprecated,superseded" example:"approved"`
	Enabled       bool              `json:"enabled"`
	// System is a prompt of the setup of the portal: nobody changes it here.
	System    bool              `json:"system"`
	Mine      bool              `json:"mine"`
	Library   bool              `json:"library"`
	MayChange bool              `json:"may_change"`
	Category  string            `json:"category" example:"reporting"`
	Tags      []string          `json:"tags"`
	Arguments []prompt.Argument `json:"arguments"`

	CollectionID string `json:"collection_id" example:"3f0c9e52-7a55-4f1c-b5a0-0d1a3f1f7e21"`
	Collection   string `json:"collection" example:"Weekly reporting"`

	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
	// BaseVersion goes back in If-Match with a change of this prompt.
	BaseVersion string `json:"base_version" example:"2026-12-01T09:30:00.123456Z"`

	// Runs and LastRunAt are absent where runs are not recorded.
	Runs      *int64     `json:"runs,omitempty" example:"42"`
	LastRunAt *time.Time `json:"last_run_at,omitempty"`

	// SharedBy is who shared it with the caller.
	SharedBy   string     `json:"shared_by,omitempty" example:"jordan@example.com"`
	SharedAt   *time.Time `json:"shared_at,omitempty"`
	Permission string     `json:"permission,omitempty" example:"viewer"`
	// SharedWith and SharedWithPersonas are who else can use it, to its owner
	// and an administrator only.
	SharedWith         []string `json:"shared_with,omitempty" example:"sam@example.com"`
	SharedWithPersonas []string `json:"shared_with_personas,omitempty" example:"analyst"`

	// Request is what waits for an administrator, to its owner and an
	// administrator only.
	Request *Request `json:"request,omitempty"`
	// ReplacedBy names the prompt that took its place.
	ReplacedBy string `json:"replaced_by,omitempty" example:"returns-by-reason"`
	// OwnerLeft is an owner who can no longer sign in, in the administrator's
	// list only.
	OwnerLeft bool `json:"owner_left,omitempty"`

	Projects   []project.Ref             `json:"projects"`
	Attributes []linkfilter.RowAttribute `json:"attributes"`

	ownerName string
	found     bool
	rank      float64
}

// Store reads the rows.
type Store struct {
	DB *sql.DB
	// Runs is whether runs are recorded at all.
	Runs bool
}

// library is the condition that the caller has a prompt from the library: one
// that is on, approved, and for everyone or a persona of theirs.
const library = `(p.enabled AND p.status = 'approved' AND (p.scope = 'global'
	OR (p.scope = 'persona' AND p.personas && string_to_array($3, '+'))))`

// mine is the condition that the caller owns it, wherever it is offered.
const mine = `(p.source <> 'system' AND $1 <> '' AND lower(p.owner_email) = $1)`

// rowsQuery reads every row the caller may see. The event kind is written out so
// that the reading of the runs uses its partial index.
// #nosec G202 -- the parts put together are constants of this program.
var rowsQuery = `
WITH ran AS (
	SELECT parameters->>'prompt_id' AS id, count(*) AS runs, max(timestamp) AS last
	  FROM audit_logs
	 WHERE $5 AND event_kind = '` + string(audit.EventTypePromptServe) + `'
	   AND ($7::text[] IS NULL OR parameters->>'prompt_id' = ANY($7))
	 GROUP BY 1
), given AS (
	SELECT ps.prompt_id, ps.created_by, ps.created_at, ps.permission,
	       lower(COALESCE(ps.shared_with_email, '')) AS email, COALESCE(ps.shared_with_persona, '') AS persona,
	       (($2 <> '' AND ps.shared_with_user_id = $2) OR ($1 <> '' AND lower(ps.shared_with_email) = $1)
	        OR ps.shared_with_persona = ANY(string_to_array($3, '+'))) AS to_me
	  FROM portal_shares ps
	 WHERE ps.prompt_id IS NOT NULL AND NOT ps.revoked AND (ps.expires_at IS NULL OR ps.expires_at > NOW())
), to_me AS (
	SELECT DISTINCT ON (prompt_id) prompt_id, created_by, created_at, permission
	  FROM given WHERE to_me ORDER BY prompt_id, created_at DESC
), holders AS (
	SELECT prompt_id, array_agg(DISTINCT email) FILTER (WHERE email <> '') AS people,
	       array_agg(DISTINCT persona) FILTER (WHERE persona <> '') AS personas
	  FROM given GROUP BY prompt_id
), waits AS (
	SELECT DISTINCT ON (prompt_id) prompt_id, version, author, created_at, note
	  FROM prompt_versions WHERE status = 'draft' ORDER BY prompt_id, version DESC
)
SELECT p.id, p.name, p.display_name, p.description, p.scope, p.personas, p.owner_email, p.status, p.enabled,
       p.source = 'system', ` + mine + `, ` + library + `, p.category, p.tags, p.arguments,
       COALESCE(p.collection_id::text, ''), COALESCE(c.name, ''), p.created_at, p.updated_at,
       COALESCE(ran.runs, 0), ran.last,
       COALESCE(to_me.created_by, ''), to_me.created_at, COALESCE(to_me.permission, ''),
       holders.people, holders.personas,
       p.review_requested, p.requested_scope, p.requested_personas, p.request_message, p.requested_by, p.requested_at,
       p.review_requested AND EXISTS (SELECT 1 FROM prompts o
          WHERE o.id <> p.id AND o.scope <> 'personal' AND o.name = p.name),
       COALESCE(waits.version, 0), COALESCE(waits.author, ''), waits.created_at, COALESCE(waits.note, ''),
       COALESCE(next.name, p.superseded_by),
       COALESCE(owner.no_access, FALSE), trim(concat_ws(' ', owner.first_name, owner.last_name)),
       $6 <> '' AND p.search_fts @@ ` + ftsquery.AllWords("$6") + `,
       CASE WHEN $6 = '' THEN 0 ELSE ts_rank_cd(p.search_fts, ` + ftsquery.AnyWord("$6") + `, 33) END
  FROM prompts p
  LEFT JOIN prompt_collections c ON c.id = p.collection_id
  LEFT JOIN ran ON ran.id = p.id::text
  LEFT JOIN to_me ON to_me.prompt_id = p.id
  LEFT JOIN holders ON holders.prompt_id = p.id
  LEFT JOIN waits ON waits.prompt_id = p.id
  LEFT JOIN prompts next ON next.id = p.superseded_by_id
  LEFT JOIN user_aliases alias ON alias.alias = lower(p.owner_email)
  LEFT JOIN users owner ON owner.email = COALESCE(alias.email, lower(p.owner_email))
 WHERE ($7 IS NULL AND ($4 OR (p.enabled AND (` + mine + ` OR to_me.prompt_id IS NOT NULL)) OR ` + library + `))
    OR (p.id::text = ANY($7) AND ($4 OR ` + mine + ` OR (p.enabled AND (to_me.prompt_id IS NOT NULL OR ` + leftLibrary + `))))
 ORDER BY p.id`

// leftLibrary is a prompt the library has or had: the page of one that was
// replaced sends whoever still has its address to the new one (#3428).
const leftLibrary = `(p.status <> 'draft' AND (p.scope = 'global'
	OR (p.scope = 'persona' AND p.personas && string_to_array($3, '+'))))`

// Rows is every prompt v may see. words marks the rows whose text, which a row
// does not hold, has all of them.
func (s *Store) Rows(ctx context.Context, v Viewer, words string) ([]Row, error) {
	return s.read(ctx, v, words, nil)
}

// Some is the prompts among ids whose page v can open.
func (s *Store) Some(ctx context.Context, v Viewer, ids []string) ([]Row, error) {
	if len(ids) == 0 {
		return []Row{}, nil
	}
	return s.read(ctx, v, "", ids)
}

// Row is one prompt as v may see it on its page, nil when there is none.
func (s *Store) Row(ctx context.Context, v Viewer, id string) (*Row, error) {
	rows, err := s.read(ctx, v, "", []string{strings.ToLower(id)})
	if err != nil || id == "" || len(rows) == 0 {
		return nil, err
	}
	return &rows[0], withProjects(ctx, rows[:1])
}

// read reads every prompt v may see, or with ids those among them whose page v
// can open.
func (s *Store) read(ctx context.Context, v Viewer, words string, ids []string) ([]Row, error) {
	rows, err := s.DB.QueryContext(ctx, rowsQuery, strings.ToLower(v.Email), v.UserID, v.Persona, v.Everything, s.Runs, words, pq.Array(ids))
	if err != nil {
		return nil, fmt.Errorf("listing prompts: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := []Row{}
	for rows.Next() {
		r, err := s.scan(rows, v)
		if err != nil {
			return nil, fmt.Errorf("listing prompts: %w", err)
		}
		out = append(out, *r)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("listing prompts: %w", err)
	}
	return out, nil
}

// asked is the columns a Request is made of.
type asked struct {
	open, taken           bool
	scope, message, by    string
	personas              []string
	at, draftAt           *time.Time
	draft                 int
	draftBy, draftMessage string
}

func (s *Store) scan(rows *sql.Rows, v Viewer) (*Row, error) {
	var r Row
	var ask asked
	var arguments []byte
	var runs int64
	if err := rows.Scan(&r.ID, &r.Name, &r.DisplayName, &r.Description, &r.Scope, pq.Array(&r.Personas), &r.Owner, &r.Status, &r.Enabled,
		&r.System, &r.Mine, &r.Library, &r.Category, pq.Array(&r.Tags), &arguments,
		&r.CollectionID, &r.Collection, &r.CreatedAt, &r.UpdatedAt,
		&runs, &r.LastRunAt,
		&r.SharedBy, &r.SharedAt, &r.Permission,
		pq.Array(&r.SharedWith), pq.Array(&r.SharedWithPersonas),
		&ask.open, &ask.scope, pq.Array(&ask.personas), &ask.message, &ask.by, &ask.at, &ask.taken,
		&ask.draft, &ask.draftBy, &ask.draftAt, &ask.draftMessage,
		&r.ReplacedBy, &r.OwnerLeft, &r.ownerName, &r.found, &r.rank); err != nil {
		return nil, fmt.Errorf("reading a prompt: %w", err)
	}
	if err := json.Unmarshal(arguments, &r.Arguments); err != nil {
		return nil, fmt.Errorf("reading the values of prompt %s: %w", r.ID, err)
	}
	if s.Runs {
		r.Runs = &runs
	}
	r.BaseVersion = r.UpdatedAt.UTC().Format(time.RFC3339Nano)
	r.finish(v, ask)
	return &r, nil
}

// finish leaves out what the caller is not told and says what they may do.
func (r *Row) finish(v Viewer, ask asked) {
	keeper := r.Mine || v.Everything
	if keeper {
		r.Request = ask.request()
	} else {
		r.SharedWith, r.SharedWithPersonas = nil, nil
	}
	if !v.Everything {
		r.OwnerLeft = false
	}
	if r.Mine {
		r.SharedBy, r.SharedAt, r.Permission = "", nil, ""
	}
	r.MayChange = !r.System && (v.Everything || r.Mine && r.Scope == prompt.ScopePersonal)
	r.Personas, r.Tags = orEmpty(r.Personas), orEmpty(r.Tags)
	r.Projects, r.Attributes = []project.Ref{}, []linkfilter.RowAttribute{}
	if r.Arguments == nil {
		r.Arguments = []prompt.Argument{}
	}
	r.PersonaTitles = r.titles(v.PersonaName)
}

// titles names the personas the caller is told of. One that was deleted has
// only its name.
func (r *Row) titles(of func(name string) string) map[string]string {
	out := map[string]string{}
	named := slices.Concat(r.Personas, r.SharedWithPersonas)
	if r.Request != nil {
		named = append(named, r.Request.Personas...)
	}
	for _, name := range named {
		out[name] = name
		if of != nil {
			out[name] = cmp.Or(of(name), name)
		}
	}
	return out
}

func (a asked) request() *Request {
	if a.open {
		out := &Request{Kind: AskEveryone, Message: a.message, AskedBy: a.by, NameTaken: a.taken}
		if a.at != nil {
			out.AskedAt = *a.at
		}
		if a.scope == prompt.ScopePersona {
			out.Kind, out.Personas = AskPersonas, a.personas
		}
		return out
	}
	if a.draft > 0 && a.draftAt != nil {
		return &Request{Kind: AskText, Message: a.draftMessage, AskedBy: a.draftBy, AskedAt: *a.draftAt, Version: a.draft}
	}
	return nil
}

func orEmpty(in []string) []string {
	if in == nil {
		return []string{}
	}
	return in
}
