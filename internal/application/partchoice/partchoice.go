// Package partchoice lists what can be added to an application (#3373): the
// automations, webhook sources and sites the caller may add.
package partchoice

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	sq "github.com/Masterminds/squirrel"

	"github.com/txn2/mcp-data-platform/internal/application"
	"github.com/txn2/mcp-data-platform/internal/listquery"
)

// Candidate is something the caller may add to an application.
type Candidate struct {
	Kind        string    `json:"kind" enums:"script,source,site" example:"script"`
	ID          string    `json:"id" example:"5b0c..."`
	Name        string    `json:"name" example:"Send the order to the supplier"`
	Description string    `json:"description,omitempty"`
	OwnerEmail  string    `json:"owner_email,omitempty" example:"jane@example.com"`
	UpdatedAt   time.Time `json:"updated_at"`
	// Application is the application it belongs to, which keeps it from being
	// added here.
	Application string `json:"application,omitempty" example:"billing"`
	// MissingEnvironment is a site environment that calls an environment this
	// application does not have.
	MissingEnvironment string `json:"missing_environment,omitempty" example:"test"`
}

// candidatesFrom is every automation, webhook source and site environment,
// with the application holding it.
const candidatesFrom = `(
	SELECT 'script' AS kind, s.id::text AS id, COALESCE(NULLIF(s.display_name, ''), s.name) AS name, s.name AS slug,
	       s.description, s.owner_email, s.updated_at, '' AS environment FROM scripts s
	UNION ALL
	SELECT 'source', w.name, w.name, w.name, '', '', w.updated_at, '' FROM webhook_sources w
	UNION ALL
	SELECT 'site', st.name || '/' || e.name, st.name || '/' || e.name, st.name, st.description, st.owner_email,
	       GREATEST(st.updated_at, e.updated_at), e.name
	  FROM sites st JOIN site_environments e ON e.site_id = st.id) c
	LEFT JOIN application_parts p ON p.kind = c.kind AND p.part_id = c.id
	LEFT JOIN applications a ON a.id = p.application_id`

// candidateList is what actor may add to an application, by the rules its Add
// applies: the automations and sites they own, and for an administrator all of
// them and the webhook sources.
func candidateList(app *application.Application, actor application.Actor) listquery.SQL {
	reach := sq.And{sq.Or{sq.Eq{"a.id": nil}, sq.NotEq{"a.id": app.ID}}}
	if !actor.Admin {
		reach = append(reach, sq.Expr("c.kind <> 'source' AND lower(c.owner_email) = ?", strings.ToLower(actor.Email)))
	}
	return listquery.SQL{
		From: candidatesFrom, Reach: reach,
		Search: func(text string) sq.Sqlizer {
			return listquery.Contains(text, "c.name", "c.slug", "c.description", "c.owner_email")
		},
		Best: func(text string) sq.Sqlizer {
			return sq.Expr("CASE WHEN lower(c.name) LIKE lower(?) || '%' THEN 0 ELSE 1 END", text)
		},
		Filters: map[string]listquery.Filter{
			"kind": {Column: "c.kind"},
			"free": {Column: "CASE WHEN a.id IS NULL THEN 'yes' ELSE 'no' END"},
		},
		Sorts:   map[string]string{"name": "lower(c.name)", "updated": "c.updated_at"},
		Default: "lower(c.name)", Tie: "c.kind, c.id",
	}
}

const errListing = "listing candidates: %w"

// CandidateFields are the filters and orders of the candidates.
func CandidateFields() listquery.Fields {
	return candidateList(&application.Application{}, application.Actor{}).Fields()
}

// Candidates is one page of what actor may add to app.
func Candidates(ctx context.Context, db *sql.DB, app *application.Application, actor application.Actor, req listquery.Request) ([]Candidate, listquery.Counts, error) {
	list := candidateList(app, actor)
	q, err := list.Rows(req, "c.kind", "c.id", "c.name", "c.description", "c.owner_email", "c.updated_at", "COALESCE(a.name, '')", "c.environment")
	if err != nil {
		return nil, listquery.Counts{}, fmt.Errorf(errListing, err)
	}
	rows, err := q.RunWith(db).QueryContext(ctx)
	if err != nil {
		return nil, listquery.Counts{}, fmt.Errorf(errListing, err)
	}
	defer func() { _ = rows.Close() }()
	out := []Candidate{}
	for rows.Next() {
		var c Candidate
		var env string
		if err := rows.Scan(&c.Kind, &c.ID, &c.Name, &c.Description, &c.OwnerEmail, &c.UpdatedAt, &c.Application, &env); err != nil {
			return nil, listquery.Counts{}, fmt.Errorf("reading a candidate: %w", err)
		}
		if c.Kind == application.KindSite && application.SiteCalls(app, c.ID) != nil {
			c.MissingEnvironment = env
		}
		out = append(out, c)
	}
	if err := rows.Err(); err != nil {
		return nil, listquery.Counts{}, fmt.Errorf(errListing, err)
	}
	counts, err := list.Count(ctx, db, req)
	if err != nil {
		return nil, listquery.Counts{}, fmt.Errorf(errListing, err)
	}
	return out, counts, nil
}
