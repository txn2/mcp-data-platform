package itemlist

import (
	"context"
	"fmt"
	"strings"

	"github.com/lib/pq"

	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/pkg/resource"
)

// Folders is folders of Resources to add to a project, at most fifty of them.
type Folders struct {
	Items []Row `json:"items"`
	// Total is how many folders match.
	Total int `json:"total" example:"4"`
}

const foldersShown = 50

// folderQuery is the folders of the libraries $2 with ids $3, or of every
// library when $1, whose path holds each word: the ones that hold a file and
// the ones stored empty, with every folder above them.
const folderQuery = `
	SELECT f.id, COUNT(*) OVER () FROM (
		SELECT DISTINCT held.library || array_to_string(held.parts[1:i], '/') AS id, array_to_string(held.parts[1:i], '/') AS path
		  FROM (SELECT DISTINCT CASE WHEN scope = 'global' THEN 'global/' ELSE scope || '/' || COALESCE(scope_id, '') || '/' END AS library, string_to_array(path, '/') AS parts
		          FROM (SELECT scope, scope_id, path FROM resources WHERE deleted_at IS NULL AND path <> ''
		                UNION SELECT scope, scope_id, path FROM resource_folders) filed
		         WHERE $1 OR (scope, COALESCE(scope_id, '')) IN (SELECT * FROM unnest($2::text[], $3::text[]))) held
		 CROSS JOIN generate_subscripts(held.parts, 1) i) f
	 WHERE NOT EXISTS (SELECT 1 FROM unnest($4::text[]) word WHERE position(lower(word) IN lower(f.path)) = 0)
	 ORDER BY length(f.path), f.path, f.id LIMIT $5`

// Folders is the folders actor opens whose path holds every word of query.
func (s *Service) Folders(ctx context.Context, actor project.Actor, query string) (*Folders, error) {
	out := &Folders{Items: []Row{}}
	if actor.External && !actor.Admin {
		return out, nil
	}
	found, total, err := s.foldersFound(ctx, actor, query)
	if err != nil {
		return nil, err
	}
	out.Total = total
	items, err := s.open(ctx, actor, found)
	if err != nil {
		return nil, err
	}
	for _, h := range found {
		if it, ok := items[h]; ok {
			out.Items = append(out.Items, Row{Item: it})
		}
	}
	out.Total -= len(found) - len(out.Items)
	return out, Facts(ctx, s.DB, []string{}, out.Items)
}

// foldersFound is the first folders found and how many there are.
func (s *Service) foldersFound(ctx context.Context, actor project.Actor, query string) (found []Here, total int, err error) {
	claims := resource.Claims{Email: actor.Email, Sub: actor.Subject, Personas: actor.Personas, Roles: actor.Roles, IsAdmin: actor.Admin}
	libraries, every := resource.ListScopes(claims, "", "")
	scopes, ids := make([]string, len(libraries)), make([]string, len(libraries))
	for i, l := range libraries {
		scopes[i], ids[i] = string(l.Scope), l.ScopeID
	}
	rows, err := s.DB.QueryContext(ctx, folderQuery, every, pq.Array(scopes), pq.Array(ids), pq.Array(strings.Fields(query)), foldersShown)
	if err != nil {
		return nil, 0, fmt.Errorf("searching folders: %w", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		h := Here{Kind: project.KindResourceFolder}
		if err := rows.Scan(&h.ID, &total); err != nil {
			return nil, 0, fmt.Errorf("reading a folder: %w", err)
		}
		found = append(found, h)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, fmt.Errorf("searching folders: %w", err)
	}
	return found, total, nil
}
