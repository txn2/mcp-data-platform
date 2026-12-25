package views

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	sq "github.com/Masterminds/squirrel"
	"github.com/google/uuid"
	"github.com/lib/pq"

	"github.com/txn2/mcp-data-platform/internal/listquery"
	"github.com/txn2/mcp-data-platform/internal/portal/portaldomain"
	"github.com/txn2/mcp-data-platform/internal/savedat"
)

// psq builds PostgreSQL statements.
var psq = sq.StatementBuilder.PlaceholderFormat(sq.Dollar)

// matchNothing is the condition an audience naming nobody renders.
const matchNothing = "FALSE"

// MaxListed bounds how many views one person's list returns.
const MaxListed = 500

// viewColumns is what a view read selects, in scan order.
var viewColumns = []string{
	"portal_views.id", "portal_views.owner_id", "portal_views.owner_email", "portal_views.name",
	"portal_views.description", "portal_views.filters", "portal_views.sort", "portal_views.layout",
	"portal_views.created_at", "portal_views.updated_at", sharesColumn,
}

// sharesColumn is a view's active shares as one JSON array, so a list of the
// owner's views says who each reaches without a read per view. read keeps it
// for the owner alone.
const sharesColumn = `(SELECT COALESCE(json_agg(json_build_object('id', shr.id, 'view_id', shr.view_id,
	'shared_with_user_id', shr.shared_with_user_id, 'shared_with_email', shr.shared_with_email,
	'shared_with_persona', shr.shared_with_persona, 'everyone', shr.everyone, 'permission', shr.permission,
	'created_by', shr.created_by, 'created_at', shr.created_at) ORDER BY shr.created_at, shr.id), '[]')
	FROM portal_view_shares shr WHERE shr.view_id = portal_views.id AND shr.revoked_at IS NULL)`

// ownedBy matches a view (portal_views in the outer statement) owned by the
// reach's person, on either identifier the row records. A person naming
// neither owns nothing.
func ownedBy(r *portaldomain.Reach) sq.Sqlizer {
	arms := sq.Or{sq.Expr(matchNothing)}
	if r != nil && r.Owner.UserID != "" {
		arms = append(arms, sq.Expr("portal_views.owner_id = ?", r.Owner.UserID))
	}
	if r != nil && r.Owner.Email != "" {
		arms = append(arms, sq.Expr("LOWER(portal_views.owner_email) = LOWER(?)", r.Owner.Email))
	}
	return arms
}

// shareAudience matches an active view share under alias s addressed to the
// reach's person: by id, by address, to a persona they hold (#2882), or to
// everyone signed in. It is the one place "who a view is shared with" is
// decided. Everyone signed in means every signed-in person whose persona is
// not external (#2092): an external collaborator is named, never swept in.
func shareAudience(r *portaldomain.Reach) sq.Sqlizer {
	if !r.Identified() {
		return sq.Expr(matchNothing)
	}
	arms := sq.Or{sq.Expr(matchNothing)}
	if r.Owner.UserID != "" {
		arms = append(arms, sq.Expr("s.shared_with_user_id = ?", r.Owner.UserID))
	}
	if r.Owner.Email != "" {
		arms = append(arms, sq.Expr("LOWER(s.shared_with_email) = LOWER(?)", r.Owner.Email))
	}
	if r.Persona != "" {
		arms = append(arms, sq.Expr("s.shared_with_persona = ANY(string_to_array(?, '+'))", r.Persona))
	}
	if !r.External {
		arms = append(arms, sq.Expr("s.everyone"))
	}
	return sq.And{sq.Expr("s.view_id = portal_views.id AND s.revoked_at IS NULL"), arms}
}

// VisiblePredicate matches the live views (portal_views in the outer
// statement) the reach's person may open: owned, or shared with them.
func VisiblePredicate(r *portaldomain.Reach) sq.Sqlizer {
	if !r.Identified() {
		return sq.Expr(matchNothing)
	}
	cond, args, err := shareAudience(r).ToSql()
	if err != nil {
		return sq.Expr(matchNothing)
	}
	return sq.And{
		sq.Expr("portal_views.deleted_at IS NULL"),
		sq.Or{ownedBy(r), sq.Expr("EXISTS (SELECT 1 FROM portal_view_shares s WHERE "+cond+")", args...)},
	}
}

// editorExpr renders whether a share addressed to the reach grants editor.
func editorExpr(r *portaldomain.Reach) (expr string, args []any) {
	cond, args, err := shareAudience(r).ToSql()
	if err != nil {
		return matchNothing, nil
	}
	return "EXISTS (SELECT 1 FROM portal_view_shares s WHERE s.permission = 'editor' AND " + cond + ")", args
}

