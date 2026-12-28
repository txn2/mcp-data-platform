// Package shareditems lists what other people shared with a person: assets,
// collections, files and prompts together, the last shared first (#3661).
//
// Who sees whose names. The caller is the signed-in person of the session; no
// parameter names another. They are told the name of an item, the address of
// who shared it with them, and what they may do with it. The boundary is the
// share: a row is read only from a share that is active and addressed to the
// caller by their id, their address or a persona they hold
// (reachstore.SharesTo, the portal's one rule of that), and from an item that
// is not deleted. So the following never reach an answer, in a row or as a
// number: an item whose share was revoked or ended, an item open to everyone
// or by a link, and whom else an item is shared with. A person whose persona
// does not open Resources or Prompts is told of no file or prompt, and a
// person from outside of no prompt and never that they may edit. "New" is read
// from the caller's own opens, which nobody else is shown.
package shareditems

import (
	"context"
	"database/sql"
	"fmt"
	"slices"
	"strings"
	"time"

	sq "github.com/Masterminds/squirrel"

	"github.com/txn2/mcp-data-platform/internal/portal/portaldomain"
	"github.com/txn2/mcp-data-platform/internal/portal/reachstore"
)

// Kinds are the kinds of item, as a request and an answer name them.
var Kinds = []string{kindAsset, kindCollection, kindFile, kindPrompt}

const (
	kindAsset      = "asset"
	kindCollection = "collection"
	kindFile       = "file"
	kindPrompt     = "prompt"
)

// Item is one thing shared with the caller, by its latest share.
type Item struct {
	Kind string `json:"kind" enums:"asset,collection,file,prompt" example:"asset"`
	ID   string `json:"id" example:"asset_01HK7R8Z8M0Y6A5G1R6FQ2VQNK"`
	Name string `json:"name" example:"Staffing plan, January"`
	// SharedBy is the address of who shared it.
	SharedBy string    `json:"shared_by" example:"priya@example.com"`
	SharedAt time.Time `json:"shared_at"`
	// Permission is the most any share lets the caller do with it.
	Permission portaldomain.SharePermission `json:"permission" enums:"viewer,editor" example:"viewer"`
	// New is that the caller has not opened it.
	New bool `json:"new"`
}

// Asked is what one person asks for.
type Asked struct {
	Reach *portaldomain.Reach
	// Key is who the person's opens are recorded under.
	Key string
	// Kinds are the kinds to list: those asked for that the person may have.
	Kinds []string
	// Unopened keeps what they have not opened.
	Unopened bool
	Limit    int
}

// Store reads the shares.
type Store struct{ DB *sql.DB }

// source is where the items of one kind are.
type source struct {
	kind string
	// share is the column of a share that names the item, and opened what an
	// open of one is recorded as: a file's page records a resource.
	share, opened string
	table, name   string
	live          string
	// own matches what is the person's already, which nobody shared with them.
	own func(*portaldomain.Reach) sq.Sqlizer
}

var sources = []source{
	{
		kind: kindAsset, share: "asset_id", opened: "asset", table: "portal_assets", name: "portal_assets.name",
		live: "portal_assets.deleted_at IS NULL",
		own:  func(r *portaldomain.Reach) sq.Sqlizer { return reachstore.OwnerPredicate(r.Owner) },
	},
	{
		kind: kindCollection, share: "collection_id", opened: "collection", table: "portal_collections", name: "portal_collections.name",
		live: "portal_collections.deleted_at IS NULL",
		own:  func(r *portaldomain.Reach) sq.Sqlizer { return reachstore.OwnerPredicate(r.Owner) },
	},
	{
		kind: kindFile, share: "resource_id", opened: "resource", table: "resources", name: "resources.display_name",
		live: "resources.deleted_at IS NULL",
		own: func(r *portaldomain.Reach) sq.Sqlizer {
			return sq.Expr("(resources.uploader_sub = ? OR LOWER(resources.uploader_email) = LOWER(?))", someone(r.Owner.UserID), someone(r.Owner.Email))
		},
	},
	{
		kind: kindPrompt, share: "prompt_id", opened: "prompt", table: "prompts",
		name: "COALESCE(NULLIF(prompts.display_name, ''), prompts.name)",
		live: "prompts.enabled",
		own: func(r *portaldomain.Reach) sq.Sqlizer {
			return sq.Expr("LOWER(prompts.owner_email) = LOWER(?)", someone(r.Owner.Email))
		},
	},
}

// someone is an identifier as a parameter: NULL, which equals nothing, for a
// person who has none.
func someone(id string) sql.NullString { return sql.NullString{String: id, Valid: id != ""} }

