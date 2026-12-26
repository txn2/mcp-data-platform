// Package tablefiles finds the files a person can make a scratch table from
// (#3430).
package tablefiles

import (
	"context"
	"database/sql"
	"fmt"
	"slices"
	"strings"
	"time"

	sq "github.com/Masterminds/squirrel"
	"github.com/lib/pq"

	"github.com/txn2/mcp-data-platform/internal/listquery"
	"github.com/txn2/mcp-data-platform/internal/platform/tablelist"
	"github.com/txn2/mcp-data-platform/internal/platform/tableregister"
	"github.com/txn2/mcp-data-platform/internal/platform/tableregister/fileread"
	"github.com/txn2/mcp-data-platform/internal/portal/portaldomain"
	"github.com/txn2/mcp-data-platform/internal/portal/reachstore"
	"github.com/txn2/mcp-data-platform/pkg/resource"
)

// File is a file a table can be made from, or one that cannot be a table.
type File struct {
	Kind      string    `json:"kind" enums:"resource,asset" example:"resource"`
	ID        string    `json:"id" example:"res_7c1f"`
	Name      string    `json:"name" example:"Store targets"`
	FileName  string    `json:"file_name,omitempty" example:"store-targets.csv"`
	Folder    string    `json:"folder,omitempty" example:"reports/stores"`
	Size      int64     `json:"size_bytes" example:"48210"`
	ChangedAt time.Time `json:"changed_at"`
	Format    string    `json:"format,omitempty" enums:"csv,jsonl,parquet" example:"csv"`
	// Reason is why no table can be made from it, empty when one can.
	Reason string `json:"reason,omitempty" example:"Only CSV, JSON lines and Parquet files"`
}

// Files is the answer of a search for files.
type Files struct {
	Items []File `json:"items"`
	// More is whether further files match.
	More bool `json:"more"`
}

// notTabular is why a file of another kind is shown and cannot be chosen.
const notTabular = "Only CSV, JSON lines and Parquet files"

// The number of files a search answers, and how many of the newest that match
// are looked at for them.
const (
	filesShown = 20
	filesRead  = 200
)

// Picker finds the files a person can make a table from: those they may
// change, in Resources and Assets together (#3430).
type Picker struct {
	DB *sql.DB
	// Shared is what shares let the caller do with resources, by id; nil where
	// resources are not shared.
	Shared func(ctx context.Context, c tableregister.Caller) (map[string]string, error)
}

