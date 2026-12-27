// Package filelist is the pages of Resources (#3349 to #3353): the files a
// person can open as one list to search and filter, the libraries and folders
// they are in with what each holds, the people who sent some, and changes to
// several files at once.
package filelist

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"

	sq "github.com/Masterminds/squirrel"
	"github.com/lib/pq"

	"github.com/txn2/mcp-data-platform/internal/libscope"
	"github.com/txn2/mcp-data-platform/pkg/resource"
)

// Caller is whose files are read.
type Caller struct {
	Claims resource.Claims
	// Key is who opens are recorded under.
	Key string
	// Persona is the persona the caller resolves to, and External a person
	// from outside, whom a share lets read and no more.
	Persona  string
	External bool
	// Outside is the library ids of the people from outside, when the caller
	// may see their files.
	Outside []string
}

// ErrNoLibrary is a library that is not there or not the caller's to open.
var ErrNoLibrary = errors.New("this library is not there, or you cannot open it")

// The places that are more than one library, or are named without its id.
const (
	Mine       = "mine"
	SharedWith = "shared"
	Global     = "global"
	Outside    = "outside"
	Colleagues = "colleagues"
	Projects   = "projects"
)

// Place is where in Resources a list looks; the zero Place is everywhere.
type Place struct {
	// Library is one of the places above, or persona:<name>, project:<id> or
	// user:<address or id>.
	Library string
	// Path is a folder of it, empty for its top level, and Direct leaves out
	// what is in the folders below.
	Path   string
	Direct bool
}

// Every value goes into a statement as a parameter: a condition is a Sqlizer,
// and only names written in this package are part of the text.
const (
	files   = "resources"
	folders = "resource_folders"
	fileID  = "resources.id"
	// live is a file that is not in Trash.
	live      = "resources.deleted_at IS NULL"
	updatedAt = "resources.updated_at"
	mimeType  = "resources.mime_type"
)

// statement is where every statement of this package starts.
func statement(columns ...string) sq.SelectBuilder {
	return sq.StatementBuilder.PlaceholderFormat(sq.Dollar).Select(columns...)
}

// own is the caller's own libraries: a person's files are kept by their id and
// by their address.
func (c Caller) own() []string {
	var ids []string
	for _, sf := range resource.VisibleScopes(c.Claims) {
		if sf.Scope == resource.ScopeUser {
			ids = append(ids, sf.ScopeID)
		}
	}
	return ids
}

// in is the condition that a row of table is in one of the libraries.
func in(table string, libs []resource.ScopeFilter) sq.Sqlizer {
	byScope := map[resource.Scope][]string{}
	or := sq.Or{}
	for _, l := range libs {
		if l.Scope == resource.ScopeGlobal {
			or = append(or, global(table))
			continue
		}
		byScope[l.Scope] = append(byScope[l.Scope], l.ScopeID)
	}
	for _, scope := range []resource.Scope{resource.ScopeUser, resource.ScopePersona, resource.ScopeProject} {
		if ids := byScope[scope]; len(ids) > 0 {
			or = append(or, sq.And{of(table, scope), sq.Expr(table+".scope_id = ANY(?::text[])", pq.Array(ids))})
		}
	}
	return or
}

// of is the condition that a row of table is in a library of this scope.
func of(table string, scope resource.Scope) sq.Sqlizer {
	return sq.Expr(table+".scope = ?", string(scope))
}

func global(table string) sq.Sqlizer { return of(table, resource.ScopeGlobal) }

func users(ids []string) []resource.ScopeFilter {
	out := make([]resource.ScopeFilter, len(ids))
	for i, id := range ids {
		out[i] = resource.ScopeFilter{Scope: resource.ScopeUser, ScopeID: id}
	}
	return out
}

// libraries is the condition that a row of table is in a library the caller
// can open. An administrator opens every one, Trash apart.
func (c Caller) libraries(table string) sq.Sqlizer {
	if c.Claims.IsAdmin {
		return sq.Expr("NOT ("+table+".scope = 'user' AND "+table+".scope_id = ?)", libscope.Trash)
	}
	return in(table, append(resource.VisibleScopes(c.Claims), users(c.Outside)...))
}