// List is what is shared with a person, the last shared first, one row an item.
func (s *Store) List(ctx context.Context, in Asked) ([]Item, error) {
	out := []Item{}
	if len(in.Kinds) == 0 || !in.Reach.Identified() {
		return out, nil
	}
	query, args, err := build(in)
	if err != nil {
		return nil, err
	}
	rows, err := s.DB.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("reading what is shared: %w", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var it Item
		var edits bool
		if err := rows.Scan(&it.Kind, &it.ID, &it.Name, &it.SharedBy, &it.SharedAt, &edits, &it.New); err != nil {
			return nil, fmt.Errorf("reading a shared item: %w", err)
		}
		it.Permission = in.may(edits)
		out = append(out, it)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("reading what is shared: %w", err)
	}
	return out, s.throughCollections(ctx, in, out)
}

// may is what a share lets the person do: a person from outside reads,
// whatever it grants (#2258).
func (in Asked) may(edits bool) portaldomain.SharePermission {
	if edits && !in.Reach.External {
		return portaldomain.PermissionEditor
	}
	return portaldomain.PermissionViewer
}

// throughCollections raises the permission of assets that a collection shared
// with the person lets them edit.
func (s *Store) throughCollections(ctx context.Context, in Asked, items []Item) error {
	var ids []string
	for _, it := range items {
		if it.Kind == kindAsset {
			ids = append(ids, it.ID)
		}
	}
	grants, err := reachstore.Permissions(ctx, s.DB, ids, in.Reach)
	if err != nil {
		return fmt.Errorf("reading what the shares allow: %w", err)
	}
	for i, it := range items {
		if it.Kind == kindAsset {
			items[i].Permission = in.may(grants[it.ID] == portaldomain.PermissionEditor)
		}
	}
	return nil
}

// build is the statement: the items of each kind, joined to the latest share
// each came by.
func build(in Asked) (query string, args []any, err error) {
	var arms []string
	for _, src := range sources {
		if !slices.Contains(in.Kinds, src.kind) {
			continue
		}
		q, a, err := src.arm(in).ToSql()
		if err != nil {
			return "", nil, fmt.Errorf("building the list of shared items: %w", err)
		}
		arms = append(arms, q)
		args = append(args, a...)
	}
	// The arms are rendered from names written in this package, with every value
	// a parameter.
	list := strings.Join(arms, " UNION ALL ")
	query, err = sq.Dollar.ReplacePlaceholders("SELECT * FROM (" + list + ") shared WHERE (NOT ?::boolean OR shared.unopened)" +
		" ORDER BY shared.shared_at DESC, shared.kind, shared.id LIMIT ?")
	if err != nil {
		return "", nil, fmt.Errorf("numbering the list of shared items: %w", err)
	}
	return query, append(args, in.Unopened, in.Limit), nil
}

// countedFrom is when opens of a kind were first counted, where that was after
// there were shares of it: what was shared before is not new to anyone.
const countedFrom = "COALESCE((SELECT o.first_opened_at FROM portal_opens o WHERE o.user_id = '*' AND o.target_type = ? AND o.target_id = '*'), '-infinity')"

func (src source) arm(in Asked) sq.SelectBuilder {
	latest := sq.Select("DISTINCT ON (ps."+src.share+") ps."+src.share+" AS item", "ps.created_by", "ps.created_at",
		"BOOL_OR(ps.permission = '"+string(portaldomain.PermissionEditor)+"') OVER (PARTITION BY ps."+src.share+") AS edits").
		From("portal_shares ps").
		Where("ps."+src.share+" IS NOT NULL").
		Where(reachstore.SharesTo(in.Reach)).
		Where("LOWER(ps.created_by) IS DISTINCT FROM LOWER(?)", someone(in.Reach.Owner.Email)).
		OrderBy("ps."+src.share, "ps.created_at DESC")
	id := src.table + ".id"
	unopened := sq.Expr("(s.created_at > "+countedFrom+" AND NOT EXISTS (SELECT 1 FROM portal_opens o"+
		" WHERE o.user_id = ? AND o.target_type = ? AND o.target_id = "+id+"::text)) AS unopened", src.opened, in.Key, src.opened)
	return sq.Select("'"+src.kind+"' AS kind", id+"::text AS id", src.name+" AS name", "s.created_by", "s.created_at AS shared_at", "s.edits").
		Column(unopened).
		FromSelect(latest, "s").
		Join(src.table + " ON " + id + " = s.item").
		Where(src.live).
		Where(sq.Expr("NOT COALESCE(?, FALSE)", src.own(in.Reach)))
}
