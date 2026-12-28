// Package library is a person's way back to their work in the portal (#2504,
// #2509): what they starred, what they opened recently, what they deleted,
// what nobody opens, and which of their assets look alike.
//
// Nothing here grants anything. Every read that names an item someone else
// may own holds it to the rule of that item's section: assets, collections
// and views in the statement (internal/portal/reachstore), the other kinds
// through an Opener (#3654). A starred or opened item the person can no
// longer open is simply absent: no name, no count, no placeholder. The
// listings that are an owner's to see (trash, unused, possible duplicates)
// read only the owner's rows unless the caller is an administrator asking for
// everyone's, which the HTTP layer decides.
package library

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	sq "github.com/Masterminds/squirrel"

	"github.com/txn2/mcp-data-platform/internal/portal/portaldomain"
)

// Kind is what a library entry names, such as an asset or a project.
type Kind string

// The kinds a favorite and an open name. A trash entry names an asset or a
// collection; a deleted view is gone. A file is opened and not starred (#3654).
const (
	KindAsset       Kind = "asset"
	KindCollection  Kind = "collection"
	KindView        Kind = "view"
	KindProject     Kind = "project"
	KindPage        Kind = "page"
	KindFile        Kind = "file"
	KindPrompt      Kind = "prompt"
	KindAutomation  Kind = "automation"
	KindApplication Kind = "application"
	KindSite        Kind = "site"
)

// Kinds is every kind a person opens.
var Kinds = []Kind{KindProject, KindAsset, KindCollection, KindView, KindPage, KindFile, KindPrompt, KindAutomation, KindApplication, KindSite}

// assetKinds are the kinds whose rule is part of the statement, and the ones
// manage_asset lists.
var assetKinds = []Kind{KindAsset, KindCollection, KindView}

// Starred reports whether an item of the kind can be starred.
func (k Kind) Starred() bool { return k != KindFile }

// stored is the kind as the tables name it, which is how a project's links do.
func (k Kind) stored() string {
	switch k {
	case KindPage:
		return "knowledge_page"
	case KindFile:
		return "resource"
	default:
		return string(k)
	}
}

// ParseKind reads the kind of a trash entry from a request, reporting whether
// it is one: an asset or a collection.
func ParseKind(s string) (Kind, bool) {
	switch Kind(s) {
	case KindAsset, KindCollection:
		return Kind(s), true
	default:
		return "", false
	}
}

// ParseEntryKind reads the kind of a favorite or an open from a request,
// reporting whether it is one of Kinds.
func ParseEntryKind(s string) (Kind, bool) {
	return Kind(s), slices.Contains(Kinds, Kind(s))
}

// Limits on the lists a person reads.
const (
	// DefaultLimit is how many entries a list returns when the caller names
	// no limit.
	DefaultLimit = 20
	// MaxLimit is the most entries one read returns.
	MaxLimit = 200
	// recountAfter is how long after an open a second open of the same item
	// by the same person is counted again, so a page that reports its open
	// twice while it loads counts once.
	recountAfter = "30 seconds"
)

// ErrNoUser is returned when a write names nobody.
var ErrNoUser = errors.New("a user id is required")

// Item is one entry of a person's recents or favorites.
type Item struct {
	Kind        Kind   `json:"kind" example:"asset"`
	ID          string `json:"id" example:"asset_01HK7R8Z8M0Y6A5G1R6FQ2VQNK"`
	Name        string `json:"name" example:"Q3 revenue by region"`
	ContentType string `json:"content_type,omitempty" example:"text/html"`
	OwnerEmail  string `json:"owner_email,omitempty" example:"jane@example.com"`
	// At is when the person last opened the item (recents) or starred it
	// (favorites).
	At time.Time `json:"at"`
	// UpdatedAt is when the item last changed, which Home shows under its name
	// beside whose it is (#2734).
	UpdatedAt time.Time `json:"updated_at"`
	// Assets is how many assets a collection holds (#3305), nil for the
	// other kinds.
	Assets *int `json:"assets,omitempty" example:"9"`
	Facts
}

// Store reads and writes a person's library.
type Store struct {
	db *sql.DB
	// groups finds possible duplicates; nil lists none.
	groups Grouper
}

// New builds a Store over the platform database. groups finds the possible
// duplicates (internal/portal/assetsimilar); nil lists none.
func New(db *sql.DB, groups Grouper) *Store {
	return &Store{db: db, groups: groups}
}

// ClampLimit bounds a requested list length.
func ClampLimit(n int) int {
	switch {
	case n <= 0:
		return DefaultLimit
	case n > MaxLimit:
		return MaxLimit
	default:
		return n
	}
}

