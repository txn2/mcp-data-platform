// Package trashapi is Trash (#3357, #3358, #3349): one list of the deleted
// assets, collections, saved views and files a person can bring back, a look
// at one before it is restored, several restored or removed at once, and Trash
// emptied. Restoring and removing one item are the routes of
// internal/portal/libraryapi, which every action here goes through.
//
// A person is shown what was theirs: the assets, collections and views they
// own, and the files they deleted, uploaded or had in their own library, while
// they can still open the library the file was in. An administrator can ask
// for everyone's.
package trashapi

import (
	"context"
	"database/sql"
	"fmt"
	"slices"
	"strings"
	"time"

	sq "github.com/Masterminds/squirrel"
	"golang.org/x/sync/errgroup"

	"github.com/txn2/mcp-data-platform/internal/listquery"
	"github.com/txn2/mcp-data-platform/internal/platform/resourcetrash"
	"github.com/txn2/mcp-data-platform/internal/portal/filekind"
	"github.com/txn2/mcp-data-platform/internal/portal/portaldomain"
	"github.com/txn2/mcp-data-platform/internal/portal/reachstore"
	"github.com/txn2/mcp-data-platform/pkg/resource"
)

// What Trash holds.
const (
	kindAsset      = "asset"
	kindCollection = "collection"
	kindView       = "view"
	kindFile       = "resource"
)

var kindLabels = map[string]string{kindAsset: "Asset", kindCollection: "Collection", kindView: "View", kindFile: "File"}

// soonDays is when an item is marked: this many days or less are left.
const soonDays = 7

const soon = "7d"

// The names of filters that are orders too.
const (
	byKind    = "kind"
	byOwner   = "owner"
	byDeleter = "deleted_by"
)

const day = 24 * time.Hour

// Item is one deleted thing.
type Item struct {
	Kind string `json:"kind" example:"asset"`
	ID   string `json:"id" example:"asset_01HK7R8Z8M0Y6A5G1R6FQ2VQNK"`
	Name string `json:"name" example:"Old pricing model"`
	// ContentType, FileKind and SizeBytes are an asset's or a file's.
	ContentType string `json:"content_type,omitempty" example:"text/html"`
	FileKind    string `json:"file_kind,omitempty" example:"web"`
	SizeBytes   int64  `json:"size_bytes,omitempty" example:"20480"`
	OwnerEmail  string `json:"owner_email,omitempty" example:"jane@example.com"`
	// DeletedBy is empty for an item deleted before this was recorded.
	DeletedBy string    `json:"deleted_by,omitempty" example:"jordan@example.com"`
	DeletedAt time.Time `json:"deleted_at"`
	// PurgeAt is when the item is removed for good, and DaysLeft the days
	// until then.
	PurgeAt  time.Time `json:"purge_at"`
	DaysLeft int       `json:"days_left" example:"12"`
	// Assets is how many assets a collection holds, Versions how many versions
	// an asset or a file has, and Links how many other items link to it.
	Assets   int `json:"assets,omitempty" example:"8"`
	Versions int `json:"versions,omitempty" example:"3"`
	Links    int `json:"links" example:"2"`
	// Place is where a file was, and is restored to.
	Place *Place `json:"place,omitempty"`
	// MayRestore is whether the caller may restore or remove it.
	MayRestore bool `json:"may_restore"`
}

// Place is the library, folder and name a file had.
type Place struct {
	Scope    string `json:"scope" example:"persona"`
	ScopeID  string `json:"scope_id,omitempty" example:"finance"`
	Path     string `json:"path" example:"reports/2026"`
	Filename string `json:"filename" example:"stores.csv"`
}

// Page is a page of Trash.
type Page struct {
	Items []Item `json:"items"`
	listquery.Counts
	// RetentionDays is how long an item stays in Trash.
	RetentionDays int `json:"retention_days" example:"30"`
}

// Store reads Trash.
type Store struct {
	DB        *sql.DB
	Retention time.Duration
}