// errSharing wraps a failure to share a view.
const errSharing = "sharing the view: %w"

// Store reads and writes views.
type Store struct {
	db  *sql.DB
	now func() time.Time
}

// New builds a Store over the platform database.
func New(db *sql.DB) *Store { return &Store{db: db, now: time.Now} }

// BuildList renders the views the reach's person may open, newest changed
// first, each with whether they own it and whether a share grants editor.
func BuildList(r *portaldomain.Reach) (query string, args []any, err error) {
	return buildRead(r, nil)
}

// BuildGet renders one view the reach's person may open.
func BuildGet(r *portaldomain.Reach, id string) (query string, args []any, err error) {
	return buildRead(r, sq.Eq{"portal_views.id": id})
}

// buildRead renders the views the reach may open, narrowed by where.
func buildRead(r *portaldomain.Reach, where sq.Sqlizer) (query string, args []any, err error) {
	owned, ownedArgs, err := ownedBy(r).ToSql()
	if err != nil {
		return "", nil, fmt.Errorf("building a view read: %w", err)
	}
	editor, editorArgs := editorExpr(r)
	q := psq.Select(viewColumns...).
		Column(sq.Expr("("+owned+") AS owned", ownedArgs...)).
		Column(sq.Expr(editor+" AS editor", editorArgs...)).
		From("portal_views").
		Where(VisiblePredicate(r))
	if where != nil {
		q = q.Where(where)
	}
	query, args, err = q.OrderBy("portal_views.updated_at DESC", "portal_views.id").Limit(MaxListed).ToSql()
	if err != nil {
		return "", nil, fmt.Errorf("building a view read: %w", err)
	}
	return query, args, nil
}

// List returns the views the reach's person may open, with their permission
// on each. An external person's share permission is held to viewer.
func (s *Store) List(ctx context.Context, r *portaldomain.Reach) ([]View, error) {
	if !r.Identified() {
		return []View{}, nil
	}
	query, args, err := BuildList(r)
	if err != nil {
		return nil, err
	}
	return s.read(ctx, r, query, args)
}

// Get returns one view the reach's person may open, ErrNotFound for one that
// does not exist, is deleted, or they may not open (one answer for all).
func (s *Store) Get(ctx context.Context, r *portaldomain.Reach, id string) (*View, error) {
	if !r.Identified() || id == "" {
		return nil, ErrNotFound
	}
	query, args, err := BuildGet(r, id)
	if err != nil {
		return nil, err
	}
	views, err := s.read(ctx, r, query, args)
	if err != nil {
		return nil, err
	}
	if len(views) == 0 {
		return nil, ErrNotFound
	}
	return &views[0], nil
}

// getAnySQL reads one live view whoever owns it: an administrator's read.
const getAnySQL = `SELECT id, owner_id, owner_email, name, description, filters, sort, layout, created_at, updated_at,
	` + sharesColumn + `, FALSE, FALSE FROM portal_views WHERE id = $1 AND deleted_at IS NULL`

// GetAny returns one live view whoever owns it, for an administrator, with
// owner permission. ErrNotFound when there is none.
func (s *Store) GetAny(ctx context.Context, id string) (*View, error) {
	views, err := s.read(ctx, nil, getAnySQL, []any{id})
	if err != nil {
		return nil, err
	}
	if len(views) == 0 {
		return nil, ErrNotFound
	}
	views[0].Permission = PermissionOwner
	return &views[0], nil
}

func (s *Store) read(ctx context.Context, r *portaldomain.Reach, query string, args []any) ([]View, error) {
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("reading views: %w", err)
	}
	defer rows.Close() //nolint:errcheck // best-effort cleanup after read-only query
	out := []View{}
	for rows.Next() {
		var (
			v             View
			filters       []byte
			shares        []byte
			layout        string
			owned, editor bool
		)
		if err := rows.Scan(&v.ID, &v.OwnerID, &v.OwnerEmail, &v.Name, &v.Description, &filters, &v.Sort,
			&layout, &v.CreatedAt, &v.UpdatedAt, &shares, &owned, &editor); err != nil {
			return nil, fmt.Errorf("scanning a view: %w", err)
		}
		if err := json.Unmarshal(filters, &v.Filters); err != nil {
			return nil, fmt.Errorf("reading view %s filters: %w", v.ID, err)
		}
		v.Layout = Layout(layout)
		v.Permission = permission(r, owned, editor)
		if r == nil || v.Permission == PermissionOwner {
			if err := json.Unmarshal(shares, &v.Shares); err != nil {
				return nil, fmt.Errorf("reading view %s shares: %w", v.ID, err)
			}
		}
		out = append(out, v)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("reading views: %w", err)
	}
	return out, nil
}

