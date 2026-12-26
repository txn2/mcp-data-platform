// Package itemuses answers what uses an asset or a file, and what an asset
// uses, in one list for every kind of item (#3353, #3364). A reader is told
// the name of what they can open, and the number of the rest.
package itemuses

import (
	"cmp"
	"context"
	"database/sql"
	"fmt"
	"slices"
	"strings"
	"sync"

	"golang.org/x/sync/errgroup"

	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/linkfilter"
)

// Item is something the reader can open.
type Item struct {
	// Kind is asset, collection, resource, prompt, automation, site,
	// knowledge_page, connection or project.
	Kind string `json:"kind" example:"prompt"`
	ID   string `json:"id" example:"5d1f"`
	Name string `json:"name" example:"Weekly summary"`
	// Href is the address of its page.
	Href string `json:"href,omitempty" example:"/portal/prompts/5d1f"`
}

// List is items of every kind, by kind and name.
type List struct {
	Data []Item `json:"data"`
	// Total counts the hidden ones too.
	Total int `json:"total" example:"5"`
	// Hidden is how many the reader cannot open.
	Hidden int `json:"hidden" example:"1"`
}

// Answer is what uses an item, and for an asset what it uses.
type Answer struct {
	UsedBy List  `json:"used_by"`
	Uses   *List `json:"uses,omitempty"`
}

// atOnce bounds the reads one request makes side by side.
const atOnce = 4

const (
	kindProject = "project"

	ofProjects = ` UNION SELECT 'project', l.project_id FROM project_links l WHERE l.item_id = $1 AND l.kind = `
	inWords    = ` UNION SELECT 'knowledge_page', p.id FROM portal_knowledge_pages p WHERE p.deleted_at IS NULL AND strpos(p.body, $1) > 0
		UNION SELECT 'prompt', p.id::text FROM prompts p WHERE strpos(p.content, $1) > 0`

	usersOfFile = `SELECT 'asset', a.id FROM portal_asset_refs r JOIN portal_assets a ON a.id = r.asset_id AND a.deleted_at IS NULL
			WHERE r.target_kind = 'resource' AND r.target_id = $1
		UNION SELECT 'prompt', p.prompt_id::text FROM prompt_resource_attachments p WHERE p.resource_id = $1
		UNION SELECT 'automation', s.id::text FROM script_resource_pins p JOIN script_versions v ON v.id = p.version_id
			JOIN scripts s ON s.id = v.script_id AND v.version IN (s.version, s.released_version) WHERE p.resource_id = $1
		UNION SELECT 'site', s.name FROM resources r JOIN site_mounted_folders m ON m.scope = r.scope AND COALESCE(m.scope_id, '') = COALESCE(r.scope_id, '')
			AND (m.folder = '' OR r.path = m.folder OR starts_with(r.path, m.folder || '/')) JOIN sites s ON s.id = m.site_id WHERE r.id = $1` + inWords + ofProjects + `'` + linkfilter.KindResource + `'`

	usersOfAsset = `SELECT 'asset', a.id FROM (SELECT asset_id AS id FROM portal_asset_refs WHERE target_kind = 'asset' AND target_id = $1
			UNION SELECT from_asset_id FROM portal_asset_links WHERE to_asset_id = $1) f JOIN portal_assets a ON a.id = f.id AND a.deleted_at IS NULL WHERE a.id <> $1
		UNION SELECT 'collection', c.id FROM portal_collection_items i JOIN portal_collection_sections s ON s.id = i.section_id
			JOIN portal_collections c ON c.id = s.collection_id AND c.deleted_at IS NULL WHERE i.asset_id = $1
		UNION SELECT 'knowledge_page', p.id FROM knowledge_page_entity_refs e JOIN portal_knowledge_pages p ON p.id = e.page_id AND p.deleted_at IS NULL WHERE e.asset_id = $1
		UNION SELECT 'automation', s.id::text FROM scripts s WHERE strpos(s.source_code, $1) > 0` + inWords + ofProjects + `'` + linkfilter.KindAsset + `'`

	usedByAsset = `SELECT 'asset', a.id FROM (SELECT target_id AS id FROM portal_asset_refs WHERE target_kind = 'asset' AND asset_id = $1
			UNION SELECT to_asset_id FROM portal_asset_links WHERE from_asset_id = $1) f JOIN portal_assets a ON a.id = f.id AND a.deleted_at IS NULL WHERE a.id <> $1
		UNION SELECT 'resource', r.id FROM portal_asset_refs f JOIN resources r ON r.id = f.target_id AND r.deleted_at IS NULL WHERE f.target_kind = 'resource' AND f.asset_id = $1
		UNION SELECT 'connection', c.kind || '/' || c.name FROM portal_asset_sources s JOIN connection_instances c ON c.name = s.connection WHERE s.asset_id = $1`
)

