package accessreqwire

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"sync/atomic"

	"github.com/lib/pq"

	"github.com/txn2/mcp-data-platform/internal/httpserver/resourcelevel"
	"github.com/txn2/mcp-data-platform/internal/platform/iam"
	"github.com/txn2/mcp-data-platform/internal/portal/access"
	"github.com/txn2/mcp-data-platform/internal/portal/accessreq"
	"github.com/txn2/mcp-data-platform/internal/portal/externalfiles"
	"github.com/txn2/mcp-data-platform/pkg/persona"
	"github.com/txn2/mcp-data-platform/pkg/resource"
)

// Teams reads who leads the projects, who are asked about the files in their
// folders. Projects install it; without one, administrators are asked.
type Teams interface {
	// Led are the projects a person leads.
	Led(ctx context.Context, email string, personas []string) []string
	// Leads are who is asked about a project.
	Leads(ctx context.Context, projectID string) []string
}

var installed atomic.Pointer[Teams]

// InstallTeams sets the reader of project teams.
func InstallTeams(t Teams) { installed.Store(&t) }

// Leads reports whether a person leads a project now, no one without a reader
// of project teams.
func Leads(ctx context.Context, email string, personas []string, projectID string) bool {
	t := installed.Load()
	return t != nil && slices.Contains((*t).Led(ctx, email, personas), projectID)
}

// files says who gives access to a file, and who is asked to.
type files struct {
	db       *sql.DB
	personas *persona.Registry
	isAdmin  func([]string) bool
	// people is the directory, by address or subject, and external the folders
	// of external people.
	people   externalfiles.Source
	external *externalfiles.Service
}

func filesOf(db *sql.DB, reg *persona.Registry, isAdmin func([]string) bool) *files {
	people := externalfiles.NewStore(db)
	return &files{db: db, personas: reg, isAdmin: isAdmin, people: people, external: externalfiles.New(people, reg.GetForRoles)}
}

// judge reports which files a person may give access to now: those they can
// open and change where the files are now, by the roles they hold now. Having
// uploaded one is not enough, and neither is a share of it. A person of an
// external persona gives access to none.
func (f *files) judge(ctx context.Context, u *access.User) func(*resource.Resource) bool {
	none := func(*resource.Resource) bool { return false }
	claims := &resource.Claims{Sub: u.UserID, Email: u.Email, Roles: u.Roles, IsAdmin: f.isAdmin(u.Roles)}
	if !claims.IsAdmin && f.personas.IsExternalRoles(u.Roles) {
		return none
	}
	claims.SetPersonas(iam.PersonasForRoles(f.personas)(u.Roles))
	claims, err := resourcelevel.Apply(ctx, claims, f.personas, http.MethodPost)
	if err != nil {
		return none
	}
	f.external.Reach(ctx, claims)
	return func(r *resource.Resource) bool {
		return resource.CanAccessResource(*claims, r) && resource.CanModifyResource(*claims, r)
	}
}

// recorded is judge for somebody who is not asking: by each set of roles the
// directory holds for the address, or by the address alone when it holds none.
func (f *files) recorded(ctx context.Context, subject, email string, r *resource.Resource) bool {
	if email == "" {
		return false
	}
	sets, err := f.people.RolesOf(ctx, email)
	if err != nil {
		return false // somebody else is asked then
	}
	if len(sets) == 0 {
		sets = [][]string{nil}
	}
	for _, roles := range sets {
		if f.judge(ctx, &access.User{UserID: subject, Email: email, Roles: roles})(r) {
			return true
		}
	}
	return false
}

// target is a file as a request names it. When who uploaded it may not give
// access to it any more, the Leads of its project or the person whose library
// it is in are asked.
func (f *files) target(ctx context.Context, r *resource.Resource) *accessreq.Target {
	out := &accessreq.Target{Name: r.DisplayName, OwnerEmail: r.UploaderEmail}
	if f.recorded(ctx, r.UploaderSub, r.UploaderEmail, r) {
		return out
	}
	out.OwnerOut = true
	switch r.Scope {
	case resource.ScopeProject:
		if t := installed.Load(); t != nil {
			out.Others = (*t).Leads(ctx, r.ScopeID)
		}
	case resource.ScopeUser:
		if email := f.addressOf(ctx, r.ScopeID); f.recorded(ctx, r.ScopeID, email, r) {
			out.Others = []string{email}
		}
	case resource.ScopePersona, resource.ScopeGlobal:
	}
	return out
}

const libraryOwnerSQL = `SELECT u.email FROM users u
	WHERE LOWER(u.email) = LOWER($1) OR LOWER(u.email) IN (SELECT address FROM identity_subjects WHERE subject = $1 AND from_person)
	ORDER BY u.email LIMIT 1`

// addressOf is the address of the person whose library has the id, "" for
// nobody the directory knows: administrators are asked then.
func (f *files) addressOf(ctx context.Context, libraryID string) (email string) {
	if err := f.db.QueryRowContext(ctx, libraryOwnerSQL, libraryID).Scan(&email); err != nil {
		return ""
	}
	return email
}

const waitingFilesSQL = `SELECT DISTINCT f.id, f.scope, COALESCE(f.scope_id, ''), f.path, f.uploader_sub, f.uploader_email
	FROM access_requests r JOIN resources f ON f.id = r.target_id AND f.deleted_at IS NULL
	WHERE r.target_type = 'resource' AND r.status = 'pending' AND r.expires_at > NOW() AND (
		f.uploader_sub = NULLIF($1, '') OR LOWER(f.uploader_email) = LOWER(NULLIF($2, ''))
		OR f.scope = 'user' AND f.scope_id IN (NULLIF($1, ''), NULLIF($2, ''))
		OR f.scope = 'project' AND f.scope_id = ANY($3))`

// waiting is accessreq.Deps.Files: of the files somebody asks for, those the
// person uploaded, that are in their own library or in a project they lead,
// as far as they may give access to them now.
func (f *files) waiting(ctx context.Context, u *access.User) (ids []string, err error) {
	led := []string{}
	if t := installed.Load(); t != nil {
		led = append(led, (*t).Led(ctx, u.Email, iam.PersonasForRoles(f.personas)(u.Roles))...)
	}
	rows, err := f.db.QueryContext(ctx, waitingFilesSQL, u.UserID, u.Email, pq.StringArray(led))
	if err != nil {
		return nil, fmt.Errorf("listing the files somebody asks for: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var found []resource.Resource
	for rows.Next() {
		var r resource.Resource
		if err := rows.Scan(&r.ID, &r.Scope, &r.ScopeID, &r.Path, &r.UploaderSub, &r.UploaderEmail); err != nil {
			return nil, fmt.Errorf("reading a file somebody asks for: %w", err)
		}
		found = append(found, r)
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return nil, fmt.Errorf("listing the files somebody asks for: %w", err)
	}
	if len(found) == 0 {
		return nil, nil
	}
	may := f.judge(ctx, u)
	for i := range found {
		if may(&found[i]) {
			ids = append(ids, found[i].ID)
		}
	}
	return ids, nil
}