// Caller is who asks.
type Caller struct {
	Owner portaldomain.AssetOwner
	// Email is the caller's address, and Files their file permissions; nil
	// lists no files.
	Email    string
	Files    *resource.Claims
	Everyone bool
}

const from = `(
	SELECT 'asset' AS kind, id, name, description, content_type, size_bytes, owner_id, LOWER(owner_email) AS owner, deleted_by, deleted_at,
	       '' AS scope, '' AS scope_id, '' AS path, '' AS filename, '' AS uploader FROM portal_assets WHERE deleted_at IS NOT NULL
	UNION ALL
	SELECT 'collection', id, name, description, '', 0, owner_id, LOWER(owner_email), deleted_by, deleted_at, '', '', '', '', ''
	  FROM portal_collections WHERE deleted_at IS NOT NULL
	UNION ALL
	SELECT 'view', id, name, description, '', 0, owner_id, LOWER(owner_email), deleted_by, deleted_at, '', '', '', '', ''
	  FROM portal_views WHERE deleted_at IS NOT NULL
	UNION ALL
	SELECT 'resource', id, display_name, description, mime_type, size_bytes, uploader_sub, LOWER(uploader_email), LOWER(deleted_by), deleted_at,
	       deleted_from_scope, deleted_from_scope_id, path, filename, uploader_sub FROM resources WHERE deleted_at IS NOT NULL
	) t`

func namesOf(column string) string {
	return "(SELECT concat_ws(' ', u.first_name, u.last_name) FROM users u WHERE u.email = t." + column + ")"
}

// details are read for the rows of a page alone.
const details = `CASE t.kind WHEN 'collection' THEN (SELECT COUNT(*) FROM portal_collection_items ci JOIN portal_collection_sections cs
		ON cs.id = ci.section_id JOIN portal_assets a ON a.id = ci.asset_id AND a.deleted_at IS NULL WHERE cs.collection_id = t.id) ELSE 0 END,
	CASE t.kind WHEN 'asset' THEN (SELECT COUNT(*) FROM portal_asset_versions v WHERE v.asset_id = t.id)
		WHEN 'resource' THEN (SELECT COUNT(*) FROM resource_versions v WHERE v.resource_id = t.id) ELSE 0 END,
	CASE WHEN t.kind IN ('asset', 'resource') THEN
		(SELECT COUNT(DISTINCT r.asset_id) FROM portal_asset_refs r JOIN portal_assets a ON a.id = r.asset_id AND a.deleted_at IS NULL
			WHERE r.target_kind = t.kind AND r.target_id = t.id) ELSE 0 END
	+ CASE t.kind WHEN 'asset' THEN
		(SELECT COUNT(DISTINCT l.from_asset_id) FROM portal_asset_links l JOIN portal_assets a ON a.id = l.from_asset_id AND a.deleted_at IS NULL
			WHERE l.to_asset_id = t.id AND NOT EXISTS (SELECT 1 FROM portal_asset_refs r WHERE r.asset_id = l.from_asset_id AND r.target_kind = 'asset' AND r.target_id = t.id))
		+ (SELECT COUNT(DISTINCT cs.collection_id) FROM portal_collection_items ci JOIN portal_collection_sections cs ON cs.id = ci.section_id
			JOIN portal_collections c ON c.id = cs.collection_id AND c.deleted_at IS NULL WHERE ci.asset_id = t.id)
		+ (SELECT COUNT(DISTINCT k.page_id) FROM knowledge_page_entity_refs k WHERE k.asset_id = t.id)
		WHEN 'collection' THEN (SELECT COUNT(DISTINCT k.page_id) FROM knowledge_page_entity_refs k WHERE k.collection_id = t.id)
		WHEN 'resource' THEN (SELECT COUNT(*) FROM prompt_resource_attachments p WHERE p.resource_id = t.id)
		ELSE 0 END`

