package assetwire

import (
	"net/http"

	"github.com/txn2/mcp-data-platform/internal/adminchange"
	"github.com/txn2/mcp-data-platform/internal/httpserver/personashare"
	"github.com/txn2/mcp-data-platform/internal/platform/people"
	"github.com/txn2/mcp-data-platform/internal/portal/assettags"
	"github.com/txn2/mcp-data-platform/internal/portal/ownership"
	"github.com/txn2/mcp-data-platform/internal/undo"
	"github.com/txn2/mcp-data-platform/pkg/platform"
)

// MountAdmin mounts what administrators do with assets behind authenticate, the
// admin API's authentication: the tags on every asset (#2508, #3452) and who
// owns an asset or a collection (#3449, #3450). author resolves who asks.
func MountAdmin(mux *http.ServeMux, p *platform.Platform, authenticate func(*platform.Platform) func(http.Handler) http.Handler,
	author func(*http.Request) string, steps *undo.Steps,
) {
	if p == nil || p.DB() == nil || !p.Config().Admin.IsEnabled() || steps == nil {
		return
	}
	db, wrap := p.DB(), authenticate(p)
	assettags.RegisterAdmin(mux, wrap, assettags.AdminConfig{Store: assettags.New(db).WithUndo(steps, undo.Behind(wrap)), Author: author, Audit: p.Audit().Logger()})
	owners := &ownership.Service{DB: db, Steps: steps}
	if registry := p.PersonaRegistry(); registry != nil && p.UserStore() != nil {
		owners.External = personashare.External(registry, people.Directory(p.UserStore(), p.BoundPrincipals()))
	}
	ownership.Register(mux, wrap, ownership.Admin{
		Service: owners, Author: author, Trail: adminchange.Trail{Audit: p.Audit().Logger(), Steps: steps, DB: db},
	})
}
