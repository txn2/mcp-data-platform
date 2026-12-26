package whocan

import (
	"context"
	"fmt"
	"net/http"

	"github.com/txn2/mcp-data-platform/pkg/resource"
)

// WriteFile answers who can open the file f, as far as c may know.
func (rd Reader) WriteFile(w http.ResponseWriter, r *http.Request, c resource.Claims, f *resource.Resource) {
	named := resource.CanModifyResource(c, f)
	Write(w, r, named, named || resource.CanEditResource(c, f), func(ctx context.Context) (*Answer, error) {
		grants, err := rd.library(ctx, f)
		if err != nil {
			return nil, err
		}
		return rd.File(ctx, f.ID, c.Email, grants, named)
	})
}

// library is whom the library of a file lets in.
func (rd Reader) library(ctx context.Context, f *resource.Resource) ([]Grant, error) {
	switch f.Scope {
	case resource.ScopeGlobal:
		return []Grant{{Everyone: true, Why: "Everyone in the organization"}}, nil
	case resource.ScopePersona:
		return []Grant{{Persona: f.ScopeID, Why: "Persona " + f.ScopeID}}, nil
	case resource.ScopeUser:
		var owner string
		if err := rd.DB.QueryRowContext(ctx, `SELECT COALESCE((SELECT i.address FROM identity_subjects i
			WHERE i.subject = $1 AND i.from_person ORDER BY i.seen_at DESC LIMIT 1), $1)`, f.ScopeID).Scan(&owner); err != nil {
			return nil, fmt.Errorf("reading whose library a file is in: %w", err)
		}
		return []Grant{{Email: owner, Owner: true, Why: "Owner"}}, nil
	}
	rows, err := rd.DB.QueryContext(ctx, `SELECT COALESCE(email, ''), COALESCE(persona, '') FROM project_members WHERE project_id = $1`, f.ScopeID)
	if err != nil {
		return nil, fmt.Errorf("reading the team of a project: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []Grant
	for rows.Next() {
		g := Grant{Why: "Project team"}
		if err := rows.Scan(&g.Email, &g.Persona); err != nil {
			return nil, fmt.Errorf("reading the team of a project: %w", err)
		}
		out = append(out, g)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("reading the team of a project: %w", err)
	}
	return out, nil
}