// permission is what the reach's person may do with a view they may open.
func permission(r *portaldomain.Reach, owned, editor bool) Permission {
	switch {
	case owned:
		return PermissionOwner
	case editor && (r == nil || !r.External):
		return PermissionEditor
	default:
		return PermissionViewer
	}
}

// insertSQL stores a new view.
const insertSQL = `INSERT INTO portal_views (id, owner_id, owner_email, name, description, filters, sort, layout, created_at, updated_at)
	VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $9)`

// Create validates and stores a new view owned by its OwnerID/OwnerEmail,
// filling its id and times.
func (s *Store) Create(ctx context.Context, v *View) error {
	if err := v.Validate(); err != nil {
		return err
	}
	if v.OwnerID == "" && v.OwnerEmail == "" {
		return errors.New("a view needs an owner")
	}
	filters, err := json.Marshal(v.Filters)
	if err != nil {
		return fmt.Errorf("encoding view filters: %w", err)
	}
	v.ID = "view_" + uuid.NewString()
	v.CreatedAt = s.now().UTC().Truncate(time.Microsecond)
	v.UpdatedAt, v.Permission = v.CreatedAt, PermissionOwner
	if _, err := s.db.ExecContext(ctx, insertSQL, v.ID, v.OwnerID, strings.ToLower(v.OwnerEmail), v.Name, v.Description,
		filters, v.Sort, string(v.Layout), v.CreatedAt); err != nil {
		return fmt.Errorf("saving the view: %w", err)
	}
	return nil
}

// updateSQL rewrites a view's definition.
const updateSQL = `UPDATE portal_views SET name = $2, description = $3, filters = $4, sort = $5, layout = $6, updated_at = $7, updated_by = $8
	WHERE id = $1 AND deleted_at IS NULL`

// Update validates and stores a view's changed definition. The caller decides
// the person may edit it.
func (s *Store) Update(ctx context.Context, v *View) error {
	if err := v.Validate(); err != nil {
		return err
	}
	filters, err := json.Marshal(v.Filters)
	if err != nil {
		return fmt.Errorf("encoding view filters: %w", err)
	}
	at := s.now().UTC().Truncate(time.Microsecond) // as the database keeps it
	err = savedat.Save(ctx, s.db, savedat.Views, v.ID, func(on savedat.DB) error {
		res, err := on.ExecContext(ctx, updateSQL, v.ID, v.Name, v.Description, filters, v.Sort, string(v.Layout), at, savedat.Actor(ctx))
		if err != nil {
			return fmt.Errorf("saving the view: %w", err)
		}
		return one(res)
	})
	if err == nil {
		v.UpdatedAt = at
	}
	return err
}

// deleteSQL puts a view in Trash (#3358); its shares, favorites and opens stop
// naming anything, since every read joins a live view.
const deleteSQL = `UPDATE portal_views SET deleted_at = NOW(), deleted_by = $2 WHERE id = $1 AND deleted_at IS NULL`

// Delete removes a view. The caller decides the person may.
func (s *Store) Delete(ctx context.Context, id string) error {
	res, err := s.db.ExecContext(ctx, deleteSQL, id, savedat.Actor(ctx))
	if err != nil {
		return fmt.Errorf("deleting the view: %w", err)
	}
	return one(res)
}

