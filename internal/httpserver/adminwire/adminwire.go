// Package adminwire attaches the admin handler's optional stores to its
// dependencies: the api-gateway catalog store and embed-job queue, the
// index-jobs reporter, and the memory store the admin memory list reads
// (#1926). Each is attached only when the deployment has it, so a typed nil
// never reaches an interface field and a missing store leaves its routes
// unregistered.
//
// It is a package of its own rather than another function in the
// composition root because that root is at its size budget.
package adminwire

import (
	"cmp"
	"net/http"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/admin/connregister"
	"github.com/txn2/mcp-data-platform/internal/admin/resindexapi"
	"github.com/txn2/mcp-data-platform/internal/callargs/argchange"
	"github.com/txn2/mcp-data-platform/internal/connhealth"
	"github.com/txn2/mcp-data-platform/internal/httpserver/outsidebrand"
	"github.com/txn2/mcp-data-platform/internal/httpserver/peoplewire"
	"github.com/txn2/mcp-data-platform/internal/httpserver/personaaccesswire"
	"github.com/txn2/mcp-data-platform/internal/mcpregister"
	"github.com/txn2/mcp-data-platform/internal/pageframe"
	"github.com/txn2/mcp-data-platform/internal/secretstore"
	"github.com/txn2/mcp-data-platform/pkg/admin"
	"github.com/txn2/mcp-data-platform/pkg/embedding"
	"github.com/txn2/mcp-data-platform/pkg/platform"
)

// StoreDeps attaches each optional store p holds to deps.
func StoreDeps(deps *admin.Deps, p *platform.Platform) {
	if catStore := p.APIGatewayCatalogStore(); catStore != nil {
		deps.APICatalogStore = catStore
	}
	if jobs := p.APIGatewayEmbedJobsStore(); jobs != nil {
		deps.EmbedJobs = jobs
	}
	if reporter := p.IndexJobsReporter(); reporter != nil {
		deps.IndexJobs = reporter
	}
	if records := p.MemoryStore(); records != nil {
		deps.MemoryRecords, deps.MemoryChanges = records, records
	}
	if db := p.DB(); db != nil {
		deps.Secrets = secretstore.NewStore(db, p.RestEncryptor())
		deps.PlatformDB = db
		deps.OutsidePages = func() pageframe.Deployment {
			return outsidebrand.Of(p, cmp.Or(strings.TrimSpace(p.Config().Portal.Title), pageframe.DefaultName))
		}
		deps.ConnectionTests = connhealth.Store{DB: db}.KeepTest
		deps.CallArguments = &argchange.Log{DB: db, Audit: p.Audit().Logger()}
		deps.PersonaReferences = personaaccesswire.Service(p).References
	}
	// No change of personas or people leaves nobody who can administer.
	if svc := peoplewire.Service(p); svc != nil {
		deps.KeepAnAdmin = svc.KeepAnAdmin
	}
	if store := p.ConnectionStore(); store != nil {
		deps.ClientRegistration = connregister.New(connregister.Config{
			Connections: store, Tokens: p.ConnOAuthStore(), AuthEvents: p.AuthEventWriter(),
			ClientName: p.Config().Server.Name, PublicBaseURL: p.Config().Portal.PublicBaseURL,
		})
	}
}

// MountClientDocument serves the platform's client metadata document, which an
// MCP server's authorization server reads to know the platform by (#3249).
func MountClientDocument(mux *http.ServeMux, p *platform.Platform) {
	if p == nil {
		return
	}
	mux.Handle("GET /oauth/client-metadata.json", mcpregister.Handler(p.Config().Server.Name, p.Config().Portal.PublicBaseURL))
}

// MountDatabaseAPIs registers the admin routes over database rows, behind the
// admin API's authentication (auth): what a persona reaches (#2257), which
// reads references from the database when there is one, and how managed
// resources are indexed (#2111) where there are resources.
func MountDatabaseAPIs(mux *http.ServeMux, p *platform.Platform,
	auth func(*platform.Platform) func(http.Handler) http.Handler,
) {
	if p == nil || !p.Config().Admin.IsEnabled() {
		return
	}
	personaaccesswire.Mount(mux, p, auth(p))
	if p.DB() == nil {
		return
	}
	if p.ResourceStore() != nil {
		resindexapi.Mount(mux, auth(p), p.DB(), p.Config().Resources.Index.Resolver(), embedding.IsConfigured(p.EmbeddingProvider()))
	}
}