// addressed is the condition that the share ps names the caller, by their id,
// their address or their persona.
func (c Caller) addressed() sq.Sqlizer {
	to := sq.Or{}
	if c.Claims.Sub != "" {
		to = append(to, sq.Expr("ps.shared_with_user_id = ?", c.Claims.Sub))
	}
	if c.Claims.Email != "" {
		to = append(to, sq.Expr("LOWER(ps.shared_with_email) = LOWER(?)", c.Claims.Email))
	}
	if c.Persona != "" {
		to = append(to, sq.Expr("(ps.shared_with_persona <> '' AND ps.shared_with_persona = ANY(string_to_array(?, '+')))", c.Persona))
	}
	return to
}

// shares is the share each file is shared with the caller by, the one that
// allows the most.
func (c Caller) shares() sq.Sqlizer {
	may := "ps.permission"
	if c.External {
		may = "'viewer'"
	}
	return sq.Expr(`(SELECT DISTINCT ON (ps.resource_id) ps.resource_id, ps.created_by AS shared_by, ps.created_at AS shared_at, `+may+` AS may,
		CASE WHEN ps.shared_with_persona = ANY(string_to_array(?, '+')) THEN ps.shared_with_persona ELSE '' END AS persona
		FROM portal_shares ps WHERE `+openShare+`
		AND ? ORDER BY ps.resource_id, (ps.permission = 'editor') DESC, ps.created_at DESC)`, c.Persona, c.addressed())
}

// withShares joins the caller's shares to the files as sh, for every file.
func (c Caller) withShares() sq.Sqlizer {
	return sq.Expr("LEFT JOIN ? sh ON sh.resource_id = resources.id", c.shares())
}

// seen says of every file whether the caller opens the library it is in. Of a
// file that is only shared with them they are told no folder, so they do not
// find it by its folder either.
func (c Caller) seen() sq.Sqlizer {
	return sq.Expr("CROSS JOIN LATERAL (SELECT ? AS library) seen", c.libraries(files))
}

const (
	seenPath = "CASE WHEN seen.library THEN resources.path ELSE '' END"
	// seenText is the index of a file's words, without those of its folder when
	// that is not told.
	seenText = "CASE WHEN seen.library THEN resources.search_fts ELSE " + sharedText + " END"
	// sharedText is the words of a file without those of its folder.
	sharedText = "resource_fts(resources.display_name, resources.description, '', resources.filename, resources.tags, resources.content_text)"
)

// at is the condition that a row of table is at the place, among what the
// caller can open. Files shared with the caller count as theirs to open in the
// table of files alone, which sh is joined to. A folder is one of a library
// they open.
func (c Caller) at(ctx context.Context, db *sql.DB, p Place, table string) (sq.Sqlizer, error) {
	cond, err := c.library(ctx, db, p.Library, table)
	if err != nil || p.whole() {
		return cond, err
	}
	path := sq.Or{sq.Expr(table+".path = ?", p.Path)}
	if !p.Direct {
		path = append(path, sq.Expr("starts_with("+table+".path, ?)", p.Path+"/"))
	}
	return sq.And{cond, path, c.libraries(table)}, nil
}

// whole reports whether the place is all of its library. What is shared with
// the caller has no folders they are told of, so it has no top level either.
func (p Place) whole() bool {
	return p.Path == "" && (!p.Direct || p.Library == SharedWith)
}

const isShared = "sh.resource_id IS NOT NULL"

// sharedIn is the condition that a row was shared with the caller. Files are,
// folders are not.
func (c Caller) sharedIn(table string) sq.Sqlizer {
	if table != files {
		return sq.Or{}
	}
	return c.sharedWith()
}

// sharedWith is the condition that a file was shared with the caller.
func (c Caller) sharedWith() sq.Sqlizer {
	return sq.Expr("resources.id IN (SELECT ps.resource_id FROM portal_shares ps WHERE "+openShare+" AND ?)", c.addressed())
}

