// Package discussionwire assembles what a discussion holds beside its text
// (#3595, #3596) from the platform: the portal gives it who opens what, and the
// resource library, mounted after the portal, its files and the caller's claims
// on them.
package discussionwire

import (
	"context"
	"database/sql"
	"net/http"

	"github.com/txn2/mcp-data-platform/internal/filescan"
	"github.com/txn2/mcp-data-platform/internal/httpserver/accessreqwire"
	"github.com/txn2/mcp-data-platform/internal/platform/iam"
	"github.com/txn2/mcp-data-platform/internal/platform/retention"
	"github.com/txn2/mcp-data-platform/internal/portal/access"
	"github.com/txn2/mcp-data-platform/internal/portal/discussion"
	"github.com/txn2/mcp-data-platform/internal/portal/threadreach"
	"github.com/txn2/mcp-data-platform/pkg/persona"
	"github.com/txn2/mcp-data-platform/pkg/portal"
	"github.com/txn2/mcp-data-platform/pkg/portal/threads"
	"github.com/txn2/mcp-data-platform/pkg/resource"
)

// Platform is what the assembly reads.
type Platform interface {
	DB() *sql.DB
	PersonaRegistry() *persona.Registry
	PortalThreadStore() threads.ThreadStore
	AddSweeps(sweeps ...retention.Sweep)
}

// Discussions is the discussions of one server, empty until Portal.
type Discussions struct{ svc *discussion.Service }

// Portal builds the service over who opens what, and hands it to the portal.
// Without a database there are no discussions.
func (d *Discussions) Portal(deps *portal.Deps, p Platform, reach *threadreach.Reach, scanner filescan.Config) {
	if d == nil || p.DB() == nil || p.PortalThreadStore() == nil {
		return
	}
	personas := iam.PersonasForRoles(p.PersonaRegistry())
	d.svc = discussion.New(discussion.Config{
		DB: p.DB(), Threads: p.PortalThreadStore(), Reach: reach, Scanner: filescan.New(p.DB(), scanner),
		Leads: func(ctx context.Context, u *access.User, projectID string) bool {
			return accessreqwire.Leads(ctx, u.Email, personas(u.Roles), projectID)
		},
	})
	deps.Discussion = d.svc
}

// Mount serves the routes behind wrap.
func (d *Discussions) Mount(mux *http.ServeMux, wrap func(http.Handler) http.Handler) {
	if d != nil && d.svc != nil {
		d.svc.Mount(mux, wrap)
	}
}

// Library gives the discussions the resource library their files are kept in,
// has its upload route ask them where such a file goes, and has the files nobody
// posts deleted.
func (d *Discussions) Library(p Platform, files *resource.Deps, claims resource.ClaimsExtractor) {
	if d == nil || d.svc == nil {
		return
	}
	d.svc.Keep(*files, claims)
	files.Discussion, files.AdmitRevision = d.svc.Place, d.svc.Scan()
	p.AddSweeps(retention.DiscussionUploads(d.svc.Sweep)...)
}
