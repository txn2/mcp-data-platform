// Package servedat says where a Resources file answers on the sites whose
// mounted folder holds it (#3568), for the file's details: one address for each
// environment the reader can open, and whether other sites serve it too.
package servedat

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"strings"

	"github.com/lib/pq"

	"github.com/txn2/mcp-data-platform/internal/personaname"
	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/site/siterender"
	"github.com/txn2/mcp-data-platform/internal/site/sitesvc"
	"github.com/txn2/mcp-data-platform/pkg/resource"
)

// maxSites bounds the sites one file's details are read from.
const maxSites = 50

// Place is one address a file answers at.
type Place struct {
	Site        string `json:"site" example:"harbor"`
	Environment string `json:"environment" example:"prod"`
	Address     string `json:"address" example:"https://harbor.pages.example.com/media/team-photos/lobby-front.png"`
}

// Places is every address of a file the reader can open.
type Places struct {
	Addresses []Place `json:"addresses"`
	// Others is true when a site or an environment the reader cannot open
	// serves the file too. It is never named.
	Others bool `json:"others" example:"false"`
}

// Sites is what the site service answers here.
type Sites interface {
	Find(ctx context.Context, ref string) (*site.Site, error)
	OpenableEnvironments(ctx context.Context, actor sitesvc.Actor, st *site.Site) ([]site.Environment, error)
	Address(ctx context.Context, st *site.Site, environment string) string
}

// Finder finds where files answer.
type Finder struct {
	DB    *sql.DB
	Sites Sites
}

// ActorOf is a reader of Resources as the site service asks who they are.
func ActorOf(c *resource.Claims) sitesvc.Actor {
	return sitesvc.Actor{
		Email: c.Email, Persona: strings.Join(c.Personas, personaname.Separator), Admin: c.IsAdmin, EmailUnverified: c.EmailUnverified,
	}
}

// Of is where res answers for the reader. The caller has decided that they may
// read res.
func (f *Finder) Of(ctx context.Context, claims *resource.Claims, res *resource.Resource) (*Places, error) {
	out := &Places{Addresses: []Place{}}
	ids, err := f.mounting(ctx, res)
	if err != nil {
		return nil, err
	}
	if len(ids) > maxSites {
		ids, out.Others = ids[:maxSites], true
	}
	for _, id := range ids {
		if err := f.add(ctx, out, id, claims, res); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// add adds the addresses of res on one site.
func (f *Finder) add(ctx context.Context, out *Places, id string, claims *resource.Claims, res *resource.Resource) error {
	st, err := f.Sites.Find(ctx, id)
	if errors.Is(err, site.ErrNotFound) {
		return nil // deleted since
	}
	if err != nil {
		return fmt.Errorf("reading a site that serves the file: %w", err)
	}
	opens, err := f.Sites.OpenableEnvironments(ctx, ActorOf(claims), st)
	if err != nil {
		return fmt.Errorf("reading who opens site %s: %w", st.Name, err)
	}
	named := map[string]bool{}
	for i := range opens {
		named[opens[i].Name] = true
	}
	for i := range st.Environments {
		env := st.Environments[i].Name
		paths := pathsOn(st, env, res)
		if st.Environments[i].Release == 0 || len(paths) == 0 {
			continue
		}
		if !named[env] {
			out.Others = true
			continue
		}
		f.name(ctx, out, st, env, paths)
	}
	return nil
}

// name adds the address of each path on env, none for an environment that has
// no address of its own.
func (f *Finder) name(ctx context.Context, out *Places, st *site.Site, env string, paths []string) {
	origin := f.Sites.Address(ctx, st, env)
	if origin == "" {
		return
	}
	for _, p := range paths {
		out.Addresses = append(out.Addresses, Place{Site: st.Name, Environment: env, Address: origin + (&url.URL{Path: p}).EscapedPath()})
	}
}

// pathsOn is the paths env answers res at: under each folder it serves that
// holds the file, unless a longer prefix answers there or the file is a content
// record, which is made into a page and is no file of the site.
func pathsOn(st *site.Site, env string, res *resource.Resource) []string {
	folders := st.FoldersOf(env)
	mounts := make([]site.Mount, 0, len(folders))
	for _, e := range folders {
		mounts = append(mounts, site.Mount{Prefix: e.Prefix, Scope: e.Scope, ScopeID: e.ScopeID, Folder: e.Folder, Content: e.Content})
	}
	file := strings.TrimPrefix(res.Path+"/"+res.Filename, "/")
	var out []string
	for _, m := range mounts {
		rel, under := strings.CutPrefix(file, m.Folder+"/")
		if !under || m.Scope != string(res.Scope) || m.ScopeID != res.ScopeID || (m.Content && siterender.IsContentRecord(rel)) {
			continue
		}
		if at, _, ok := site.MountFor(mounts, m.Prefix+rel); ok && at.Prefix == m.Prefix {
			out = append(out, m.Prefix+rel)
		}
	}
	return out
}

// mountingSQL reads the sites with an environment that serves one of the
// folders holding a file.
const mountingSQL = `SELECT DISTINCT s.id, s.name FROM site_mounted_folders sm JOIN sites s ON s.id = sm.site_id
	WHERE sm.scope = $1 AND sm.scope_id = $2 AND sm.folder = ANY($3) ORDER BY s.name LIMIT $4`

// holding is every folder a file at path is in, the outermost first.
func holding(path string) []string {
	var folders []string
	for i, r := range path {
		if r == '/' {
			folders = append(folders, path[:i])
		}
	}
	return append(folders, path)
}

// mounting is the ids of the sites with an environment that serves a folder
// holding res, one more than maxSites at most.
func (f *Finder) mounting(ctx context.Context, res *resource.Resource) ([]string, error) {
	rows, err := f.DB.QueryContext(ctx, mountingSQL, string(res.Scope), res.ScopeID, pq.Array(holding(res.Path)), maxSites+1)
	if err != nil {
		return nil, fmt.Errorf("listing the sites serving a file: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var ids []string
	for rows.Next() {
		var id, name string
		if err := rows.Scan(&id, &name); err != nil {
			return nil, fmt.Errorf("listing the sites serving a file: %w", err)
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("listing the sites serving a file: %w", err)
	}
	return ids, nil
}