func one(res sql.Result) error {
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("checking the view write: %w", err)
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// ownerNamesSQL reads the name the pages show of each owner. It is put
// together from fixed text alone: the addresses are the parameter $1.
func ownerNamesSQL() string {
	return "SELECT o.email, " + listquery.NameOf("o.email") + " FROM unnest($1::text[]) o(email)"
}

// OwnerNames is the name the pages show of the owner of each view, by the
// address, which is the name of somebody the directory does not know.
func (s *Store) OwnerNames(ctx context.Context, of []View) (map[string]string, error) {
	out := map[string]string{}
	for _, v := range of {
		out[v.OwnerEmail] = v.OwnerEmail
	}
	if len(out) == 0 {
		return out, nil
	}
	rows, err := s.db.QueryContext(ctx, ownerNamesSQL(), pq.Array(slices.Collect(maps.Keys(out))))
	if err != nil {
		return nil, fmt.Errorf("reading the owners of views: %w", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var email, name string
		if err := rows.Scan(&email, &name); err != nil {
			return nil, fmt.Errorf("reading the owners of views: %w", err)
		}
		out[email] = name
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("reading the owners of views: %w", err)
	}
	return out, nil
}

const listSharesSQL = `SELECT id, view_id, shared_with_user_id, shared_with_email, shared_with_persona, everyone,
	permission, created_by, created_at FROM portal_view_shares
	WHERE view_id = $1 AND revoked_at IS NULL ORDER BY created_at, id`

// Shares lists a view's active shares. The caller decides the person may see
// them (the owner or an administrator).
func (s *Store) Shares(ctx context.Context, viewID string) ([]Share, error) {
	rows, err := s.db.QueryContext(ctx, listSharesSQL, viewID)
	if err != nil {
		return nil, fmt.Errorf("reading view shares: %w", err)
	}
	defer rows.Close() //nolint:errcheck // best-effort cleanup after read-only query
	out := []Share{}
	for rows.Next() {
		var (
			sh   Share
			perm string
		)
		if err := rows.Scan(&sh.ID, &sh.ViewID, &sh.SharedWithUserID, &sh.SharedWithEmail, &sh.SharedWithPersona,
			&sh.Everyone, &perm, &sh.CreatedBy, &sh.CreatedAt); err != nil {
			return nil, fmt.Errorf("scanning a view share: %w", err)
		}
		sh.Permission = Permission(perm)
		out = append(out, sh)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("reading view shares: %w", err)
	}
	return out, nil
}

// Refusals a share is checked against.
var (
	ErrShareAudience   error = &InvalidError{msg: "a share names exactly one of a person, a persona or everyone signed in"}
	ErrSharePermission error = &InvalidError{msg: "permission must be viewer or editor"}
)

// CheckShare validates and normalizes a share before it is stored.
func CheckShare(sh *Share) error {
	sh.SharedWithUserID = strings.TrimSpace(sh.SharedWithUserID)
	sh.SharedWithEmail = strings.ToLower(strings.TrimSpace(sh.SharedWithEmail))
	sh.SharedWithPersona = strings.TrimSpace(sh.SharedWithPersona)
	n := 0
	if sh.SharedWithUserID != "" || sh.SharedWithEmail != "" {
		n++
	}
	if sh.SharedWithPersona != "" {
		n++
	}
	if sh.Everyone {
		n++
	}
	if n != 1 {
		return ErrShareAudience
	}
	if sh.Permission == "" {
		sh.Permission = PermissionViewer
	}
	if sh.Permission != PermissionViewer && sh.Permission != PermissionEditor {
		return ErrSharePermission
	}
	return nil
}

// insertShareSQL stores a share.
const insertShareSQL = `INSERT INTO portal_view_shares
	(id, view_id, shared_with_user_id, shared_with_email, shared_with_persona, everyone, permission, created_by, created_at)
	VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)`

// revokeSameSQL revokes the active share addressed to the same audience, which
// the new share replaces.
const revokeSameSQL = `UPDATE portal_view_shares SET revoked_at = NOW()
	WHERE view_id = $1 AND revoked_at IS NULL AND shared_with_user_id = $2 AND shared_with_email = $3
	AND shared_with_persona = $4 AND everyone = $5`

// AddShare stores a share, replacing an active one to the same audience. The
// caller decides the person may share the view.
func (s *Store) AddShare(ctx context.Context, sh *Share) (err error) {
	if err := CheckShare(sh); err != nil {
		return err
	}
	sh.ID = "vsh_" + uuid.NewString()
	sh.CreatedAt = s.now().UTC()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf(errSharing, err)
	}
	defer func() {
		if err != nil {
			err = errors.Join(err, tx.Rollback())
		}
	}()
	if _, err = tx.ExecContext(ctx, revokeSameSQL, sh.ViewID, sh.SharedWithUserID, sh.SharedWithEmail,
		sh.SharedWithPersona, sh.Everyone); err != nil {
		return fmt.Errorf(errSharing, err)
	}
	if _, err = tx.ExecContext(ctx, insertShareSQL, sh.ID, sh.ViewID, sh.SharedWithUserID, sh.SharedWithEmail,
		sh.SharedWithPersona, sh.Everyone, string(sh.Permission), sh.CreatedBy, sh.CreatedAt); err != nil {
		return fmt.Errorf(errSharing, err)
	}
	if err = tx.Commit(); err != nil {
		return fmt.Errorf(errSharing, err)
	}
	return nil
}

// revokeShareSQL revokes one share of a view.
const revokeShareSQL = `UPDATE portal_view_shares SET revoked_at = NOW() WHERE id = $1 AND view_id = $2 AND revoked_at IS NULL`

// RevokeShare revokes one share of a view, ErrNotFound when it has no such
// active share.
func (s *Store) RevokeShare(ctx context.Context, viewID, shareID string) error {
	res, err := s.db.ExecContext(ctx, revokeShareSQL, shareID, viewID)
	if err != nil {
		return fmt.Errorf("revoking the view share: %w", err)
	}
	return one(res)
}