// openShare is a share ps of a file that holds.
const openShare = "ps.resource_id IS NOT NULL AND NOT ps.revoked AND (ps.expires_at IS NULL OR ps.expires_at > NOW())"

func (c Caller) library(ctx context.Context, db *sql.DB, name, table string) (sq.Sqlizer, error) {
	kind, id, named := strings.Cut(name, ":")
	if named {
		return c.oneLibrary(ctx, db, resource.ScopeFilter{Scope: resource.Scope(kind), ScopeID: id}, table)
	}
	switch name {
	case "":
		return sq.Or{c.libraries(table), c.sharedIn(table)}, nil
	case Mine:
		return in(table, users(c.own())), nil
	case SharedWith:
		return c.sharedIn(table), nil
	case Global:
		if !resource.CanSeeLibrary(c.Claims, resource.ScopeFilter{Scope: resource.ScopeGlobal}) {
			return nil, ErrNoLibrary
		}
		return global(table), nil
	case Projects:
		return sq.And{of(table, resource.ScopeProject), c.libraries(table)}, nil
	case Outside:
		return in(table, users(c.Outside)), nil
	case Colleagues:
		return c.colleagues(table)
	}
	return nil, ErrNoLibrary
}

// colleagues is the libraries of everybody else, for an administrator.
func (c Caller) colleagues(table string) (sq.Sqlizer, error) {
	if !c.Claims.IsAdmin {
		return nil, ErrNoLibrary
	}
	return sq.And{of(table, resource.ScopeUser), c.libraries(table), sq.Expr("NOT ?", in(table, users(append(c.own(), c.Outside...))))}, nil
}

func (c Caller) oneLibrary(ctx context.Context, db *sql.DB, lib resource.ScopeFilter, table string) (sq.Sqlizer, error) {
	libs := []resource.ScopeFilter{lib}
	if lib.Scope == resource.ScopeUser {
		ids, err := idsOf(ctx, db, lib.ScopeID)
		if err != nil {
			return nil, err
		}
		libs = users(ids)
	}
	if lib.ScopeID == "" || lib.Scope == resource.ScopeGlobal {
		return nil, ErrNoLibrary
	}
	libs = slices.DeleteFunc(libs, func(l resource.ScopeFilter) bool { return !c.opens(l) })
	if len(libs) == 0 {
		return nil, ErrNoLibrary
	}
	return in(table, libs), nil
}

// opens reports whether the caller can open a library, which for a library
// that is not there is also no, an administrator apart.
func (c Caller) opens(l resource.ScopeFilter) bool {
	if l.ScopeID == libscope.Trash {
		return false
	}
	return l.Scope == resource.ScopeUser && slices.Contains(c.Outside, l.ScopeID) || resource.CanSeeLibrary(c.Claims, l)
}

// idsOf is the ids a person's library can have, from their address or one of
// the ids: files saved before the person signed in are kept by the address.
func idsOf(ctx context.Context, db *sql.DB, person string) ([]string, error) {
	rows, err := db.QueryContext(ctx, `WITH who AS (
			SELECT LOWER($1::text) AS address UNION SELECT i.address FROM identity_subjects i WHERE i.subject = $1 AND i.from_person)
		SELECT i.subject FROM identity_subjects i JOIN who ON who.address = i.address WHERE i.from_person
		UNION SELECT address FROM who UNION SELECT $1`, person)
	if err != nil {
		return nil, fmt.Errorf("reading whose library it is: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("reading whose library it is: %w", err)
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("reading whose library it is: %w", err)
	}
	return ids, nil
}

// seesOutside reports whether the caller sees the files of people from outside.
func (c Caller) seesOutside() bool { return c.Claims.ExternalFolder != nil }

// judged is the claims with the shares and the folders of people from outside
// that were read already, so that judging a page of rows reads nothing.
func (c Caller) judged(shared map[string]string) resource.Claims {
	claims := c.Claims
	claims.Shared = func(id string) string { return shared[id] }
	claims.ExternalFolder = func(id string) bool { return slices.Contains(c.Outside, id) }
	return claims
}