// mine is what the caller is shown of Trash without being an administrator.
func (c Caller) mine() sq.Sqlizer {
	arms := c.Owner.Arms()
	or := sq.Or{}
	if arms.UserID != "" {
		or = append(or, sq.Expr("(t.kind <> 'resource' AND t.owner_id = ?)", arms.UserID))
	}
	if arms.Email != "" {
		or = append(or, sq.Expr("(t.kind = 'asset' AND t.owner = LOWER(?))", arms.Email))
	}
	if c.Files != nil {
		or = append(or, c.files())
	}
	if len(or) == 0 {
		return sq.Expr("FALSE")
	}
	return or
}

// files are the ones the caller deleted, uploaded or had in their own library,
// in the libraries they can still open.
func (c Caller) files() sq.Sqlizer {
	libraries := resource.VisibleScopes(*c.Files)
	visible, own := make(sq.Or, 0, len(libraries)), sq.Or{}
	for _, lib := range libraries {
		in := sq.And{sq.Expr("t.scope = ?", string(lib.Scope)), sq.Expr("t.scope_id = ?", lib.ScopeID)}
		visible = append(visible, in)
		if lib.Scope == resource.ScopeUser {
			own = append(own, in)
		}
	}
	if c.Files.Sub != "" {
		own = append(own, sq.Expr("t.uploader = ?", c.Files.Sub))
	}
	if c.Email != "" {
		own = append(own, sq.Expr("? IN (t.owner, t.deleted_by)", strings.ToLower(c.Email)))
	}
	if len(visible) == 0 || len(own) == 0 {
		return sq.Expr("FALSE")
	}
	return sq.And{sq.Expr("t.kind = 'resource'"), visible, own}
}

func (s *Store) listing(c Caller) listquery.SQL {
	l := listquery.SQL{
		From:    from,
		Reach:   sq.Expr("TRUE"),
		Default: "t.deleted_at DESC",
		Tie:     "t.kind, t.id",
		Search: func(text string) sq.Sqlizer {
			return listquery.Contains(text, "t.name", "t.description", "t.owner", "t.deleted_by", namesOf("owner"), namesOf("deleted_by"))
		},
		Filters: map[string]listquery.Filter{
			byKind:    {Column: "t.kind"},
			byOwner:   {Column: "t.owner"},
			byDeleter: {Column: "t.deleted_by"},
			"left": {Fixed: []string{soon}, Match: func(values []string) (sq.Sqlizer, error) {
				if slices.ContainsFunc(values, func(v string) bool { return v != soon }) {
					return nil, &listquery.RefusedError{Msg: "left is " + soon + ": seven days or less are left"}
				}
				return sq.Expr("t.deleted_at < ?", time.Now().Add(soonDays*day-s.Retention)), nil
			}},
		},
		Sorts: map[string]string{
			"name": "LOWER(t.name)", byKind: "t.kind", byOwner: listquery.ByName("t.owner"), byDeleter: listquery.ByName("t.deleted_by"),
			"deleted": "t.deleted_at", "size": "t.size_bytes",
			// Every item stays as long, so the one deleted first goes first.
			"left": "t.deleted_at",
		},
	}
	if !c.Everyone {
		l.Reach = c.mine()
	}
	return l
}

// List answers a page of c's Trash.
func (s *Store) List(ctx context.Context, c Caller, req listquery.Request) (*Page, error) {
	l, out := s.listing(c), &Page{RetentionDays: int(s.Retention / day)}
	g, gctx := errgroup.WithContext(ctx)
	g.Go(func() (err error) { out.Items, err = s.rows(gctx, c, l, req); return err })
	g.Go(func() (err error) { out.Counts, err = l.Count(gctx, s.DB, req); return err })
	if err := g.Wait(); err != nil {
		return nil, fmt.Errorf("listing Trash: %w", err)
	}
	for i, v := range out.Filters[byKind] {
		out.Filters[byKind][i].Label = kindLabels[v.Value]
	}
	return out, nil
}