const recordOpenQuery = `
	INSERT INTO portal_opens (user_id, target_type, target_id)
	VALUES ($1, $2, $3)
	ON CONFLICT (user_id, target_type, target_id) DO UPDATE SET
	    open_count = portal_opens.open_count +
	        CASE WHEN portal_opens.last_opened_at < NOW() - INTERVAL '` + recountAfter + `' THEN 1 ELSE 0 END,
	    last_opened_at = NOW()`

// RecordOpen records that the person opened the item. The caller checks the
// person may open it first.
func (s *Store) RecordOpen(ctx context.Context, userID string, kind Kind, id string) error {
	if userID == "" {
		return ErrNoUser
	}
	if _, err := s.db.ExecContext(ctx, recordOpenQuery, userID, kind.stored(), id); err != nil {
		return fmt.Errorf("recording an open: %w", err)
	}
	return nil
}

const (
	starQuery = `INSERT INTO portal_favorites (user_id, target_type, target_id) VALUES ($1, $2, $3)
		ON CONFLICT (user_id, target_type, target_id) DO NOTHING`
	unstarQuery = `DELETE FROM portal_favorites WHERE user_id = $1 AND target_type = $2 AND target_id = $3`
)

// Star adds the item to the person's favorites. The caller checks the person
// may open it first. Starring twice is starring once.
func (s *Store) Star(ctx context.Context, userID string, kind Kind, id string) error {
	return s.exec(ctx, starQuery, "starring", userID, ref{kind, id})
}

// Unstar removes the item from the person's favorites. Removing one that is
// not starred is not an error.
func (s *Store) Unstar(ctx context.Context, userID string, kind Kind, id string) error {
	return s.exec(ctx, unstarQuery, "removing a favorite", userID, ref{kind, id})
}

// ref names one item a per-person row is about.
type ref struct {
	kind Kind
	id   string
}

func (s *Store) exec(ctx context.Context, query, what, userID string, item ref) error {
	if userID == "" {
		return ErrNoUser
	}
	if _, err := s.db.ExecContext(ctx, query, userID, item.kind.stored(), item.id); err != nil {
		return fmt.Errorf("library: %s: %w", what, err)
	}
	return nil
}

// Starred is the ids of the items of one kind the person starred, those they
// can no longer open included: it marks rows already listed for them.
func (s *Store) Starred(ctx context.Context, userID string, kind Kind) (map[string]bool, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT target_id FROM portal_favorites WHERE user_id = $1 AND target_type = $2`, userID, kind.stored())
	if err != nil {
		return nil, fmt.Errorf("reading stars: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := map[string]bool{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("reading stars: %w", err)
		}
		out[id] = true
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("reading stars: %w", err)
	}
	return out, nil
}

// Recents lists the assets, collections and views the person opened, newest
// first, that they can still open.
func (s *Store) Recents(ctx context.Context, userID string, reach *portaldomain.Reach, limit int) ([]Item, error) {
	return s.items(ctx, person{opens, userID, reach}, Query{Kinds: assetKinds, Limit: limit}, nil)
}

// Favorites lists the assets, collections and views the person starred, newest
// first, that they can still open.
func (s *Store) Favorites(ctx context.Context, userID string, reach *portaldomain.Reach, limit int) ([]Item, error) {
	return s.items(ctx, person{stars, userID, reach}, Query{Kinds: assetKinds, Limit: limit}, nil)
}

// opened is what the person can still open: an administrator everything, others
// what is within their reach.
func opened(reach *portaldomain.Reach, within func(*portaldomain.Reach) sq.Sqlizer) sq.Sqlizer {
	if reach.Admin {
		return sq.Expr("TRUE")
	}
	return within(reach)
}

// UserKey is the identifier a person's favorites, opens and dismissals are
// recorded under: their user id, or their address, lowercased, when the
// credential carried no id. The portal and the asset toolkit both key by it,
// so an agent lists the recents the portal recorded.
func UserKey(userID, email string) string {
	if id := strings.TrimSpace(userID); id != "" {
		return id
	}
	return strings.ToLower(strings.TrimSpace(email))
}

// union renders parts as one UNION ALL followed by tail, numbered for
// PostgreSQL, with tailArgs after every part's arguments.
func union(tail string, tailArgs []any, parts ...sq.SelectBuilder) (query string, args []any, err error) {
	rendered := make([]string, 0, len(parts))
	for _, p := range parts {
		q, a, err := p.ToSql()
		if err != nil {
			return "", nil, fmt.Errorf("building a library query: %w", err)
		}
		rendered = append(rendered, "("+q+")")
		args = append(args, a...)
	}
	query, err = sq.Dollar.ReplacePlaceholders(strings.Join(rendered, " UNION ALL ") + " " + tail)
	if err != nil {
		return "", nil, fmt.Errorf("numbering a library query: %w", err)
	}
	return query, append(args, tailArgs...), nil
}