// Find is the newest files the words match, those that can be a table first.
func (p Picker) Find(ctx context.Context, c tableregister.Caller, words string) (*Files, error) {
	claims, shared, err := p.claims(ctx, c)
	if err != nil {
		return nil, err
	}
	q, args, err := findStatement(c, claims, shared, words)
	if err != nil {
		return nil, err
	}
	rows, err := p.DB.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, fmt.Errorf("looking for files: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var found []File
	for rows.Next() {
		f, r, err := scanFile(rows)
		if err != nil {
			return nil, err
		}
		if f.Kind == tableregister.KindResource && !resource.CanEditResource(claims, &r) {
			continue
		}
		found = append(found, f)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("looking for files: %w", err)
	}
	return firstOf(found), nil
}

// claims is what decides which resources the caller reaches, with what shares
// let them do by id.
func (p Picker) claims(ctx context.Context, c tableregister.Caller) (claims resource.Claims, shared map[string]string, err error) {
	if p.Shared != nil {
		if shared, err = p.Shared(ctx, c); err != nil {
			return claims, nil, err
		}
	}
	claims = resource.BuildClaims(c.UserID, c.Email, c.Persona, c.Roles, c.IsAdmin).WithFolderGrants(ctx)
	claims.Shared = func(id string) string { return shared[id] }
	return claims, shared, nil
}

// MarkOpen sets on each source whether the caller may open it: a file by the
// rule its own page has, a webhook by an administrator (#3626).
func (p Picker) MarkOpen(ctx context.Context, c tableregister.Caller, sources []*tablelist.Source) error {
	ids := map[string][]string{}
	for _, s := range sources {
		s.MayOpen = c.IsAdmin && !s.Missing
		if !s.MayOpen && !s.Missing {
			ids[s.Kind] = append(ids[s.Kind], s.ID)
		}
	}
	opens := map[string]map[string]bool{}
	var err error
	if opens[tableregister.KindResource], err = p.openResources(ctx, c, ids[tableregister.KindResource]); err != nil {
		return err
	}
	if opens[tableregister.KindAsset], err = p.openAssets(ctx, c, ids[tableregister.KindAsset]); err != nil {
		return err
	}
	for _, s := range sources {
		s.MayOpen = s.MayOpen || opens[s.Kind][s.ID]
	}
	return nil
}

func (p Picker) openResources(ctx context.Context, c tableregister.Caller, ids []string) (map[string]bool, error) {
	out := map[string]bool{}
	if len(ids) == 0 {
		return out, nil
	}
	claims, _, err := p.claims(ctx, c)
	if err != nil {
		return nil, err
	}
	rows, err := p.DB.QueryContext(ctx, `SELECT id, scope, COALESCE(scope_id, ''), path, uploader_sub, uploader_email
		FROM resources WHERE id = ANY($1) AND deleted_at IS NULL`, pq.Array(ids))
	if err != nil {
		return nil, fmt.Errorf("reading which files open: %w", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var r resource.Resource
		if err := rows.Scan(&r.ID, &r.Scope, &r.ScopeID, &r.Path, &r.UploaderSub, &r.UploaderEmail); err != nil {
			return nil, fmt.Errorf("reading which files open: %w", err)
		}
		out[r.ID] = resource.CanAccessResource(claims, &r)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("reading which files open: %w", err)
	}
	return out, nil
}

func (p Picker) openAssets(ctx context.Context, c tableregister.Caller, ids []string) (map[string]bool, error) {
	out := map[string]bool{}
	if len(ids) == 0 {
		return out, nil
	}
	q, args, err := sq.StatementBuilder.PlaceholderFormat(sq.Dollar).Select("portal_assets.id").From("portal_assets").
		Where("portal_assets.deleted_at IS NULL").Where("portal_assets.id = ANY(?)", pq.Array(ids)).
		Where(reachstore.AssetPredicate(portaldomain.NewReach(c.UserID, c.Email, c.Persona, portaldomain.ScopeAll))).ToSql()
	if err != nil {
		return nil, fmt.Errorf("saying which assets open: %w", err)
	}
	rows, err := p.DB.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, fmt.Errorf("reading which assets open: %w", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("reading which assets open: %w", err)
		}
		out[id] = true
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("reading which assets open: %w", err)
	}
	return out, nil
}

// scanFile is a file, and what decides who may change it when it is a resource.
func scanFile(rows *sql.Rows) (f File, r resource.Resource, err error) {
	var contentType, key string
	if err := rows.Scan(&f.Kind, &f.ID, &f.Name, &f.FileName, &contentType, &key, &f.Size, &f.ChangedAt,
		&r.Scope, &r.ScopeID, &r.Path, &r.UploaderSub, &r.UploaderEmail); err != nil {
		return f, r, fmt.Errorf("looking for files: %w", err)
	}
	r.ID, f.Folder = f.ID, r.Path
	if f.Format = fileread.FormatOf(contentType, key); f.Format == "" {
		f.Reason = notTabular
	}
	return f, r, nil
}

func firstOf(found []File) *Files {
	slices.SortStableFunc(found, func(a, b File) int {
		switch {
		case (a.Reason == "") == (b.Reason == ""):
			return 0
		case a.Reason == "":
			return -1
		default:
			return 1
		}
	})
	out := &Files{Items: found[:min(len(found), filesShown)], More: len(found) > filesShown}
	if out.Items == nil {
		out.Items = []File{}
	}
	return out
}

// findStatement reads the newest files that match, narrowed to those the
// caller could change; each resource is held to the rule itself afterwards.
func findStatement(c tableregister.Caller, claims resource.Claims, shared map[string]string, words string) (q string, args []any, err error) {
	build := sq.StatementBuilder.PlaceholderFormat(sq.Question)
	resources := build.Select("'resource'", "resources.id", "resources.display_name", "resources.filename", "resources.mime_type",
		"resources.s3_key", "resources.size_bytes", "resources.updated_at", "resources.scope", "COALESCE(resources.scope_id, '')",
		"resources.path", "resources.uploader_sub", "resources.uploader_email").
		From("resources").
		Where("resources.deleted_at IS NULL").
		Where(changeable(claims, shared)).
		Where(listquery.Contains(words, "resources.display_name", "resources.filename", "resources.path"))
	mine := sq.Expr("TRUE")
	if !c.IsAdmin {
		mine = reachstore.OwnerPredicate(portaldomain.NewAssetOwner(c.UserID, c.Email))
	}
	assets, assetArgs, err := build.Select("'asset'", "portal_assets.id", "portal_assets.name", "''", "portal_assets.content_type",
		"portal_assets.s3_key", "portal_assets.size_bytes", "portal_assets.updated_at", "''", "''", "''", "''", "''").
		From("portal_assets").
		Where("portal_assets.deleted_at IS NULL").
		Where(mine).
		Where(listquery.Contains(words, "portal_assets.name")).ToSql()
	if err != nil {
		return "", nil, fmt.Errorf("saying which files to look for: %w", err)
	}
	q, args, err = resources.Suffix("UNION ALL "+assets, assetArgs...).ToSql()
	if err == nil {
		q, err = sq.Dollar.ReplacePlaceholders("SELECT * FROM (" + q + ") f ORDER BY 8 DESC, 2 LIMIT " + fmt.Sprint(filesRead+1))
	}
	if err != nil {
		return "", nil, fmt.Errorf("saying which files to look for: %w", err)
	}
	return q, args, nil
}

// changeable narrows resources to those the caller could change: in a library
// or a folder they write, uploaded by them, or shared with them to edit.
func changeable(claims resource.Claims, shared map[string]string) sq.Sqlizer {
	if claims.IsAdmin {
		return sq.Expr("TRUE")
	}
	or := sq.Or{sq.Expr("FALSE")}
	for _, lib := range resource.VisibleScopes(claims) {
		if resource.CanWriteScope(claims, lib.Scope, lib.ScopeID) {
			or = append(or, sq.Expr("(resources.scope = ? AND COALESCE(resources.scope_id, '') = ?)", string(lib.Scope), lib.ScopeID))
		}
	}
	for _, folder := range claims.GrantedFolders() {
		or = append(or, sq.Expr("(resources.scope = 'global' AND (resources.path = ? OR starts_with(resources.path, ?)))",
			folder, strings.TrimSuffix(folder, "/")+"/"))
	}
	if claims.Sub != "" {
		or = append(or, sq.Expr("resources.uploader_sub = ?", claims.Sub))
	}
	if claims.Email != "" {
		or = append(or, sq.Expr("LOWER(resources.uploader_email) = LOWER(?)", claims.Email))
	}
	var edit []string
	for id, may := range shared {
		if may == string(portaldomain.PermissionEditor) {
			edit = append(edit, id)
		}
	}
	if len(edit) > 0 {
		or = append(or, sq.Expr("resources.id = ANY(?)", pq.Array(edit)))
	}
	return or
}