func (s *Store) rows(ctx context.Context, c Caller, l listquery.SQL, req listquery.Request) ([]Item, error) {
	q, err := l.Rows(req, `t.kind, t.id, t.name, t.content_type, t.size_bytes, t.owner_id, t.owner, t.deleted_by, t.deleted_at,
		t.scope, t.scope_id, t.path, t.filename, t.uploader`, details)
	if err != nil {
		return nil, fmt.Errorf("listing Trash: %w", err)
	}
	out := []Item{}
	err = l.Read(ctx, s.DB, q, func(rows *sql.Rows) error {
		var (
			it                Item
			ownerID, uploader string
			p                 Place
		)
		if err := rows.Scan(&it.Kind, &it.ID, &it.Name, &it.ContentType, &it.SizeBytes, &ownerID, &it.OwnerEmail, &it.DeletedBy, &it.DeletedAt,
			&p.Scope, &p.ScopeID, &p.Path, &p.Filename, &uploader, &it.Assets, &it.Versions, &it.Links); err != nil {
			return fmt.Errorf("reading an item in Trash: %w", err)
		}
		it.PurgeAt = it.DeletedAt.Add(s.Retention)
		it.DaysLeft = max(0, int((time.Until(it.PurgeAt)+day-1)/day))
		it.MayRestore = true
		if it.ContentType != "" {
			it.FileKind = filekind.Of(it.ContentType)
		}
		if it.Kind == kindFile {
			it.Place = &p
			it.MayRestore = c.Files != nil && resourcetrash.May(*c.Files, &resource.Resource{
				ID: it.ID, Scope: resource.Scope(p.Scope), ScopeID: p.ScopeID, Path: p.Path, UploaderSub: uploader, UploaderEmail: it.OwnerEmail,
			})
		}
		out = append(out, it)
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("listing Trash: %w", err)
	}
	return out, nil
}

// held names what the caller's Trash holds, the first to go first, and how
// many there are.
func (s *Store) held(ctx context.Context, c Caller, limit int) (ids []string, total int, err error) {
	l := s.listing(c)
	q, err := l.Rows(listquery.Request{Page: 1, PerPage: limit, Sort: "deleted"}, "t.kind || ':' || t.id", "COUNT(*) OVER ()")
	if err != nil {
		return nil, 0, fmt.Errorf("reading Trash: %w", err)
	}
	err = l.Read(ctx, s.DB, q, func(rows *sql.Rows) error {
		var id string
		if err := rows.Scan(&id, &total); err != nil {
			return fmt.Errorf("reading Trash: %w", err)
		}
		ids = append(ids, id)
		return nil
	})
	if err != nil {
		return nil, 0, fmt.Errorf("reading Trash: %w", err)
	}
	return ids, total, nil
}

// inside is the assets of a deleted collection, in its order, each named if
// reach opens it or everything is the caller's to see.
func (s *Store) inside(ctx context.Context, id string, reach *portaldomain.Reach, everything bool) (*Inside, error) {
	open := reachstore.AssetPredicate(reach)
	if everything {
		open = sq.Expr("TRUE")
	}
	rows, err := sq.StatementBuilder.PlaceholderFormat(sq.Dollar).
		Select("portal_assets.id", "portal_assets.name", "portal_assets.content_type", "portal_assets.owner_email").Column(open).
		From("portal_collection_sections cs").Join("portal_collection_items ci ON ci.section_id = cs.id").
		Join("portal_assets ON portal_assets.id = ci.asset_id AND portal_assets.deleted_at IS NULL").
		Where("cs.collection_id = ?", id).OrderBy("cs.position", "ci.position", "ci.id").RunWith(s.DB).QueryContext(ctx)
	if err != nil {
		return nil, fmt.Errorf("reading the assets of a deleted collection: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := &Inside{Items: []InsideItem{}}
	for rows.Next() {
		var it InsideItem
		var opens bool
		if err := rows.Scan(&it.ID, &it.Name, &it.ContentType, &it.OwnerEmail, &opens); err != nil {
			return nil, fmt.Errorf("reading the assets of a deleted collection: %w", err)
		}
		out.Total++
		if !opens {
			out.Hidden++
			continue
		}
		out.Items = append(out.Items, it)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("reading the assets of a deleted collection: %w", err)
	}
	return out, nil
}