// OfFile is what uses a file.
func OfFile(ctx context.Context, db *sql.DB, id string) (*Answer, error) {
	by, err := list(ctx, db, linkfilter.KindResource, id, usersOfFile)
	if err != nil {
		return nil, err
	}
	return &Answer{UsedBy: *by}, nil
}

// OfAsset is what uses an asset and what it uses.
func OfAsset(ctx context.Context, db *sql.DB, id string) (*Answer, error) {
	var by, uses *List
	g, gctx := errgroup.WithContext(ctx)
	g.Go(func() (err error) {
		by, err = list(gctx, db, linkfilter.KindAsset, id, usersOfAsset)
		return err
	})
	g.Go(func() (err error) { uses, err = list(gctx, db, linkfilter.KindAsset, id, usedByAsset); return err })
	if err := g.Wait(); err != nil {
		return nil, fmt.Errorf("reading its uses: %w", err)
	}
	return &Answer{UsedBy: *by, Uses: uses}, nil
}

// CountUsers is how many items use any of the assets, without the assets
// themselves: those whose link ends when they go.
func CountUsers(ctx context.Context, db *sql.DB, assets []string) (int, error) {
	users := map[string]bool{}
	var mu sync.Mutex
	g, gctx := errgroup.WithContext(ctx)
	g.SetLimit(atOnce)
	for _, id := range assets {
		g.Go(func() error {
			by, err := read(gctx, db, usersOfAsset, id)
			mu.Lock()
			defer mu.Unlock()
			for kind, ids := range by {
				for _, one := range ids {
					users[kind+" "+one] = kind != linkfilter.KindAsset || !slices.Contains(assets, one)
				}
			}
			return err
		})
	}
	if err := g.Wait(); err != nil {
		return 0, fmt.Errorf("counting its uses: %w", err)
	}
	n := 0
	for _, counts := range users {
		if counts {
			n++
		}
	}
	return n, nil
}

func list(ctx context.Context, db *sql.DB, kind, id, query string) (*List, error) {
	ids, err := read(ctx, db, query, id)
	if err != nil {
		return nil, err
	}
	out := &List{Data: []Item{}}
	var mu sync.Mutex
	g, gctx := errgroup.WithContext(ctx)
	for k, of := range ids {
		out.Total += len(of)
		g.Go(func() error {
			open, err := opened(gctx, k, of, kind, id)
			mu.Lock()
			defer mu.Unlock()
			out.Data = append(out.Data, open...)
			return err
		})
	}
	if err := g.Wait(); err != nil {
		return nil, fmt.Errorf("reading its uses: %w", err)
	}
	out.Hidden = out.Total - len(out.Data)
	slices.SortFunc(out.Data, func(a, b Item) int {
		return cmp.Or(strings.Compare(a.Kind, b.Kind), strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)), strings.Compare(a.ID, b.ID))
	})
	return out, nil
}

func read(ctx context.Context, db *sql.DB, query, id string) (map[string][]string, error) {
	rows, err := db.QueryContext(ctx, query, id)
	if err != nil {
		return nil, fmt.Errorf(errUses, err)
	}
	defer func() { _ = rows.Close() }()
	out := map[string][]string{}
	for rows.Next() {
		var kind, one string
		if err := rows.Scan(&kind, &one); err != nil {
			return nil, fmt.Errorf(errUses, err)
		}
		out[kind] = append(out[kind], one)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf(errUses, err)
	}
	return out, nil
}

// opened is those of ids the reader can open. Which projects hold an item is
// read from the item, as its own list of projects is.
func opened(ctx context.Context, kind string, ids []string, itemKind, item string) ([]Item, error) {
	if kind == kindProject {
		rows, err := linkfilter.Rows(ctx, itemKind, []string{item})
		if err != nil {
			return nil, fmt.Errorf("reading the projects it is in: %w", err)
		}
		var out []Item
		for _, p := range rows[item].Projects {
			if slices.Contains(ids, p.ID) {
				out = append(out, Item{Kind: kind, ID: p.ID, Name: p.Name, Href: "/portal/projects/" + p.ID})
			}
		}
		return out, nil
	}
	items, err := linkfilter.Items(ctx, kind, ids)
	if err != nil {
		return nil, fmt.Errorf(errUses, err)
	}
	out := make([]Item, 0, len(items))
	for id, it := range items {
		out = append(out, one(kind, id, it))
	}
	return out, nil
}

const errUses = "reading what uses it: %w"

func one(kind, id string, it project.Item) Item {
	return Item{Kind: kind, ID: id, Name: cmp.Or(it.Name, id), Href: it.Path}
}
