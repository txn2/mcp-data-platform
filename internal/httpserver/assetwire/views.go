package assetwire

import (
	"context"
	"net/http"

	"github.com/txn2/mcp-data-platform/internal/httpserver/notifywire"
	"github.com/txn2/mcp-data-platform/internal/portal/access"
	"github.com/txn2/mcp-data-platform/internal/portal/library"
	"github.com/txn2/mcp-data-platform/internal/portal/views"
	"github.com/txn2/mcp-data-platform/internal/portal/viewsapi"
	"github.com/txn2/mcp-data-platform/pkg/embedding"
	"github.com/txn2/mcp-data-platform/pkg/platform"
	"github.com/txn2/mcp-data-platform/pkg/portal"
	portalkit "github.com/txn2/mcp-data-platform/pkg/toolkits/portal"
)

// viewsMount assembles saved views (#2505): the portal's view routes and
// manage_asset's list_views and run_view, over one store and one runner, so an
// agent's run returns the rows the portal shows the same person.
func viewsMount(deps *portal.Deps, p *platform.Platform) (store *views.Store, mount func(*http.ServeMux, *access.Checker)) {
	store = views.New(p.DB())
	list := assets(deps, p, store)
	stars := library.New(p.DB(), nil)
	runner := &views.Runner{
		Assets: deps.AssetStore,
		Listed: list.Run,
		Embed: func(ctx context.Context, q string) []float32 {
			return embedding.EmbedForSearch(ctx, deps.EmbeddingProvider, q)
		},
	}
	service := &views.Service{Store: store, Runner: runner}
	if reg := p.PersonaRegistry(); reg != nil {
		service.External = reg.IsExternalRoles
	}
	bindViewsTool(p, service)
	return store, viewsapi.Mount(viewsapi.Config{
		Store:  store,
		Runner: runner,
		Shares: deps.ShareStore,
		Lists:  list,
		Stars: func(ctx context.Context, user *access.User) (map[string]bool, error) {
			return stars.Starred(ctx, library.UserKey(user.UserID, user.Email), library.KindView)
		},
		// A row a person only reads is listed at its published version (#2510).
		Versions: deps.VersionStore,
		// The personas a share may name are the ones an asset share may
		// (GET /api/v1/portal/share-personas).
		Personas: func() []string {
			if deps.Personas == nil {
				return nil
			}
			var names []string
			for _, sp := range deps.Personas() {
				names = append(names, sp.Name)
			}
			return names
		},
		// A persona withholding sharing (#2241) shares no view either.
		MayShare: func(user *access.User) bool {
			if deps.PersonaResolver == nil {
				return true
			}
			info := deps.PersonaResolver(user.Roles)
			return info == nil || !info.SharingDenied
		},
	})
}

// viewsSink is satisfied by the asset toolkit, whose manage_asset lists and
// runs a person's views.
type viewsSink interface {
	SetViews(portalkit.Views)
}

// bindViewsTool hands manage_asset the views the portal routes serve.
// Toolkits are built before the HTTP layer, so this runs here, as the library
// is bound.
func bindViewsTool(p *platform.Platform, service *views.Service) {
	registry := p.ToolkitRegistry()
	if registry == nil {
		return
	}
	for _, tk := range registry.GetByKind(notifywire.PortalToolkitKind) {
		if sink, ok := tk.(viewsSink); ok {
			sink.SetViews(service)
		}
	}
}
